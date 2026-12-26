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
	data, err := renderChallenge(choices, answer)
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

const (
	height        = 104
	frameCount    = 16
	frameDelayCS  = 12
	slotPitch     = 38
	blockHalfW    = 13 // 27px wide block on 38px pitch => >= 9px gap even with +-1px jitter
	blockHalfH    = 18
	minBlockGapPx = 4
)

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

// halfAnalysis extracts the two safe positions (where the target shares its glyph
// with one other distinct half) and the single unique minority position for a half.
// Exposing one safe position always matches 2 of 3 halves with uniform 1/2 posterior.
func halfAnalysis(choices [ChoiceCount]string, answerIdx, start int) (safe [2]int, minority int) {
	answerHalf := choices[answerIdx][start : start+Length/2]
	seen := map[string]bool{}
	var halvesList []string
	for _, c := range choices {
		h := c[start : start+Length/2]
		if !seen[h] {
			seen[h] = true
			halvesList = append(halvesList, h)
		}
	}
	if len(halvesList) != Columns {
		return [2]int{0, 1}, 2
	}
	sIdx := 0
	for pos := 0; pos < Length/2; pos++ {
		matches := 0
		for _, h := range halvesList {
			if h[pos] == answerHalf[pos] {
				matches++
			}
		}
		if matches >= 2 && sIdx < 2 {
			safe[sIdx] = pos
			sIdx++
		} else {
			minority = pos
		}
	}
	return safe, minority
}

// occlusionSchedule builds the 16-frame schedule of 3 independent hidden indices.
// Frames alternate every 2 frames between (left 2 hidden + right 1 hidden) and
// (left 1 hidden + right 2 hidden). In the 2-hidden half, only a safe position is
// exposed, so every single frame yields exactly 2 indistinguishable candidates out
// of 9 (Bayes-optimal uniform 50/50 posterior) while covering all 6 positions and
// keeping every character visible in >= 6 of 16 frames.
func occlusionSchedule(choices [ChoiceCount]string, answerIdx, startPhase int) [frameCount][3]int {
	leftSafe, leftMin := halfAnalysis(choices, answerIdx, 0)
	rightSafe, rightMin := halfAnalysis(choices, answerIdx, Length/2)
	// Rotate single hidden slot in the 2-visible half across all 3 positions while
	// minimizing extra hides on the minority slot (hidden only once per 4 rounds).
	leftSingle := [4]int{(leftMin + 1) % 3, (leftMin + 2) % 3, leftMin, (leftMin + 1) % 3}
	rightSingle := [4]int{(rightMin + 1) % 3, (rightMin + 2) % 3, rightMin, (rightMin + 1) % 3}

	var sched [frameCount][3]int
	for pair := 0; pair < frameCount/2; pair++ {
		step := (pair + startPhase) % (frameCount / 2)
		round := step / 2
		var hidden [3]int
		if step%2 == 0 {
			// Left 2 hidden + Right 1 hidden (expose one safe slot on the left).
			showL := leftSafe[round%2]
			k := 0
			for p := 0; p < 3; p++ {
				if p != showL {
					hidden[k] = p
					k++
				}
			}
			hidden[2] = Length/2 + rightSingle[round%4]
		} else {
			// Left 1 hidden + Right 2 hidden (expose one safe slot on the right).
			hidden[0] = leftSingle[round%4]
			showR := rightSafe[round%2]
			k := 1
			for p := 0; p < 3; p++ {
				if p != showR {
					hidden[k] = Length/2 + p
					k++
				}
			}
		}
		sched[pair*2] = hidden
		sched[pair*2+1] = hidden
	}
	return sched
}

// blockBounds returns the clipped pixel rectangle [x0, x1] x [y0, y1] of an
// independent single-character occlusion block centered at (cx, cy).
func blockBounds(cx, cy int) (x0, y0, x1, y1 int) {
	return cx - blockHalfW, cy - blockHalfH, cx + blockHalfW, cy + blockHalfH
}

func drawOccludedBlock(im *image.Paletted, cx, cy int) {
	x0, y0, x1, y1 := blockBounds(cx, cy)
	// Crisp single-pixel border + interior X + center cross bars strictly inside
	// [x0, x1] x [y0, y1] so adjacent blocks always keep >= 9px gap.
	for x := x0; x <= x1; x++ {
		im.SetColorIndex(x, y0, 1)
		im.SetColorIndex(x, y1, 1)
		im.SetColorIndex(x, cy, 1)
		if (x-x0)%4 == 0 {
			for y := y0 + 2; y <= y1-2; y += 4 {
				im.SetColorIndex(x, y, 1)
			}
		}
	}
	for y := y0; y <= y1; y++ {
		im.SetColorIndex(x0, y, 1)
		im.SetColorIndex(x1, y, 1)
		t := float64(y-y0) / float64(y1-y0)
		dx1 := x0 + int(math.Round(t*float64(x1-x0)))
		dx2 := x1 - int(math.Round(t*float64(x1-x0)))
		im.SetColorIndex(dx1, y, 1)
		im.SetColorIndex(dx2, y, 1)
		if dx1+1 <= x1 {
			im.SetColorIndex(dx1+1, y, 1)
		}
		if dx2-1 >= x0 {
			im.SetColorIndex(dx2-1, y, 1)
		}
	}
}

func render(text string) ([]byte, error) {
	choices, answerIdx := problem()
	choices[answerIdx] = text
	return renderChallenge(choices, answerIdx)
}

func renderChallenge(choices [ChoiceCount]string, answerIdx int) ([]byte, error) {
	text := choices[answerIdx]
	chars := []rune(text)
	width := len(chars)*slotPitch + 40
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
			cx:    39 + slotPitch*i + pick(3) - 1,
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
	anim := &gif.GIF{LoopCount: 0}
	seed := pick(width)
	startPhase := pick(frameCount / 2)
	sched := occlusionSchedule(choices, answerIdx, startPhase)
	for f := 0; f < frameCount; f++ {
		hidden := sched[f]
		base := image.NewPaletted(bounds, inks)
		for i, ch := range chars {
			sp := specs[i]
			if i == hidden[0] || i == hidden[1] || i == hidden[2] {
				drawOccludedBlock(base, sp.cx, sp.cy)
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
		t := 2 * math.Pi * float64(f) / frameCount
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
		anim.Delay = append(anim.Delay, frameDelayCS)
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, anim)
	return buf.Bytes(), err
}
