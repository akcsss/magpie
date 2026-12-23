package imgmask

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/redact"
)

// zzSuffixes are the three CI read short, and made-up ones after them.
func zzSuffixes(n int) []string {
	out := []string{"77ncw4dj", "jggzsnfn", "i6nnqbvx"}
	r := rand.New(rand.NewSource(10652))
	const abc = "abcdefghijklmnopqrstuvwxyz234567"
	for len(out) < n {
		b := make([]byte, 8)
		for i := range b {
			b[i] = abc[r.Intn(32)]
		}
		out = append(out, string(b))
	}
	return out
}

// zzLayout is how a label is drawn: gap, its box begins 2px before the
// value and not over the word before it; big, its letters' size as a
// share of the value's box (0: as main has it).
type zzLayout struct {
	name string
	gap  bool
	big  float64
}

func zzCover(img decoded, b patch, valueX int, l zzLayout) []byte {
	m := cloneDraw(img.img)
	r := b.box.Inset(-max(2, int(float64(b.box.Dy())*pad+0.5)))
	if l.gap {
		r.Min.X = valueX - 2
	}
	h, w, _ := labelEm(b.label)
	size := min(l.big*float64(b.box.Dy()), 0.9*float64(r.Dy())) / h
	r.Max.X = max(r.Max.X, r.Min.X+int(math.Ceil(size*w/0.94)))
	draw.Draw(m, r, image.Black, image.Point{}, draw.Src)
	label(m, r, b.label, image.White)
	var o bytes.Buffer
	png.Encode(&o, m)
	return o.Bytes()
}

func TestZZProbe(t *testing.T) {
	dir := os.Getenv("ZZ_OUT")
	if dir == "" {
		t.Skip()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(os.Getenv("ZZ_N"))
	until := time.Now().Add(14 * time.Minute)
	layouts := []zzLayout{{"now", false, 0}, {"gap1.0", true, 1}, {"big1.15", false, 1.15}, {"gap1.15", true, 1.15}}
	e := platform()
	useReader(t, e)
	type base struct {
		size  float64
		img   decoded
		box   patch
		value int
	}
	var bases []base
	for _, s := range strings.Split(os.Getenv("ZZ_SIZES"), ",") {
		size, _ := strconv.ParseFloat(s, 64)
		data, drawn := card(t, size, sshCard...)
		lines, img, err := read(e, data)
		if err != nil {
			t.Fatal(err)
		}
		text, pos := textOf(lines)
		var boxes []patch
		for _, p := range redact.Drawn(text, both) {
			boxes = append(boxes, patchesOf(lines, pos, text, p)...)
		}
		if len(boxes) != 1 {
			t.Fatalf("%v: boxes %+v of %q", size, boxes, text)
		}
		b := boxes[0]
		fmt.Printf("GEO %v value read at %v, the words beside it end %d and begin %d; drawn: name %v value %v\n", size, b.box, b.lo, b.hi, drawn[3][0].Box, drawn[3][1].Box)
		bases = append(bases, base{size, img, b, drawn[3][1].Box.Min.X})
	}
	type sum struct{ cards, short, slip, name, colon, differ int }
	sums := map[string]*sum{}
	var order []string
	done := 0
	for i, sfx := range zzSuffixes(n) {
		if time.Now().After(until) {
			break
		}
		done++
		for _, c := range bases {
			for _, l := range layouts {
				p := c.box
				p.label = "{{SECRET_" + sfx + "}}"
				out := []byte(nil)
				if l.big == 0 {
					var err error
					if _, out, err = cover(c.img, []patch{p}); err != nil {
						t.Fatal(err)
					}
				} else {
					out = zzCover(c.img, p, c.value, l)
				}
				m := decoded64(t, base64.StdEncoding.EncodeToString(out))
				var reads [2]string
				for k := range reads {
					reads[k], _ = readText(t, e, m)
				}
				key := fmt.Sprintf("%v %s", c.size, l.name)
				s := sums[key]
				if s == nil {
					s = &sum{}
					sums[key] = s
					order = append(order, key)
				}
				after := reads[0]
				d := near(alike(after), alike(strings.Trim(p.label, "{}")))
				short, name := d > 2, !strings.Contains(after, "Password")
				s.cards++
				if short {
					s.short++
				}
				if near(alike(after), alike(sfx)) > 0 {
					s.slip++
				}
				if name {
					s.name++
				}
				if !strings.Contains(after, "Password:") {
					s.colon++
				}
				if reads[0] != reads[1] {
					s.differ++
				}
				line := after[strings.LastIndex(strings.TrimSpace(after), "\n")+1:]
				if short || name || i < 3 {
					what := "ok   "
					if short {
						what = "SHORT"
					} else if name {
						what = "NAME "
					}
					fmt.Printf("%s %s %s d=%d read %q again-the-same=%v\n", what, key, sfx, d, strings.TrimSpace(line), reads[0] == reads[1])
					f := fmt.Sprintf("%s-%v-%s-%s.png", strings.TrimSpace(what), c.size, l.name, sfx)
					if err := os.WriteFile(filepath.Join(dir, f), out, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	fmt.Printf("%d suffixes\n", done)
	for _, k := range order {
		s := sums[k]
		fmt.Printf("SUM %s: %d cards, %d label read short, %d a slip in the suffix, %d without Password, %d without its colon, %d read otherwise the second time\n", k, s.cards, s.short, s.slip, s.name, s.colon, s.differ)
	}
}
