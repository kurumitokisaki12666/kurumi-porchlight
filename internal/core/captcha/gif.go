// Package captcha generates animated character challenges without external fonts or files.
package captcha

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/gif"
	"math"
	"math/big"
	"strings"
)

func pick(n int) int {
	x, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(x.Int64())
}

const Length = 6

const digits = "2346789"
const letters = "AEFHKMPRTY"
const symbols = "#?*@"
const alphabet = digits + letters + symbols

func shuffle[T any](b []T) {
	for i := len(b) - 1; i > 0; i-- {
		j := pick(i + 1)
		b[i], b[j] = b[j], b[i]
	}
}

const Columns = 3
const ChoiceCount = Columns * Columns

// Give each position two distinct glyphs. Keep similar letter pairs out
// of the same slot, so matching the whole string stays practical.
func glyphPairs() [Length][2]byte {
	var pairs [Length][2]byte
	for i, group := range [...]string{digits, letters, symbols, alphabet, alphabet, alphabet} {
		pool := []byte(group)
		shuffle(pool)
		for _, other := range pool[1:] {
			pair := string([]byte{pool[0], other})
			if pair != "EF" && pair != "FE" && pair != "PR" && pair != "RP" {
				pairs[i] = [2]byte{pool[0], other}
				break
			}
		}
	}
	shuffle(pairs[:])
	return pairs
}

// Choose three distinct halves from the four even-parity patterns.
// Any two halves differ in exactly two positions.
func halves(pairs [][2]byte) [Columns]string {
	patterns := []int{0b000, 0b011, 0b101, 0b110}
	shuffle(patterns)
	var out [Columns]string
	for i := range out {
		var part [Length / 2]byte
		for j, pair := range pairs {
			part[j] = pair[(patterns[i]>>j)&1]
		}
		out[i] = string(part[:])
	}
	return out
}

// Every prefix and suffix appears three times, irrespective of the target.
func problem() ([ChoiceCount]string, int) {
	pairs := glyphPairs()
	left, right := halves(pairs[:Length/2]), halves(pairs[Length/2:])
	var choices [ChoiceCount]string
	for i, prefix := range left {
		for j, suffix := range right {
			choices[i*Columns+j] = prefix + suffix
		}
	}
	// Avoid displaying a complete prefix or suffix group on one line.
	for {
		shuffle(choices[:])
		if mixedGrid(choices) {
			break
		}
	}
	return choices, pick(len(choices))
}

func mixedGrid(grid [ChoiceCount]string) bool {
	for i := range Columns {
		for _, start := range []int{0, Length / 2} {
			half := func(n int) string { return grid[n][start : start+Length/2] }
			row := i * Columns
			if half(row) == half(row+1) && half(row) == half(row+2) || half(i) == half(i+Columns) && half(i) == half(i+2*Columns) {
				return false
			}
		}
	}
	return true
}

func New() ([]byte, [ChoiceCount]string, int, error) {
	choices, answer := problem()
	data, err := render(choices[answer])
	return data, choices, answer, err
}

func LooksLikeAnswer(text string) bool {
	text = strings.ToUpper(strings.TrimSpace(text))
	return len(text) > 0 && strings.Trim(text, "0123456789 ") == "" || len(text) == Length && strings.Trim(text, alphabet) == "" && strings.ContainsAny(text, symbols)
}

// Stroke paths in a 24 by 36 grid. Separate paths lift the pen.
var paths = map[rune][][]int{
	'2': {{1, 8, 6, 1, 17, 0, 23, 6, 22, 14, 1, 36, 23, 36}},
	'3': {{1, 3, 9, 0, 18, 1, 23, 7, 20, 14, 11, 17, 20, 19, 24, 26, 20, 34, 9, 36, 1, 32}},
	'4': {{18, 36, 18, 0, 0, 24, 24, 24}},
	'6': {{21, 2, 15, 0, 8, 2, 2, 11, 1, 25, 5, 34, 14, 36, 21, 32, 23, 24, 19, 17, 11, 15, 2, 20}},
	'7': {{0, 0, 24, 0, 7, 36}},
	'8': {{12, 17, 3, 12, 2, 6, 7, 0, 17, 0, 22, 6, 21, 12, 12, 17, 2, 23, 1, 30, 7, 36, 17, 36, 23, 30, 22, 23, 12, 17}},
	'9': {{22, 16, 14, 21, 6, 19, 1, 12, 3, 4, 10, 0, 18, 2, 23, 11, 22, 25, 16, 34, 9, 36, 3, 34}},
	'A': {{0, 36, 12, 0, 24, 36}, {5, 23, 19, 23}},
	'E': {{23, 0, 2, 0, 2, 36, 23, 36}, {2, 18, 19, 18}},
	'F': {{23, 0, 2, 0, 2, 36}, {2, 17, 19, 17}},
	'H': {{1, 0, 1, 36}, {23, 0, 23, 36}, {1, 18, 23, 18}},
	'K': {{1, 0, 1, 36}, {23, 0, 1, 21}, {10, 13, 24, 36}},
	'M': {{0, 36, 0, 0, 12, 20, 24, 0, 24, 36}},
	'P': {{1, 36, 1, 0, 16, 0, 23, 5, 23, 14, 16, 19, 1, 19}},
	'R': {{1, 36, 1, 0, 16, 0, 23, 5, 23, 14, 16, 19, 1, 19}, {11, 19, 24, 36}},
	'T': {{0, 0, 24, 0}, {12, 0, 12, 36}},
	'Y': {{0, 0, 12, 18, 24, 0}, {12, 18, 12, 36}},
	'#': {{8, 1, 4, 35}, {21, 1, 17, 35}, {0, 11, 24, 11}, {0, 25, 24, 25}},
	'?': {{2, 7, 7, 0, 17, 0, 22, 5, 22, 11, 12, 21, 12, 24}, {12, 35, 12, 36}},
	'*': {{12, 2, 12, 34}, {0, 10, 24, 26}, {0, 26, 24, 10}},
	'@': {{21, 34, 12, 36, 2, 32, -2, 23, -2, 11, 4, 2, 15, 0, 24, 5, 27, 15, 24, 24, 18, 25, 18, 11, 11, 10, 6, 16, 7, 23, 12, 25, 18, 20}},
}

const height = 104

func line(im *image.Paletted, x, y, u, v, w int) {
	steps := max(1, abs(u-x), abs(v-y))
	for i := 0; i <= steps; i++ {
		for j := 0; j < w; j++ {
			for k := 0; k < w; k++ {
				if w > 2 && (j-w/2)*(j-w/2)+(k-w/2)*(k-w/2) > w*w/4 {
					continue
				}
				im.SetColorIndex(x+(u-x)*i/steps+j-w/2, y+(v-y)*i/steps+k-w/2, 1)
			}
		}
	}
}
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// occludedSet returns the three character slots hidden on frame f.
// Because the 3x3 option grid uses an even-parity 3-bit code per half (any two
// distinct halves differ in exactly 2 positions), revealing 2 bits uniquely
// identifies a half, and even an answer-independent 2+1 split leaks a unique
// minority bit on 1/3 of answers. Hiding one full half per frame (4-frame blocks
// of 480ms across 16 frames) leaves 0 visible positions in the hidden half and
// exactly 3 indistinguishable candidates out of 9 on every single frame (with
// zero position side-channel), while keeping every char visible in 8/16 frames.
func occludedSet(frame, startHalf int) [3]int {
	half := ((frame / 4) + startHalf) % 2
	if half == 0 {
		return [3]int{0, 1, 2}
	}
	return [3]int{3, 4, 5}
}

func render(text string) ([]byte, error) {
	chars := []rune(text)
	width := len(chars)*38 + 40
	bounds := image.Rect(0, 0, width, height)

	type glyphSpec struct {
		cx, cy int
		angle  int
	}
	specs := make([]glyphSpec, len(chars))
	for i, ch := range chars {
		angle := pick(61) - 30
		if strings.ContainsRune(symbols, ch) {
			angle /= 2
		}
		specs[i] = glyphSpec{
			cx:    39 + 38*i + pick(3) - 1,
			cy:    52 + pick(11) - 5,
			angle: angle,
		}
	}

	type ring struct{ x, y, r int }
	var rings [6]ring
	for i := range rings {
		rings[i] = ring{(i*width + pick(width)) / 6, 12 + pick(72), 5 + pick(9)}
	}
	ax, ay := 3.2+float64(pick(61))/100, 3.8+float64(pick(71))/100
	phase := float64(pick(628)) / 100
	anim := &gif.GIF{}
	const frames = 16
	seed := pick(width)
	startHalf := pick(2)
	for f := 0; f < frames; f++ {
		hidden := occludedSet(f, startHalf)
		base := image.NewPaletted(bounds, inks)
		for i, ch := range chars {
			sp := specs[i]
			if i == hidden[0] || i == hidden[1] || i == hidden[2] {
				// Skip drawing the occluded glyph completely so no single frame can
				// deduce the full 6-char answer, and place decoy strokes using ink
				// index 1 so overlay() blends them with the existing palette and slits.
				line(base, sp.cx-12, sp.cy-10, sp.cx+12, sp.cy+10, 4)
				line(base, sp.cx-12, sp.cy+10, sp.cx+12, sp.cy-10, 4)
				line(base, sp.cx-14, sp.cy, sp.cx+14, sp.cy, 5)
				continue
			}
			s, c := math.Sincos(float64(sp.angle) * math.Pi / 180)
			for _, p := range paths[ch] {
				var x, y int
				for j := 0; j < len(p); j += 2 {
					dx, dy := float64(p[j]-12), float64(p[j+1]-18)
					u, v := sp.cx+int(math.Round(c*dx-s*dy)), sp.cy+int(math.Round(s*dx+c*dy))
					if j > 0 {
						line(base, x, y, u, v, 5)
					}
					x, y = u, v
				}
			}
		}

		im := image.NewPaletted(bounds, inks)
		t := 2 * math.Pi * float64(f) / frames
		dx := make([]int, height)
		for y := range dx {
			dx[y] = int(math.Round(ax * math.Sin(float64(y)/13+phase+.65*math.Sin(t))))
		}
		for x := 0; x < width; x++ {
			dy := int(math.Round(ay * math.Sin(float64(x)/16+phase+.7*math.Cos(t))))
			for y := 0; y < height; y++ {
				im.SetColorIndex(x, y, base.ColorIndexAt(x+dx[y], y+dy))
			}
		}
		for i := 0; i < 3; i++ {
			var prev int
			for x := 0; x < width; x++ {
				y := 26 + 26*i + int(13*math.Sin(float64(x)/(26+float64(i)*4)+phase+float64(i)*2+t))
				if x > 0 {
					line(im, x-1, prev, x, y, 2)
				}
				prev = y
			}
		}
		for i, r := range rings {
			a := t + float64(i)
			cx, cy := r.x+int(12*math.Cos(a)), r.y+int(11*math.Sin(a))
			for j := 0; j < 100; j++ {
				s, c := math.Sincos(float64(j) * math.Pi / 50)
				im.SetColorIndex(cx+int(math.Round(c*float64(r.r))), cy+int(math.Round(s*float64(r.r))), 1)
			}
		}
		for i := 0; i < 7; i++ {
			x, y := pick(width-32)+16, 16+pick(height-32)
			s, c := math.Sincos(float64(pick(314)) / 100)
			l := float64(8 + pick(9))
			line(im, x, y, x+int(math.Round(l*c)), y+int(math.Round(l*s)), 2)
		}
		overlay(im, t, seed)
		anim.Image = append(anim.Image, im)
		anim.Delay = append(anim.Delay, 12)
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, anim)
	return buf.Bytes(), err
}
