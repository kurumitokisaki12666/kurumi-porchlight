package captcha

import (
	"bytes"
	"fmt"
	"image/gif"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestArithmetic(t *testing.T) {
	for i := 0; i < 10000; i++ {
		q, a := problem()
		parts := strings.FieldsFunc(q, func(r rune) bool { return strings.ContainsRune("+-×=?", r) })
		x, _ := strconv.Atoi(parts[0])
		y, _ := strconv.Atoi(parts[1])
		want := x + y
		if strings.Contains(q, "-") {
			want = x - y
		}
		if strings.Contains(q, "×") {
			want = x * y
			if len(parts) == 3 {
				z, _ := strconv.Atoi(parts[2])
				want += z
			}
		} else if x < 10 || y < 10 {
			t.Fatal(q)
		}
		if a != want || a < 1 || a > 150 {
			t.Fatal(q, a)
		}
	}
}
func TestAnimation(t *testing.T) {
	for i, q := range []string{"27+18=?", "84-37=?", "6×4+5=?"} {
		data, e := render(q)
		if e != nil {
			t.Fatal(e)
		}
		g, e := gif.DecodeAll(bytes.NewReader(data))
		if e != nil || len(g.Image) != 16 || bytes.Equal(g.Image[0].Pix, g.Image[1].Pix) {
			t.Fatal("invalid animation", e)
		}
		if dir := os.Getenv("CAPTCHA_SAMPLES"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("captcha-%d.gif", i+1)), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
