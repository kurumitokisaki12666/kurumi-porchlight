package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"porchlight/internal/core"
	"porchlight/internal/platform"
	"porchlight/internal/store"
	"strings"
	"testing"
	"time"
)

// Only the test executable redirects Telegram and reputation endpoints.
type transport struct {
	addr   string
	worker bool
}

func (m transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if m.worker && req.URL.Host != "api.telegram.org" {
		return nil, fmt.Errorf("external request from worker")
	}
	r := req.Clone(req.Context())
	r.URL.Host = m.addr
	r.URL.Scheme = "http"
	return new(http.Transport).RoundTrip(r)
}
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--worker" {
		for _, k := range []string{"PLATFORM_SECRET", "HOST_BOT_TOKEN", "CAS_API_KEY"} {
			if _, ok := os.LookupEnv(k); ok {
				os.Exit(3)
			}
		}
		addr, e := os.ReadFile("../../mock-address")
		if e != nil {
			os.Exit(4)
		}
		http.DefaultTransport = transport{string(addr), true}

		code := run()
		os.WriteFile("exit", []byte(fmt.Sprint(code)), 0600)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

type object = map[string]any

func event(update, id int, text string) object {
	return object{"update_id": update, "message": object{"chat": object{"id": id, "type": "private"}, "from": object{"id": id, "first_name": "Tester"}, "text": text, "message_id": update, "date": 123}}
}
func TestHostAndWorker(t *testing.T) {
	data := t.TempDir()
	const token = "777777:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for k, v := range map[string]string{"DATA_DIR": data, "ADMIN_ID": "1234", "HOST_BOT_TOKEN": "888888:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "PLATFORM_SECRET": "test-only-internal-secret", "CAS_API_KEY": "only-host"} {
		t.Setenv(k, v)
	}
	file := filepath.Join(data, "platform.db")
	db, e := sql.Open("sqlite", file)
	if e != nil {
		t.Fatal(e)
	}
	schema, e := os.ReadFile("../../internal/platform/schema.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(string(schema) + "INSERT INTO users(user_id,verified_until,created_at) VALUES(55,9999999999999,1)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	host, child := make(chan object, 4), make(chan object, 4)
	host <- event(1, 55, token)
	// Exercise a new visitor and an existing verified correspondent separately.
	a, err := core.Open(core.Config{File: filepath.Join(data, "tenants", "55", "bot.db"), Owner: 55})
	if err != nil {
		t.Fatal(err)
	}
	a.Run("INSERT INTO users(id,verified,first_seen,last_seen) VALUES(66,1,1,1)")
	a.Close()
	child <- event(1, 67, "/start")
	child <- event(2, 66, "hello")
	animation := make(chan bool, 1)
	done := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/account":
			fmt.Fprint(w, `{"ok":true,"banned":false}`)
			return
		case "/check":
			if r.Header.Get("Authorization") != "Bearer only-host" {
				t.Error("CAS auth")
			}
			fmt.Fprint(w, `{"ok":false,"description":"not found"}`)
			return
		}
		isHost := strings.HasPrefix(r.URL.Path, "/bot888888:")
		r.ParseMultipartForm(1 << 20)
		var result any = true
		switch filepath.Base(r.URL.Path) {
		case "getMe":
			id := 777777
			if isHost {
				id = 888888
			}
			result = object{"id": id, "is_bot": true, "username": "test_bot"}
		case "getUpdates":
			if r.FormValue("allowed_updates") != `["message","edited_message","callback_query","message_reaction"]` {
				t.Error("allowed_updates", r.FormValue("allowed_updates"))
			}
			queue := child
			if isHost {
				queue = host
			}
			select {
			case u := <-queue:
				result = []object{u}
			case <-time.After(30 * time.Millisecond):
				result = []object{}
			}
		case "sendMessage", "editMessageText":
			result = object{"message_id": 100}
		case "sendAnimation":
			if r.FormValue("chat_id") != "67" || !strings.Contains(r.FormValue("reply_markup"), "换图") {
				t.Error("missing keypad")
			}
			result = object{"message_id": 102}
			animation <- true
		case "copyMessage":
			result = object{"message_id": 101}
			if r.FormValue("chat_id") == "55" {
				reply := event(3, 55, "received")
				reply["message"].(object)["reply_to_message"] = object{"message_id": 101}
				child <- reply
			} else if r.FormValue("chat_id") == "66" {
				done <- true
			}
		}
		json.NewEncoder(w).Encode(object{"ok": true, "result": result})
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if e = os.WriteFile(filepath.Join(data, "mock-address"), []byte(addr), 0600); e != nil {
		t.Fatal(e)
	}
	orig := http.DefaultTransport
	http.DefaultTransport = transport{addr, false}
	defer func() { http.DefaultTransport = orig }()
	ctx, stop := context.WithCancel(t.Context())
	exit := make(chan int, 1)
	go func() { exit <- platform.Run(ctx) }()
	select {
	case <-done:
		select {
		case <-animation:
		default:
			t.Error("no animation")
		}
		// Wait for the copyMessage response to be committed before requesting shutdown.
		db, _ := sql.Open("sqlite", filepath.Join(data, "tenants", "55", "bot.db"))
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
			var n int
			if db.QueryRow("SELECT count(*) FROM messages WHERE direction='out'").Scan(&n) == nil && n == 1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		db.Close()
	case <-time.After(15 * time.Second):
		t.Error("no roundtrip")
	}
	stop()
	if code := <-exit; code != 0 {
		t.Fatal(code)
	}
	d, e := store.Open(file, "", nil, "")
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if r := d.One("SELECT token_enc FROM tenants"); !strings.HasPrefix(r["token_enc"], "v1.") || strings.Contains(r["token_enc"], token) {
		t.Error("binding")
	}
	if d.One("SELECT count(*) n FROM antispam_cache")["n"] != "2" {
		t.Error("shared cache")
	}
	dir := filepath.Join(data, "tenants", "55")
	status, _ := os.ReadFile(filepath.Join(dir, "exit"))
	if string(status) != "0" {
		logs, _ := os.ReadFile(filepath.Join(dir, "tenant.log"))
		t.Fatalf("worker exit %s %s", status, logs)
	}
	b, e := store.Open(filepath.Join(dir, "bot.db"), "", nil, "")
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if b.One("SELECT count(*) n FROM antispam_cache")["n"] != "0" || b.One("SELECT count(*) n FROM messages WHERE direction IN ('in','out')")["n"] != "2" {
		t.Error("worker db")
	}
}
