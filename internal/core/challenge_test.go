package core

import (
	"strings"
	"testing"
	"time"
)

func (f *fixture) solve(id int64) {
	f.visitors[id].Question.ready = time.Time{}
	q := f.visitors[id].Question
	f.click(id, q.keyboard().InlineKeyboard[q.answer/3][q.answer%3].CallbackData)
}
func TestGIFVerification(t *testing.T) {
	f := fixtureFor(t)
	f.Set("verify_mode", "buttons")
	f.Set("antispam_level", "off")
	f.send(1, "来信")
	s := f.visitors[1]
	old := s.Question
	if len(old.choices[old.answer]) != 6 || len(old.keyboard().InlineKeyboard) != 4 {
		t.Fatal("bad challenge")
	}
	f.send(1, old.choices[old.answer])
	f.click(1, "vf:ok")
	f.click(1, old.prefix+"new")
	f.click(1, old.keyboard().InlineKeyboard[0][0].CallbackData)
	f.click(2, s.Question.prefix+"0")
	if f.user(1).Int("verify_fails") != 0 || old.prefix == s.Question.prefix || len(s.Pending) != 1 || f.user(1).On("verified") {
		t.Fatal("stale, typed or foreign answer")
	}
	s.Question.until = time.Now().Add(-time.Minute)
	f.click(1, s.Question.prefix+"0")
	if strings.Count(f.all(), "sendAnimation") != 3 {
		t.Fatal("expiry")
	}
	q := s.Question
	for _, bad := range []string{"back", "9", "24", "-1", "+1", "023", "00", "A", ""} {
		f.click(1, q.prefix+bad)
	}
	if s.Question != q || f.user(1).Int("verify_fails") != 0 {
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
	for range 4 {
		f.click(2, s.Question.prefix+"new")
	}
	if len(s.Challenges) != 5 {
		t.Fatal("refresh budget")
	}
	for attempt := range 5 {
		if s.Question.message == 0 || f.user(2).Int("verify_fails") != int64(attempt) {
			t.Fatal("missing automatic replacement", attempt)
		}
		s.Question.ready = time.Time{}
		q := s.Question
		wrong := (q.answer + 1) % len(q.choices)
		f.click(2, q.keyboard().InlineKeyboard[wrong/3][wrong%3].CallbackData)
	}
	f.send(2, "/start")
	if f.user(2).Int("verify_locked_until") <= time.Now().UnixMilli() || s.Question.message != 0 || f.user(2).On("verified") {
		t.Fatal("no cooldown")
	}
	f.Run("UPDATE users SET verify_locked_until=0 WHERE id=2")
	s.Challenges = nil
	f.send(2, "/start")
	f.solve(2)
	if !f.user(2).On("verified") {
		t.Fatal("cooldown did not end")
	}
}

func TestCooldownSurvivesRestart(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(22, "/start")
	for range 5 {
		q := f.visitors[22].Question
		wrong := (q.answer + 1) % len(q.choices)
		f.click(22, q.keyboard().InlineKeyboard[wrong/3][wrong%3].CallbackData)
	}
	config := f.Config
	f.Close()
	a, err := Open(config)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	f.App = a
	before := strings.Count(f.all(), "sendAnimation")
	f.send(22, "/start")
	if strings.Count(f.all(), "sendAnimation") != before {
		t.Fatal("restart removed cooldown")
	}
}

func TestInstantClickAndOldButtons(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(11, "等验证")
	s := f.visitors[11]
	s.Question.ready = time.Now().Add(time.Minute)
	q := s.Question
	kb := q.keyboard().InlineKeyboard
	f.click(11, kb[q.answer/3][q.answer%3].CallbackData)
	if s.Question.message == 0 || s.Question.prefix == q.prefix || f.user(11).Int("verify_fails") != 1 || f.user(11).On("verified") {
		t.Fatal("instant click must consume the question and replace it")
	}
	fresh := s.Question
	for _, row := range kb {
		for _, b := range row {
			f.click(11, b.CallbackData)
		}
	}
	if s.Question != fresh || f.user(11).Int("verify_fails") != 1 || strings.Contains(f.all(), "copyMessage") {
		t.Fatal("old buttons mutated current challenge")
	}
	f.click(11, fresh.prefix+"new")
	if f.user(11).Int("verify_fails") != 1 {
		t.Fatal("refresh removed failures")
	}
	f.solve(11)
	if f.user(11).Int("verify_fails") != 0 || !f.user(11).On("verified") || strings.Count(f.all(), "copyMessage") != 1 {
		t.Fatal("recovery after instant click")
	}
}

func TestValidSingleTapAfterDisplay(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(31, "hello")
	q := f.visitors[31].Question
	if q.until.Sub(q.ready) != 5*time.Minute-600*time.Millisecond {
		t.Fatal("incorrect display window")
	}
	time.Sleep(time.Until(q.ready))
	f.click(31, q.keyboard().InlineKeyboard[q.answer/3][q.answer%3].CallbackData)
	if !f.user(31).On("verified") || strings.Count(f.all(), "copyMessage 100") != 1 || strings.Count(f.all(), "sendAnimation") != 1 {
		t.Fatal("single tap must pass")
	}
}

func TestEveryChoicePosition(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(85, "/start")
	s := f.visitors[85]
	original := s.Question
	original.ready = time.Time{}
	rows := original.keyboard().InlineKeyboard
	if len(rows) != 4 || len(rows[3]) != 1 || rows[3][0].Text != "换图" {
		t.Fatal("bad layout")
	}
	for i := range 9 {
		row := rows[i/3]
		if len(row) != 3 || row[i%3].Text != original.choices[i] {
			t.Fatal("bad label", i)
		}
		s.Question = original
		s.Question.answer = i
		f.click(85, row[i%3].CallbackData)
		if !f.user(85).On("verified") {
			t.Fatal("rejected valid button", i)
		}
		f.Run("UPDATE users SET verified=0 WHERE id=85")
	}
}
