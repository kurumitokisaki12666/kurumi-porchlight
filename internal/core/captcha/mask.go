package captcha

import (
	"image"
	"image/color"
	"math"
)

// Keep the foreground legible without relying on hue to distinguish strokes.
var inks = color.Palette{
	color.RGBA{249, 250, 255, 255},
	color.RGBA{28, 62, 162, 255},
	color.RGBA{143, 29, 100, 255},
	color.RGBA{0, 100, 98, 255},
	color.RGBA{103, 45, 175, 255},
	color.RGBA{170, 57, 20, 255},
	color.RGBA{11, 79, 135, 255},
}

// Recolour the entire ink layer together so the masks and real strokes
// share the same palette. Each moving slit exposes a different area over time.
func overlay(im *image.Paletted, t float64, seed int) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	for y := 0; y < h; y++ {
		shift := seed + int(13*math.Sin(float64(y)/12+t))
		for x := 0; x < w; x++ {
			idx := y*im.Stride + x
			if im.Pix[idx] != 0 {
				im.Pix[idx] = 1 + uint8(((x+shift+20)/29)%(len(inks)-1))
			}
		}
	}
	for i := 0; i < 4; i++ {
		for y := 0; y < h; y++ {
			x := int(float64(w)*(t/(2*math.Pi)+float64(i)/4)+float64(y)*.32+6*math.Sin(t*2+float64(y)/15+float64(i))) + seed + w
			for j := 0; j < 4; j++ {
				im.SetColorIndex((x+j)%w, y, 0)
			}
		}
	}
}
