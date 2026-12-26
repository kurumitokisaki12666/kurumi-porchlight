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
		if g.LoopCount != 0 {
			t.Fatalf("expected LoopCount=0 (infinite), got %d", g.LoopCount)
		}
		for fi, frame := range g.Image {
			if frame.Bounds().Dx() != 268 || frame.Bounds().Dy() != 104 {
				t.Fatalf("frame %d expected 268x104, got %v", fi, frame.Bounds())
			}
			if g.Delay[fi] != 12 {
				t.Fatalf("frame %d expected delay=12 (120ms), got %d", fi, g.Delay[fi])
			}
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
	// Verify independent block geometry: adjacent blocks keep >= minBlockGapPx even under max jitter (+/-1px).
	for i := 0; i < Length-1; i++ {
		_, _, x1, _ := blockBounds(39+slotPitch*i+1, 52)
		x0Next, _, _, _ := blockBounds(39+slotPitch*(i+1)-1, 52)
		if gap := x0Next - x1; gap < minBlockGapPx {
			t.Fatalf("adjacent block gap %dpx < %dpx between slot %d and %d", gap, minBlockGapPx, i, i+1)
		}
	}

	for range 300 {
		choices, answerIdx := problem()
		answer := choices[answerIdx]
		for startPhase := 0; startPhase < frameCount/2; startPhase++ {
			sched := occlusionSchedule(choices, answerIdx, startPhase)
			visible := make([]int, Length)
			occluded := make([]int, Length)
			prevSplit := -1
			for f := 0; f < frameCount; f++ {
				set := sched[f]
				isHidden := map[int]bool{set[0]: true, set[1]: true, set[2]: true}
				if len(isHidden) != 3 {
					t.Fatalf("phase=%d frame=%d: expected 3 distinct hidden blocks, got %v", startPhase, f, set)
				}
				leftHide, rightHide := 0, 0
				for i := 0; i < Length; i++ {
					if isHidden[i] {
						occluded[i]++
						if i < Length/2 {
							leftHide++
						} else {
							rightHide++
						}
					} else {
						visible[i]++
					}
				}
				if !((leftHide == 2 && rightHide == 1) || (leftHide == 1 && rightHide == 2)) {
					t.Fatalf("phase=%d frame=%d: expected 2+1 or 1+2 split, got %d+%d", startPhase, f, leftHide, rightHide)
				}
				if f%2 == 0 {
					if prevSplit == leftHide {
						t.Fatalf("phase=%d frame=%d: consecutive pairs did not alternate 2+1 / 1+2", startPhase, f)
					}
					prevSplit = leftHide
				}
				// Attacker filters all 9 choices using every visible char on this single frame.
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
					t.Fatalf("phase=%d frame=%d: single frame narrowed choices to %d (answer=%q choices=%v)",
						startPhase, f, remaining, answer, choices)
				}
			}
			for i := 0; i < Length; i++ {
				if occluded[i] == 0 {
					t.Fatalf("phase=%d slot=%d was never occluded across 16 frames", startPhase, i)
				}
				if visible[i] < 6 {
					t.Fatalf("phase=%d slot=%d visible only %d/16 frames, want >=6", startPhase, i, visible[i])
				}
			}
		}
	}
}

