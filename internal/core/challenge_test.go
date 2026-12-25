package core

import (
	"strings"
	"testing"
	"time"
)

func (f *fixture) solve(id int64) {
	q := f.visitors[id].Question
	f.click(id, q.keyboard().InlineKeyboard[q.answer/2][q.answer%2].CallbackData)
}
func TestGIFVerification(t *testing.T) {
	f := fixtureFor(t)
	f.Set("verify_mode", "buttons")
	f.Set("antispam_level", "off")
	f.send(1, "来信")
	s := f.visitors[1]
	old := s.Question
	if len(old.choices[old.answer]) != 6 || len(old.keyboard().InlineKeyboard) != 5 {
		t.Fatal("bad challenge")
	}
	f.send(1, old.choices[old.answer])
	f.click(1, "vf:ok")
	f.click(1, old.prefix+"new")
	f.click(1, old.keyboard().InlineKeyboard[0][0].CallbackData)
	f.click(2, s.Question.prefix+"0")
	if s.failures != 0 || old.prefix == s.Question.prefix || len(s.Pending) != 1 || f.user(1).On("verified") {
		t.Fatal("stale, typed or foreign answer")
	}
	s.Question.until = time.Now().Add(-time.Minute)
	f.click(1, s.Question.prefix+"0")
	if strings.Count(f.all(), "sendAnimation") != 3 {
		t.Fatal("expiry")
	}
	q := s.Question
	for _, bad := range []string{"back", "8", "00", "A", ""} {
		f.click(1, q.prefix+bad)
	}
	if s.Question != q || s.failures != 0 {
		t.Fatal("invalid callback consumed challenge")
	}
	for _, row := range q.keyboard().InlineKeyboard {
		for _, b := range row {
			if len(b.CallbackData) > 64 || strings.Contains(b.CallbackData, q.choices[q.answer]) {
				t.Fatal("callback")
			}
		}
	}

	f.solve(1)
	f.click(1, q.prefix+"0")
	if !f.user(1).On("verified") || strings.Count(f.all(), "copyMessage") != 1 || len(s.Pending) != 0 {
		t.Fatal(f.all())
	}
}
func TestGIFCooldown(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(2, "hello")
	s := f.visitors[2]
	for range 5 {
		q := s.Question
		wrong := (q.answer + 1) % len(q.choices)
		f.click(2, q.keyboard().InlineKeyboard[wrong/2][wrong%2].CallbackData)
	}
	f.send(2, "/start")
	if s.lockedUntil.Before(time.Now()) || s.Question.message != 0 || f.user(2).On("verified") {
		t.Fatal("no cooldown")
	}
	s.lockedUntil = time.Time{}
	s.Challenges = nil
	f.send(2, "/start")
	f.solve(2)
	if !f.user(2).On("verified") {
		t.Fatal("cooldown did not end")
	}
}
