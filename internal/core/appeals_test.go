package core

import (
	"github.com/go-telegram/bot/models"
	"strings"
	"testing"
	"time"
)

func TestAppealDecisions(t *testing.T) {
	for _, op := range []string{"ok", "no", "trust"} {
		t.Run(op, func(t *testing.T) {
			f := fixtureFor(t)
			f.Set("antispam_level", "strict")
			f.hit(3)
			f.send(3, "你好")
			f.send(3, "你好")
			if strings.Count(f.all(), "申请解封") != 1 {
				t.Fatal(f.all())
			}
			f.Set(noticeKey(3), time.Now().Add(-10*time.Minute).UnixMilli())
			f.send(3, "你好")
			if strings.Count(f.all(), "申请解封") != 2 {
				t.Fatal("reminder")
			}
			f.click(3, "ap:start")
			s := f.visitors[3]
			if s.Appeal == nil || s.Appeal.Question.Kind == "buttons" {
				t.Fatal("missing challenge")
			}
			f.click(3, "vf:ok")
			f.click(3, s.Appeal.Question.Answer)
			if f.user(3).On("verified") || f.user(3).On("trusted") || s.Appeal.WaitingUntil.IsZero() {
				t.Fatal("premature pass")
			}
			f.send(3, "")
			f.send(3, strings.Repeat("文", 501))
			if !strings.Contains(f.all(), "1 到 500 字") || f.One("SELECT * FROM appeals") != nil {
				t.Fatal("text validation")
			}
			f.send(3, strings.Repeat("文", 500))
			f.click(3, "ap:start")
			if s.Appeal != nil || !strings.Contains(f.all(), "ap:ok:3") {
				t.Fatal("pending")
			}
			f.click(4, "ap:"+op+":3")
			forged := message(4, "")
			f.Handle(f.api, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "forged", Data: "ap:" + op + ":3", From: models.User{ID: 100}, Message: models.MaybeInaccessibleMessage{Message: forged}}})
			if f.One("SELECT * FROM appeals")["status"] != "pending" {
				t.Fatal("permissions")
			}
			f.click(100, "ap:"+op+":3")
			f.click(100, "ap:trust:3")
			r := f.One("SELECT * FROM appeals")
			if r["platforms"] != "LOLS" || r.Int("decided_at") == 0 || f.user(3).On("trusted") != (op == "trust") {
				t.Fatal(r)
			}
			want := "approved"
			if op == "no" {
				want = "rejected"
			}
			if r["status"] != want {
				t.Fatal(r)
			}
			f.click(3, "ap:start")
			if s.Appeal != nil {
				t.Fatal("duplicate")
			}
			if op == "ok" {
				f.send(3, "一次")
				f.solve(3)
				f.send(3, "第二次")
				if strings.Count(f.all(), "copyMessage 100") != 1 || f.Setting(onceKey(3), "") != "" {
					t.Fatal(f.all())
				}
			}
		})
	}
}
func TestAppealBoundaries(t *testing.T) {
	f := fixtureFor(t)
	f.hit(6)
	f.send(6, "你好")
	f.click(6, "ap:start")
	s := f.visitors[6]
	f.click(6, s.Appeal.Question.Answer)
	s.Appeal.WaitingUntil = time.Now().Add(-time.Second)
	f.send(6, "太迟了")
	if f.One("SELECT * FROM appeals") != nil {
		t.Fatal("expired")
	}
	f.send(100, "/ban 6")
	f.click(6, "ap:start")
	if f.visitors[6] != nil || !f.user(6).On("banned") {
		t.Fatal("manual ban")
	}
	f.send(100, "/unban 6")
	f.click(100, "set:appeal_on")
	f.send(6, "再试")
	f.click(6, "ap:start")
	if f.user(6).On("trusted") || f.Setting(onceKey(6), "") != "" || f.visitors[6].Appeal != nil {
		t.Fatal("unban exemption")
	}
	f.click(100, "set:appeal_on")
	f.Set("antispam_level", "off")
	f.send(8, "hello")
	f.click(8, "ap:start")
	if f.visitors[8].Appeal != nil {
		t.Fatal("not blocked")
	}
}
func TestSilentBanSwitch(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.Set("autoban_max", 1)
	for _, id := range []int64{7, 8} {
		f.send(id, "hello")
		f.solve(id)
		if id == 8 {
			f.click(100, "set:silent_ban")
		}
		before := f.all()
		f.send(id, "usdt")
		if !f.user(id).On("banned") || (f.all() == before) != (id == 8) {
			t.Fatal("silent ban", id)
		}
	}
}

func TestStandardOnceDoesNotBecomeVerified(t *testing.T) {
	f := fixtureFor(t)
	f.hit(42)
	f.send(42, "申请前")
	f.click(42, "ap:start")
	f.click(42, f.visitors[42].Appeal.Question.Answer)
	f.send(42, "请复核")
	f.click(100, "ap:ok:42")
	f.send(42, "/start")
	if f.Setting(onceKey(42), "") != "1" || f.visitors[42].Question.message != 0 {
		t.Fatal("start consumed one-time pass")
	}
	f.send(42, "放行一次")
	f.solve(42)
	f.send(42, "再次发送")
	if f.user(42).On("verified") || strings.Count(f.all(), "copyMessage 100") != 1 {
		t.Fatal("one-time exemption left a permanent pass")
	}
}

func TestAppealStaleButtons(t *testing.T) {
	f := fixtureFor(t)
	f.hit(5)
	f.send(5, "来信")
	f.click(5, "ap:start")
	s := f.visitors[5].Appeal
	old := s.Question.Answer
	f.click(5, s.Question.Keys[2][0].CallbackData)
	current := s.Question.Answer
	f.click(5, old)
	if old == current || s.Question.Answer != current || !s.WaitingUntil.IsZero() {
		t.Fatal("old button affected new question")
	}
	f.click(5, current)
	f.click(5, "ap:start")
	if f.visitors[5].Appeal != s || s.WaitingUntil.IsZero() || f.user(5).On("verified") {
		t.Fatal("appeal restarted or granted access")
	}
}

func TestApprovalWhileMessagesQueued(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(35, "first")
	f.send(35, "second")
	f.Run("INSERT INTO appeals(user_id,status,created_at) VALUES(35,'pending',1)")
	f.click(100, "ap:ok:35")
	f.Set("antispam_level", "standard")
	f.hit(35)
	f.solve(35)
	if strings.Count(f.all(), "copyMessage 100") != 1 || f.user(35).On("verified") || f.Setting(onceKey(35), "") != "" {
		t.Fatal("approval covered multiple queued messages")
	}
}
