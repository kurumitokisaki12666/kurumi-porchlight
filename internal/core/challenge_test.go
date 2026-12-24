package core

import (
	"strings"
	"testing"
	"time"
)

func (f *fixture) solve(id int64) {
	q := f.visitors[id].Question
	for _, ch := range q.answer {
		for _, row := range q.keyboard().InlineKeyboard {
			for _, button := range row {
				if button.Text == string(ch) {
					f.click(id, button.CallbackData)
				}
			}
		}
	}
}
func TestGIFVerification(t *testing.T) {
	f := fixtureFor(t)
	f.Set("verify_mode", "buttons")
	f.Set("antispam_level", "off")
	f.send(1, "来信")
	s := f.visitors[1]
	old := s.Question
	if len(old.answer) != 6 || len(old.keys) != 16 {
		t.Fatal("bad challenge")
	}
	f.send(1, old.answer)
	f.click(1, "vf:ok")
	f.click(1, old.prefix+"new")
	f.click(1, old.prefix+old.answer[:1])
	f.click(2, s.Question.prefix+"A")
	if s.Question.input != "" || old.prefix == s.Question.prefix || len(s.Pending) != 1 || f.user(1).On("verified") {
		t.Fatal("stale, typed or foreign answer")
	}
	s.Question.until = time.Now().Add(-time.Minute)
	f.click(1, s.Question.prefix+"A")
	if strings.Count(f.all(), "sendAnimation") != 3 {
		t.Fatal("expiry")
	}
	q := s.Question
	f.click(1, q.prefix+q.keys[:1])
	f.click(1, q.prefix+"back")
	if s.Question.input != "" {
		t.Fatal("backspace")
	}
	for _, row := range q.keyboard().InlineKeyboard {
		for _, b := range row {
			if len(b.CallbackData) > 64 || strings.Contains(b.CallbackData, q.answer) {
				t.Fatal("callback")
			}
		}
	}
	s.Question.answer = q.keys[:3] + q.keys[:3]
	f.solve(1)
	f.click(1, q.prefix+q.keys[:1])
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
		for range 6 {
			f.click(2, q.prefix+q.keys[:1])
		}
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
