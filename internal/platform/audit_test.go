package platform

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/supervisor"
	"porchlight/internal/tg"
)

func TestStaleRemoval(t *testing.T) {
	db, e := open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	h := &Host{DB: db, sup: supervisor.New(supervisor.Config{Data: t.TempDir()})}
	h.Run("INSERT INTO users(user_id,verified_until,created_at) VALUES(42,?,1)", time.Now().Add(time.Hour).UnixMilli())
	h.Run("INSERT INTO tenants(owner_id,bot_id,token_enc,created_at,updated_at) VALUES(42,7,'placeholder',123,123)")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "sendMessage") {
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":5}}`)
			return
		}
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer srv.Close()
	b, e := bot.New("123456:test", bot.WithSkipGetMe(), bot.WithServerURL(srv.URL))
	if e != nil {
		t.Fatal(e)
	}
	click := func(action string) {
		h.handle(tg.API{Bot: b, Ctx: context.Background()}, &models.Update{CallbackQuery: &models.CallbackQuery{From: models.User{ID: 42}, Data: action, Message: models.MaybeInaccessibleMessage{Message: &models.Message{Chat: models.Chat{ID: 42, Type: "private"}}}}})
	}
	click("delete")
	old := h.removals[42].action
	if old == "" {
		t.Fatal("missing confirmation")
	}
	click("home")
	click(old)
	click("remove:123")
	if h.tenant(42) == nil {
		t.Fatal("cancelled confirmation deleted tenant")
	}

	click("delete")
	pending := h.removals[42]
	pending.until = time.Now().Add(-time.Second)
	h.removals[42] = pending
	click(pending.action)
	if h.tenant(42) == nil {
		t.Fatal("expired confirmation")
	}
	click("delete")
	click(h.removals[42].action)
	if h.tenant(42) != nil {
		t.Fatal("valid confirmation ignored")
	}
}

func TestWrongKeyDoesNotChangeLaunchState(t *testing.T) {
	d, e := open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	original, _ := newCipher("original-key-for-test")
	wrong, _ := newCipher("different-key-for-test")
	d.Run("INSERT INTO tenants(owner_id,bot_id,token_enc,created_at,updated_at) VALUES(42,7,?,123,123)", encrypt(original, "example-token"))
	if acceptsKey(d, wrong) || !acceptsKey(d, original) || d.One("SELECT status FROM tenants")["status"] != "running" {
		t.Fatal("wrong key handling")
	}
}
