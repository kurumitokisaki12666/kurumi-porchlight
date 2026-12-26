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
		if answer < 0 || answer >= len(choices) || len(choices) != 9 || !mixedGrid(choices) {
			t.Fatal(answer)
		}
		seen := map[string]bool{}
		prefix, suffix := map[string]int{}, map[string]int{}
		for _, c := range choices {
			for n := 2; n <= 3; n++ {
				prefix[c[:n]]++
				suffix[c[Length-n:]]++
			}
		}
		for _, c := range choices {
			for n := 2; n <= 3; n++ {
				want := 3
				if prefix[c[:n]] != want || suffix[c[Length-n:]] != want {
					t.Fatal("unbalanced ends", choices)
				}
			}
		}
		for i, code := range choices {
			if seen[code] || len(code) != 6 || strings.Trim(code, alphabet) != "" || !strings.ContainsAny(code, digits) || !strings.ContainsAny(code, letters) || !strings.ContainsAny(code, symbols) {
				t.Fatal(choices)
			}
			seen[code] = true
			for _, other := range choices[:i] {
				diff := 0
				for j := range code {
					if code[j] != other[j] {
						diff++
					}
				}
				if diff < 2 {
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

func TestTemporalOcclusion(t *testing.T) {
	const frames = 16
	for startHalf := 0; startHalf < 2; startHalf++ {
		visible := make([]int, Length)
		for f := 0; f < frames; f++ {
			set := occludedSet(f, startHalf)
			isHidden := map[int]bool{set[0]: true, set[1]: true, set[2]: true}
			if len(isHidden) != 3 {
				t.Fatalf("startHalf=%d frame=%d: occluded indices must be 3 distinct slots: %v", startHalf, f, set)
			}
			leftVis, rightVis := 0, 0
			for i := 0; i < Length; i++ {
				if !isHidden[i] {
					visible[i]++
					if i < Length/2 {
						leftVis++
					} else {
						rightVis++
					}
				}
			}
			if leftVis > 1 && rightVis > 1 {
				t.Fatalf("startHalf=%d frame=%d: both halves exposed >1 char (%d/%d)", startHalf, f, leftVis, rightVis)
			}
		}
		for i, v := range visible {
			if v < 8 {
				t.Fatalf("startHalf=%d char=%d: expected >=8 visible frames out of %d, got %d", startHalf, i, frames, v)
			}
		}
	}

	// Simulate an attacker filtering all 9 choices using every visible char of a single frame.
	for range 300 {
		choices, answerIdx := problem()
		answer := choices[answerIdx]
		for startHalf := 0; startHalf < 2; startHalf++ {
			for f := 0; f < frames; f++ {
				set := occludedSet(f, startHalf)
				isHidden := map[int]bool{set[0]: true, set[1]: true, set[2]: true}
				remaining := 0
				for _, c := range choices {
					match := true
					for pos := 0; pos < Length; pos++ {
						if !isHidden[pos] && c[pos] != answer[pos] {
							match = false
							break
						}
					}
					if match {
						remaining++
					}
				}
				if remaining < 2 {
					t.Fatalf("startHalf=%d frame=%d: single frame narrowed choices to %d (answer=%q choices=%v)",
						startHalf, f, remaining, answer, choices)
				}
			}
		}
	}
}

