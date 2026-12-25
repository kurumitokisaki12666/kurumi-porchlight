package core

import (
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"porchlight/internal/antispam"
	"porchlight/internal/tg"
	"strings"
	"sync"
	"testing"
	"time"
)

type fixture struct {
	*App
	api            tg.API
	mu             sync.Mutex
	calls          []string
	replies        []string
	badQuote       bool
	reactions      []string
	reactionStatus int
}

func fixtureFor(t *testing.T) *fixture {
	t.Setenv("ENABLE_CAS", "true")
	a, e := Open(Config{File: filepath.Join(t.TempDir(), "bot.db"), Owner: 100, Seed: true, Log: true, Max: 2, Window: 10})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.Close() })
	f := &fixture{App: a}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, fmt.Sprintf("%s %s %s %s", r.URL.Path, r.FormValue("chat_id"), r.FormValue("text"), r.FormValue("reply_markup")))
		if filepath.Base(r.URL.Path) == "copyMessage" {
			raw := r.FormValue("reply_parameters")
			f.replies = append(f.replies, raw)
			if f.badQuote && strings.Contains(raw, `"quote"`) {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"Bad Request: QUOTE_TEXT_INVALID"}`)
				return
			}
		}
		switch filepath.Base(r.URL.Path) {
		case "sendAnimation":
			file, _, err := r.FormFile("animation")
			if err != nil {
				t.Error(err)
			} else {
				defer file.Close()
				g, e := gif.DecodeAll(file)
				if e != nil || len(g.Image) < 2 || r.FormValue("caption") != "" || !strings.Contains(r.FormValue("reply_markup"), "换图") || strings.Contains(r.FormValue("reply_markup"), "退格") {
					t.Error("invalid animation", e)
				}
			}
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":9}}`)
		case "setMessageReaction":
			f.reactions = append(f.reactions, r.FormValue("chat_id")+"/"+r.FormValue("message_id")+"/"+r.FormValue("reaction"))
			if f.reactionStatus != 0 {
				w.WriteHeader(f.reactionStatus)
				fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":"message unavailable"}`, f.reactionStatus)
				return
			}
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		case "answerCallbackQuery", "deleteMessage":
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		default:
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, 100+len(f.calls))
		}
	}))
	t.Cleanup(s.Close)
	b, e := bot.New("123456:test", bot.WithSkipGetMe(), bot.WithServerURL(s.URL))
	if e != nil {
		t.Fatal(e)
	}
	f.api = tg.API{Bot: b, Ctx: t.Context()}
	return f
}
func (f *fixture) all() string { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.calls, "\n") }
func message(id int64, text string) *models.Message {
	return &models.Message{ID: 9, Text: text, From: &models.User{ID: id, FirstName: "顾客"}, Chat: models.Chat{Type: "private", ID: id}}
}
func (f *fixture) send(id int64, s string) { f.Handle(f.api, &models.Update{Message: message(id, s)}) }
func (f *fixture) click(id int64, s string) {
	m := message(id, "")
	if v := f.visitors[id]; v != nil && v.Appeal != nil && strings.HasPrefix(s, "ap:vf:") {
		m.ID = v.Appeal.MessageID
	}
	f.Handle(f.api, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "cb", From: models.User{ID: id}, Data: s, Message: models.MaybeInaccessibleMessage{Message: m}}})
}
func (f *fixture) hit(id int64) {
	f.Run("INSERT INTO antispam_cache VALUES(?,?,1,?)", id, "lols", time.Now().UnixMilli())
}
func TestReview(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "loose")
	f.Set("probation_on", "0")
	f.hit(1)
	f.send(1, "你好")
	if len(f.review) != 1 || f.user(1).On("banned") || !strings.Contains(f.all(), "反广告库命中: LOLS") || strings.Contains(f.all(), "copyMessage") {
		t.Fatal(f.all())
	}
	for key := range f.review {
		f.click(1, "allow:"+key)
		if len(f.review) != 1 {
			t.Fatal("visitor approved")
		}
		f.click(100, "allow:"+key)
	}
	if !strings.Contains(f.all(), "copyMessage 100") || f.user(1).On("trusted") {
		t.Fatal(f.all())
	}
}
func TestSilentAndTrust(t *testing.T) {
	f := fixtureFor(t)
	f.Set("appeal_on", 0)
	f.hit(2)
	f.send(2, "你好")
	f.send(2, "再见")
	if strings.Count(f.all(), "sendMessage") != 1 || !strings.Contains(f.all(), "信任并放行") {
		t.Fatal(f.all())
	}
	f.Run("UPDATE users SET last_cas_notice=last_cas_notice-86400000")
	f.send(2, "重试")
	if strings.Count(f.all(), "信任并放行") != 2 {
		t.Fatal(f.all())
	}
	for k := range f.review {
		f.click(100, "trust:"+k)
		break
	}
	if !f.user(2).On("trusted") || !strings.Contains(f.all(), "copyMessage 100") {
		t.Fatal(f.all())
	}
	f.Set("antispam_level", "strict")
	f.send(2, "再发")
	if strings.Count(f.all(), "copyMessage") != 2 {
		t.Fatal(f.all())
	}
}
func TestVerifyRelayReply(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(3, "第一条")
	f.solve(3)
	if !f.user(3).On("verified") {
		t.Fatal("not verified")
	}
	r := f.One("SELECT * FROM messages WHERE direction='in'")
	reply := message(100, "回信")
	reply.ID = 99
	reply.ReplyToMessage = &models.Message{ID: int(r.Int("admin_msg_id"))}
	f.Handle(f.api, &models.Update{Message: reply})
	if !strings.Contains(f.all(), "copyMessage 100") || !strings.Contains(f.all(), "copyMessage 3") {
		t.Fatal(f.all())
	}
	f.hit(3)
	f.Set("antispam_level", "strict")
	f.send(3, "严格")
	if !strings.Contains(f.all(), "已拦截") {
		t.Fatal(f.all())
	}
}
func TestPanelLevels(t *testing.T) {
	f := fixtureFor(t)
	for _, level := range []string{"strict", "off", "loose", "standard"} {
		f.click(100, "set:spam")
		if f.Setting("antispam_level", "") != level || !strings.Contains(f.all(), antispam.Labels[level]) {
			t.Fatal(level, f.all())
		}
	}
}
func TestLegacyAndBackup(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(4, "你好")
	f.solve(4)
	f.Run("UPDATE users SET cas_checked=1,cas_bad=1 WHERE id=4")
	f.Set("antispam_level", "standard")
	f.send(4, "不再依赖旧列")
	if strings.Count(f.all(), "copyMessage") != 2 {
		t.Fatal(f.all())
	}
	if e := f.backup(f.api); e != nil {
		t.Fatal(e)
	}
	files, _ := os.ReadDir(filepath.Dir(f.File))
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".backup") {
			t.Fatal(file.Name())
		}
	}
}
func TestFilters(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(5, "你好")
	f.solve(5)
	f.send(100, "/ar add 时间 | 全天")
	f.send(5, "时间")
	f.send(5, "Ｕ.Ｓ.Ｄ.Ｔ")
	if !strings.Contains(f.all(), "全天") || !strings.Contains(f.all(), "已拦截") {
		t.Fatal(f.all())
	}
	f.send(100, "/note 5 朋友")
	f.send(100, "/ban 5")
	if !f.user(5).On("banned") || f.user(5)["note"] != "朋友" {
		t.Fatal("admin commands")
	}
}

func TestOwnerWelcomeSeparateFromSettings(t *testing.T) {
	f := fixtureFor(t)
	f.send(100, "/start")
	if !strings.Contains(f.all(), "私聊信箱") || strings.Contains(f.all(), "set:spam") {
		t.Fatal(f.all())
	}
	f.click(100, "cmd:menu")
	if !strings.Contains(f.all(), "set:spam") {
		t.Fatal(f.all())
	}
}
