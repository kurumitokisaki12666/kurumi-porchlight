// Package captcha generates arithmetic animations without external fonts or files.
package captcha

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"math/big"
)

func pick(n int) int {
	x, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(x.Int64())
}

func problem() (string, int) {
	roll := pick(100)
	switch {
	case roll < 4:
		a, b, c := 3+pick(7), 3+pick(7), 2+pick(8)
		return fmt.Sprintf("%d×%d+%d=?", a, b, c), a*b + c
	case roll < 34:
		a, b := 4+pick(9), 4+pick(9)
		return fmt.Sprintf("%d×%d=?", a, b), a * b
	case roll < 67:
		a := 21 + pick(79)
		b := 10 + pick(a-10)
		return fmt.Sprintf("%d-%d=?", a, b), a - b
	default:
		a := 10 + pick(90)
		b := 10 + pick(min(90, 141-a))
		return fmt.Sprintf("%d+%d=?", a, b), a + b
	}
}

func New() ([]byte, int, error) {
	text, answer := problem()
	data, err := render(text)
	return data, answer, err
}

// Stroke paths in a 24 by 36 grid. Separate paths lift the pen.
var paths = map[rune][][]int{
	'0': {{7, 0, 17, 0, 23, 7, 23, 29, 17, 36, 7, 36, 1, 29, 1, 7, 7, 0}},
	'1': {{4, 8, 13, 0, 13, 36}, {4, 36, 22, 36}},
	'2': {{1, 8, 6, 1, 17, 0, 23, 6, 22, 14, 1, 36, 23, 36}},
	'3': {{1, 3, 9, 0, 18, 1, 23, 7, 20, 14, 11, 17, 20, 19, 24, 26, 20, 34, 9, 36, 1, 32}},
	'4': {{18, 36, 18, 0, 0, 24, 24, 24}},
	'5': {{22, 0, 3, 0, 2, 16, 12, 14, 20, 16, 24, 23, 22, 31, 16, 36, 7, 36, 1, 32}},
	'6': {{21, 2, 15, 0, 8, 2, 2, 11, 1, 25, 5, 34, 14, 36, 21, 32, 23, 24, 19, 17, 11, 15, 2, 20}},
	'7': {{0, 0, 24, 0, 7, 36}},
	'8': {{12, 17, 3, 12, 2, 6, 7, 0, 17, 0, 22, 6, 21, 12, 12, 17, 2, 23, 1, 30, 7, 36, 17, 36, 23, 30, 22, 23, 12, 17}},
	'9': {{22, 16, 14, 21, 6, 19, 1, 12, 3, 4, 10, 0, 18, 2, 23, 11, 22, 25, 16, 34, 9, 36, 3, 34}},
	'+': {{1, 18, 23, 18}, {12, 7, 12, 29}},
	'-': {{2, 18, 22, 18}},
	'×': {{3, 9, 21, 27}, {3, 27, 21, 9}},
	'=': {{2, 13, 22, 13}, {2, 23, 22, 23}},
	'?': {{2, 8, 6, 2, 13, 0, 21, 3, 23, 10, 19, 16, 12, 21, 12, 25}, {12, 35, 12, 36}},
}

const height = 96

var colors = color.Palette{color.RGBA{246, 249, 255, 255}, color.RGBA{21, 49, 83, 255}}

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

func render(text string) ([]byte, error) {
	chars := []rune(text)
	width := len(chars)*34 + 40
	bounds := image.Rect(0, 0, width, height)
	base := image.NewPaletted(bounds, colors)
	for i, ch := range chars {
		angle := pick(61) - 30
		// Keep plus and multiplication distinguishable even while rippling.
		if ch == '+' || ch == '×' {
			angle /= 3
		}
		s, c := math.Sincos(float64(angle) * math.Pi / 180)
		cx, cy := 37+34*i+pick(3)-1, 48+pick(11)-5
		for _, p := range paths[ch] {
			var x, y int
			for j := 0; j < len(p); j += 2 {
				dx, dy := float64(p[j]-12), float64(p[j+1]-18)
				u, v := cx+int(math.Round(c*dx-s*dy)), cy+int(math.Round(s*dx+c*dy))
				if j > 0 {
					line(base, x, y, u, v, 5)
				}
				x, y = u, v
			}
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
	for f := 0; f < frames; f++ {
		im := image.NewPaletted(bounds, colors)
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
				y := 24 + 24*i + int(13*math.Sin(float64(x)/(26+float64(i)*4)+phase+float64(i)*2+t))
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
		for y := 0; y < height; y++ {
			for j := 0; j < 4; j++ {
				im.SetColorIndex((f*width/frames+y/4+j)%width, y, 0)
			}
		}
		anim.Image = append(anim.Image, im)
		anim.Delay = append(anim.Delay, 12)
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, anim)
	return buf.Bytes(), err
}
