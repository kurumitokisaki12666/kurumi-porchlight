package core

import (
	"strings"
	"testing"
	"time"
)

func TestGIFVerification(t *testing.T) {
	f := fixtureFor(t)
	f.Set("verify_mode", "math")
	f.Set("antispam_level", "off")
	f.send(1, "来信")
	s := f.visitors[1]
	f.click(1, "vf:ok")
	f.send(1, "999")
	s.Question.Until = time.Now().Add(-time.Minute)
	f.send(1, s.Question.Answer)
	if f.user(1).On("verified") || len(s.Pending) != 1 || strings.Count(f.all(), "sendAnimation") != 3 {
		t.Fatal(f.all())
	}
	f.send(1, s.Question.Answer)
	if !f.user(1).On("verified") || strings.Count(f.all(), "copyMessage") != 1 || len(s.Pending) != 0 {
		t.Fatal(f.all())
	}
}
