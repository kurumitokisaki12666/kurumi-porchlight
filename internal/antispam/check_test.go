package antispam

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"porchlight/internal/store"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type redirect struct{ target *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Host = r.target.Host
	clone.URL.Scheme = "http"
	return http.DefaultTransport.RoundTrip(clone)
}
func mock(t *testing.T, h http.HandlerFunc) *Client {
	db, e := store.Open(":memory:", "", nil, "")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c := New(Config{DB: db.DB, Key: "secret"})
	c.http.Transport = redirect{u}
	return c
}
func entries(c *Client) int {
	var n int
	c.DB.QueryRow("SELECT count(*) FROM antispam_cache").Scan(&n)
	return n
}
func TestResponses(t *testing.T) {
	for _, x := range []struct {
		name, cas, lols string
		status          int
		hits            []string
		cached          int
	}{
		{"both", `{"ok":true}`, `{"ok":true,"banned":true}`, 200, []string{"lols", "cas"}, 2},
		{"clean", `{"ok":false,"description":"Account Not Found"}`, `{"ok":true,"banned":false}`, 200, []string{}, 2},
		{"unknown", `{"ok":false,"description":"Error"}`, `{"ok":true,"banned":"false"}`, 200, []string{}, 0},
		{"invalid", `{bad`, `{"ok":false,"banned":true}`, 200, []string{}, 0},
		{"partial", `{"ok":true}`, `{}`, 200, []string{"cas"}, 1},
		{"denied", `{"ok":true}`, `{"ok":true,"banned":true}`, 401, []string{}, 0},
		{"limited", `{}`, `{}`, 429, []string{}, 0},
		{"offline", `{}`, `{}`, 503, []string{}, 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(x.status)
				if r.URL.Path == "/check" {
					if r.Header.Get("Authorization") != "Bearer secret" || r.UserAgent() == "" || r.URL.Query().Get("user_id") != "42" {
						t.Error("CAS request")
					}
					fmt.Fprint(w, x.cas)
				} else {
					if r.URL.RequestURI() != "/account?id=42" || r.Header.Get("Authorization") != "" {
						t.Error("LOLS request")
					}
					fmt.Fprint(w, x.lols)
				}
			})
			r := c.Check(t.Context(), 42)
			if !reflect.DeepEqual(r.Hits, x.hits) || entries(c) != x.cached {
				t.Fatal(r, entries(c))
			}
			if x.cached == 0 && (r.Checked["cas"] != nil || r.Checked["lols"] != nil) {
				t.Fatal("cached unknown")
			}
		})
	}
}
func TestTimeoutInParallel(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); <-r.Context().Done() })
	now := time.Now()
	a, _ := c.Decide(t.Context(), 1, "strict", true, false)
	if time.Since(now) > 4500*time.Millisecond || calls.Load() != 2 || entries(c) != 0 || a != Pass || c.http.Timeout != 3*time.Second {
		t.Fatal("timeout policy")
	}
}
func TestSharedTTLAndAuthentication(t *testing.T) {
	var cas, lols atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/check" {
			cas.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		} else {
			lols.Add(1)
			fmt.Fprint(w, `{"ok":true,"banned":false}`)
		}
	})
	now := time.Now()
	c.now = func() time.Time { return now }
	c.Shared = true
	service, e := Serve(c)
	if e != nil {
		t.Fatal(e)
	}
	defer service.Close()
	first := New(Config{InternalURL: service.URL, Token: "wrong"})
	if len(first.Check(t.Context(), 5).Hits) != 0 || entries(c) != 0 {
		t.Fatal("unauthorized request")
	}
	first.Token = service.Token
	second := New(Config{InternalURL: service.URL, Token: service.Token})
	var wg sync.WaitGroup
	for _, cli := range []*Client{first, second} {
		wg.Go(func() {
			r := cli.Check(context.Background(), 5)
			if !reflect.DeepEqual(r.Hits, []string{"cas"}) {
				t.Error(r)
			}
		})
	}
	wg.Wait()
	if cas.Load() != 1 || lols.Load() != 1 {
		t.Fatal("duplicate lookup")
	}
	now = now.Add(7 * Day)
	second.Check(t.Context(), 5)
	if cas.Load() != 1 || lols.Load() != 2 {
		t.Fatal("negative expiry")
	}
	now = now.Add(23 * Day)
	first.Check(t.Context(), 5)
	if cas.Load() != 2 || lols.Load() != 3 {
		t.Fatal("positive expiry")
	}
	service.Close()
	if r := first.Check(t.Context(), 5); r.Checked["cas"] != nil || r.Checked["lols"] != nil {
		t.Fatal("must not fall back")
	}
}
func TestCircuit(t *testing.T) {
	for _, status := range []int{401, 403, 429} {
		var cas, lols atomic.Int32
		c := mock(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/check" {
				cas.Add(1)
				w.WriteHeader(status)
			} else {
				lols.Add(1)
				fmt.Fprint(w, `{"ok":true,"banned":true}`)
			}
		})
		now := time.Now()
		c.now = func() time.Time { return now }
		c.Shared = true
		for i := 1; i <= 4; i++ {
			now = now.Add(time.Second)
			c.Check(t.Context(), int64(i))
		}
		if cas.Load() != 3 || lols.Load() != 4 || entries(c) != 4 {
			t.Fatal(status, cas.Load(), lols.Load())
		}
		now = now.Add(15 * time.Minute)
		c.Check(t.Context(), 5)
		if cas.Load() != 4 {
			t.Fatal("not recovered")
		}
	}
}
func TestBudget(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/check" {
			t.Error("missing key")
		}
	})
	c.Key = ""
	c.Shared = true
	now := time.Now()
	c.now = func() time.Time { return now }
	for i := 1; i <= 10; i++ {
		c.Check(t.Context(), int64(i))
	}
	if calls.Load() != 5 {
		t.Fatal(calls.Load())
	}
	now = now.Add(200 * time.Millisecond)
	c.Check(t.Context(), 20)
	if calls.Load() != 6 {
		t.Fatal("refill")
	}
}
func TestLevels(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); fmt.Fprint(w, `{"ok":true,"banned":true}`) })
	c.Key = ""
	for _, level := range Levels {
		if x, _ := c.Decide(t.Context(), 1, level, false, true); x != Pass {
			t.Fatal("trust")
		}
		if level != "strict" {
			if x, _ := c.Decide(t.Context(), 1, level, true, false); x != Pass {
				t.Fatal("verified")
			}
		}
	}
	c.Decide(t.Context(), 1, "off", false, false)
	if calls.Load() != 0 {
		t.Fatal("unexpected request")
	}
	for _, x := range []struct {
		level    string
		verified bool
		expected Action
	}{{"loose", false, Review}, {"standard", false, Block}, {"strict", true, Block}} {
		if a, s := c.Decide(t.Context(), 1, x.level, x.verified, false); a != x.expected || s != "反广告库命中: LOLS" {
			t.Fatal(a, s)
		}
	}
	c.Key = "key"
	if a, _ := c.Decide(t.Context(), 1, "loose", false, false); a != Block {
		t.Fatal("double hit")
	}
}

func TestSharedSlowCASPreservesLOLS(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/check" {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"ok":true,"banned":true}`)
	})
	c.Shared = true
	service, e := Serve(c)
	if e != nil {
		t.Fatal(e)
	}
	defer service.Close()
	worker := New(Config{InternalURL: service.URL, Token: service.Token})
	r := worker.Check(t.Context(), 42)
	if !reflect.DeepEqual(r.Hits, []string{"lols"}) || r.Checked["cas"] != nil || entries(c) != 1 {
		t.Fatalf("lost available result: %+v", r)
	}
}
