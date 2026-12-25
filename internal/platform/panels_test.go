package platform

import (
	"encoding/json"
	"fmt"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/core"
	"porchlight/internal/store"
	"porchlight/internal/tg"
)

type request struct{ method, text, markup, scope, commands, mid string }

func TestHostJourney(t *testing.T) {
	db, err := open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Host{DB: db, admin: 7, max: 25}
	calls := make(chan request, 128)
	badUpload := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		param := r.FormValue
		method := path.Base(r.URL.Path)
		calls <- request{method, param("text"), param("reply_markup"), param("scope"), param("commands"), param("message_id")}
		switch method {
		case "answerCallbackQuery", "setMyCommands", "deleteMessage":
			fmt.Fprint(w, `{"ok":true,"result":true}`)
			return
		case "sendAnimation":
			file, _, e := r.FormFile("animation")
			if e != nil {
				t.Error(e)
			} else {
				defer file.Close()
				anim, e := gif.DecodeAll(file)
				if e != nil || len(anim.Image) < 2 || param("caption") != "" {
					t.Error("missing GIF or nonempty caption")
				}
			}
			select {
			case <-badUpload:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"Bad Request: upload failed"}`)
				return
			default:
			}
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":51}}`)
	}))
	defer server.Close()
	b, e := bot.New("123456:test", bot.WithSkipGetMe(), bot.WithServerURL(server.URL))
	if e != nil {
		t.Fatal(e)
	}
	api := tg.API{Bot: b, Ctx: t.Context()}
	take := func(method string) request {
		t.Helper()
		for len(calls) > 0 {
			r := <-calls
			if r.method == method {
				return r
			}
		}
		t.Fatalf("missing %s", method)
		return request{}
	}
	registerCommands(t.Context(), b, 7)
	for i := range 3 {
		r := take("setMyCommands")
		if !strings.Contains(r.commands, "reverify") || strings.Contains(r.commands, "deltenant") != (i == 2) {
			t.Fatal("wrong commands", r)
		}
		if i == 1 && !strings.Contains(r.scope, "all_private_chats") || i == 2 && !strings.Contains(r.scope, "chat_id") {
			t.Fatal("wrong command scope", r)
		}
	}
	user := models.User{ID: 42}
	msg := &models.Message{ID: 51, Chat: models.Chat{ID: 42, Type: "private"}, From: &user}
	send := func(text string) { msg.Text = text; h.handle(api, &models.Update{Message: msg}) }
	click := func(op string) {
		h.handle(api, &models.Update{CallbackQuery: &models.CallbackQuery{ID: "cb", From: user, Message: models.MaybeInaccessibleMessage{Message: msg}, Data: op}})
	}
	send("/start")
	intro := take("sendMessage")
	if !strings.Contains(intro.text, "时崎狂三") || !strings.Contains(intro.markup, "verify") {
		t.Fatal(intro)
	}
	click("help")
	if r := take("editMessageText"); r.mid != "51" || !strings.Contains(r.text, "AES-256-GCM") {
		t.Fatal(r)
	}
	click("verify")
	getKey := func() string {
		r := take("sendAnimation")
		var kb models.InlineKeyboardMarkup
		if json.Unmarshal([]byte(r.markup), &kb) != nil || len(kb.InlineKeyboard) != 4 || !strings.Contains(r.markup, "换图") {
			t.Fatal(r)
		}
		for _, row := range kb.InlineKeyboard[:3] {
			if len(row) != 3 || len(row[2].Text) != 6 || len(row[0].Text) != 6 || len(row[1].Text) != 6 {
				t.Fatal(row)
			}
		}
		return kb.InlineKeyboard[2][2].CallbackData
	}
	old := getKey()
	h.Run("UPDATE users SET verified_until=?,verify_fails=1 WHERE user_id=42", time.Now().Add(time.Hour).UnixMilli())
	send("/menu")
	if r := take("sendMessage"); r.text == intro.text || !strings.Contains(r.markup, "召唤我的分身") {
		t.Fatal(r)
	}
	click("bind")
	if r := take("editMessageText"); !strings.Contains(r.markup, "https://t.me/BotFather") || !strings.Contains(r.text, "站长") {
		t.Fatal(r)
	}
	row := func() store.Row { return h.One("SELECT * FROM users WHERE user_id=42") }
	badUpload <- true
	send("/reverify")
	getKey()
	take("sendMessage")
	if row().Int("verified_until") == 0 {
		t.Fatal("upload failure revoked access")
	}
	send("/reverify")
	key := getKey()
	if key == old || row().Int("verified_until") != 0 || row().Int("verify_fails") != 1 {
		t.Fatal("incorrect reset")
	}
	click("vf:e:0")
	click(old)
	if row().Int("verify_fails") != 1 || row().Int("verified_until") != 0 {
		t.Fatal("stale option accepted")
	}
	click(key)
	if row().Int("verified_until") == 0 {
		if row().Int("verify_fails") != 2 {
			t.Fatal("one click must submit")
		}
		fresh := getKey()
		if fresh == key {
			t.Fatal("wrong answer did not rotate challenge")
		}
		click(key)
		if row().Int("verify_fails") != 2 || row().Int("verified_until") != 0 {
			t.Fatal("old answer affected next challenge")
		}
		h.verdict(api, 42, row(), core.KeyPassed, time.Now())
	}
	if row().Int("verified_until") <= time.Now().Add(29*24*time.Hour).UnixMilli() || row().Int("verify_fails") != 0 || h.pads[42] != nil {
		t.Fatal("verification lifetime")
	}
	if r := take("sendMessage"); !strings.Contains(r.text, "契约成立") {
		t.Fatal(r)
	}
	h.Run("INSERT INTO tenants(owner_id,bot_id,bot_username,token_enc,created_at,updated_at,clone_no) VALUES(42,77,'demo_bot','never_show_this',1,1,3)")
	send("/start")
	welcome := take("sendMessage")
	send("/menu")
	panel := take("sendMessage")
	if !strings.Contains(welcome.text, "你回来了") || !strings.Contains(panel.text, "召唤于") || !strings.Contains(panel.markup, "https://t.me/demo_bot") || strings.Contains(panel.text, "never_show_this") {
		t.Fatal(welcome, panel)
	}
	click("delete")
	take("editMessageText")
	click("keep")
	if r := take("editMessageText"); !strings.Contains(r.text, "舍不得") || h.tenant(42) == nil {
		t.Fatal(r)
	}
	h.Run("UPDATE users SET verify_locked_until=? WHERE user_id=42", time.Now().Add(time.Minute).UnixMilli())
	send("/reverify")
	if r := take("sendMessage"); !strings.Contains(r.text, "停摆") || h.pads[42] != nil {
		t.Fatal("lock bypassed")
	}
}
