// Package antispam implements the shared reputation client. nil means unknown.
package antispam

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const Timeout = 3000 * time.Millisecond
const Day = 24 * time.Hour

type Result struct {
	UserID  int64            `json:"userId"`
	Hits    []string         `json:"hits"`
	Checked map[string]*bool `json:"checked"`
}

func result(id int64, lols, cas *bool) Result {
	r := Result{id, []string{}, map[string]*bool{"lols": lols, "cas": cas}}
	for _, s := range []string{"lols", "cas"} {
		if b := r.Checked[s]; b != nil && *b {
			r.Hits = append(r.Hits, s)
		}
	}
	return r
}

type Config struct {
	DB                      *sql.DB
	Key, InternalURL, Token string
	Shared                  bool
}
type flight struct {
	done  chan struct{}
	value *bool
}
type Client struct {
	Config
	http             *http.Client
	now              func() time.Time
	mu               sync.Mutex
	pending          map[string]*flight
	available        float64
	last, pauseUntil time.Time
	failures         int
}

func New(c Config) *Client {
	tr := http.DefaultTransport
	if c.InternalURL != "" {
		tr = &http.Transport{IdleConnTimeout: 30 * time.Second}
		c.Key = ""
	}
	return &Client{Config: c, now: time.Now, available: 5, pending: make(map[string]*flight),
		http: &http.Client{Timeout: Timeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) Check(ctx context.Context, id int64) Result {
	empty := result(id, nil, nil)
	if id <= 0 {
		return empty
	}
	if c.InternalURL != "" {
		u, err := url.Parse(c.InternalURL)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || c.Token == "" {
			return empty
		}
		u.RawQuery = fmt.Sprintf("user_id=%d", id)
		var r Result
		if c.get(ctx, u.String(), c.Token, &r) != 200 || r.UserID != id {
			return empty
		}
		return result(id, r.Checked["lols"], r.Checked["cas"])
	}
	if c.Key == "" {
		return result(id, c.source(ctx, id, "lols"), nil)
	}
	ch := make(chan *bool, 1)
	go func() { ch <- c.source(ctx, id, "cas") }()
	lols := c.source(ctx, id, "lols")
	return result(id, lols, <-ch)
}

func (c *Client) get(ctx context.Context, addr, key string, dest any) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", "Porchlight/3.0 (Telegram anti-spam)")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return res.StatusCode
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || json.Unmarshal(body, dest) != nil {
		return 0
	}
	return 200
}

// Coalesce concurrent lookups for one ID/source without serializing network I/O.
func (c *Client) source(ctx context.Context, id int64, src string) *bool {
	k := fmt.Sprint(src, id)
	c.mu.Lock()
	if f := c.pending[k]; f != nil {
		c.mu.Unlock()
		select {
		case <-f.done:
			return f.value
		case <-ctx.Done():
			return nil
		}
	}
	f := &flight{done: make(chan struct{})}
	c.pending[k] = f
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, k); close(f.done); c.mu.Unlock() }()
	var banned bool
	var at int64
	if c.DB.QueryRowContext(ctx, "SELECT banned,checked_at FROM antispam_cache WHERE user_id=? AND platform=?", id, src).Scan(&banned, &at) == nil {
		ttl := 7 * Day
		if banned {
			ttl = 30 * Day
		}
		if age := c.now().Sub(time.UnixMilli(at)); age >= 0 && age < ttl {
			f.value = &banned
			return f.value
		}
	}
	if c.Shared && !c.allow(src) {
		return nil
	}
	var data struct {
		OK                  *bool
		Banned, Description any
	}
	addr := fmt.Sprintf("https://api.lols.bot/account?id=%d", id)
	key := ""
	if src == "cas" {
		addr = fmt.Sprintf("https://api.cas.chat/check?user_id=%d", id)
		key = c.Key
	}
	status := c.get(ctx, addr, key, &data)
	if c.Shared && src == "cas" {
		c.observe(status)
	}
	if status != 200 || data.OK == nil {
		return nil
	}
	if src == "lols" {
		value, valid := data.Banned.(bool)
		if !*data.OK || !valid {
			return nil
		}
		banned = value
	} else {
		description, _ := data.Description.(string)
		if !*data.OK && !strings.Contains(strings.ToLower(description), "not found") {
			return nil
		}
		banned = *data.OK
	}
	f.value = &banned
	_, err := c.DB.ExecContext(ctx, `INSERT OR REPLACE INTO antispam_cache(user_id,platform,banned,checked_at) VALUES(?,?,?,?)`, id, src, banned, c.now().UnixMilli())
	if err != nil && ctx.Err() == nil {
		log.Print("反广告缓存写入失败")
	}
	return f.value
}

func (c *Client) allow(src string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if src == "cas" && now.Before(c.pauseUntil) {
		return false
	}
	c.available = min(5, c.available+now.Sub(c.last).Seconds()*5)
	c.last = now
	if c.available < 1 {
		return false
	}
	c.available--
	return true
}
func (c *Client) observe(status int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if status != 401 && status != 403 && status != 429 {
		c.failures = 0
		return
	}
	c.failures++
	if c.failures == 3 {
		c.pauseUntil = c.now().Add(15 * time.Minute)
		c.failures = 0
		log.Print("警告：CAS 连续三次拒绝请求，暂停查询 15 分钟，请检查密钥和配额")
	}
}

var Levels = []string{"off", "loose", "standard", "strict"}
var Labels = map[string]string{"off": "关闭", "loose": "宽松", "standard": "标准", "strict": "严格"}

type Action int

const (
	Pass Action = iota
	Review
	Block
)

func (c *Client) Decide(ctx context.Context, id int64, level string, verified, trusted bool) (Action, string) {
	if trusted || level == "off" || (verified && level != "strict") {
		return Pass, ""
	}
	hits := c.Check(ctx, id).Hits
	if len(hits) == 0 {
		return Pass, ""
	}
	reason := "反广告库命中: " + strings.ToUpper(strings.Join(hits, "、"))
	if level == "loose" && len(hits) == 1 {
		return Review, reason
	}
	return Block, reason
}
