package captcha

import (
	"bytes"
	"fmt"
	"image/gif"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodes(t *testing.T) {
	for _, r := range alphabet {
		if len(paths[r]) == 0 {
			t.Fatal("missing glyph", r)
		}
	}
	for range 10000 {
		choices, answer := problem()
		if answer < 0 || answer >= len(choices) || len(choices) != 24 {
			t.Fatal(answer)
		}
		seen := map[string]bool{}
		for i, code := range choices {
			if seen[code] || len(code) != 6 || strings.Trim(code, alphabet) != "" || !strings.ContainsAny(code, digits) || !strings.ContainsAny(code, letters) || !strings.ContainsAny(code, symbols) {
				t.Fatal(choices)
			}
			seen[code] = true
			for k, other := range choices[:i] {
				diff := 0
				for j := range code {
					if code[j] != other[j] {
						diff++
					}
				}
				if diff < 3 || diff < 4 && (i/3 == k/3 || i-k == 3) {
					t.Fatal(choices)
				}
			}
		}
	}
}
func TestAnimation(t *testing.T) {
	for i, q := range []string{"7K#3MA", "R4?9T6", "8@F*3Y"} {
		data, e := render(q)
		if e != nil {
			t.Fatal(e)
		}
		g, e := gif.DecodeAll(bytes.NewReader(data))
		if e != nil || len(g.Image) != 16 || bytes.Equal(g.Image[0].Pix, g.Image[1].Pix) {
			t.Fatal("invalid animation", e)
		}
		for _, frame := range g.Image {
			seen := map[uint8]bool{}
			for _, v := range frame.Pix {
				seen[v] = true
			}
			if len(seen) < 5 {
				t.Fatal("missing colours")
			}
		}
		if dir := os.Getenv("CAPTCHA_SAMPLES"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("captcha-%d.gif", i+1)), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
