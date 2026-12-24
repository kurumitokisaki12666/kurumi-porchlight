package core

import (
	"context"
	"crypto/rand"
	_ "embed"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"log"
	"os"
	"porchlight/internal/antispam"
	"porchlight/internal/store"
	"porchlight/internal/tg"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

type Config struct {
	Owner                             int64
	File, Mode                        string
	Log, Seed, DisableBroadcast       bool
	Retention, Probation, Window, Max int
	Spam                              antispam.Config
}

func ConfigEnv() Config {
	c := Config{Owner: tg.ID(os.Getenv("ADMIN_ID")), File: tg.Env("DB_PATH", "data/bot.db"), Mode: tg.Env("VERIFY_MODE", "mix"), Log: tg.Bool("MESSAGE_LOG", true), Seed: tg.Bool("DEFAULT_WORDS", true), DisableBroadcast: tg.Bool("DISABLE_BROADCAST", false), Retention: tg.Num("RETENTION_DAYS", 90), Probation: tg.Num("PROBATION_COUNT", 3), Window: tg.Num("RATE_LIMIT_WINDOW_SEC", 10), Max: tg.Num("RATE_LIMIT_MAX", 8)}
	c.Spam.InternalURL = tg.Env("ANTISPAM_API_URL", "")
	if c.Spam.InternalURL != "" {
		c.Spam.Token = os.Getenv("ANTISPAM_INTERNAL_TOKEN")
	} else {
		c.Spam.Key = tg.Env("CAS_API_KEY", "")
	}
	return c
}

type held struct {
	Msg   *models.Message
	Until time.Time
}
type session struct {
	Appeal     *appealState
	Question   tg.Question
	Challenges []time.Time
	Pending    []*models.Message
	Times      []time.Time
	Last       time.Time
}
type App struct {
	wordsCache []string
	*store.DB
	Config
	spam                         *antispam.Client
	visitors                     map[int64]*session
	review                       map[string]held
	input, announcement, confirm string
	confirmUntil, maintenance    time.Time
}

func Open(c Config) (*App, error) {
	db, e := store.Open(c.File, schema, map[string][]string{"users": {"trusted INTEGER NOT NULL DEFAULT 0", "last_away_notice INTEGER NOT NULL DEFAULT 0", "note TEXT NOT NULL DEFAULT ''", "passed_count INTEGER NOT NULL DEFAULT 0"}}, "")
	if e != nil {
		return nil, e
	}
	level := "standard"
	if !tg.Bool("ENABLE_CAS", true) {
		level = "off"
	}
	db.Run("INSERT OR IGNORE INTO settings VALUES('antispam_level',?)", level)
	c.Spam.DB = db.DB
	a := &App{DB: db, Config: c, spam: antispam.New(c.Spam), visitors: map[int64]*session{}, review: map[string]held{}}
	if e := a.migrateWords(); e != nil {
		db.Close()
		return nil, e
	}
	a.reloadWordsCache()
	a.clean()
	return a, nil
}
func (a *App) clean() {
	now := time.Now()
	if now.Before(a.maintenance) {
		return
	}
	a.maintenance = now.Add(time.Minute)
	for k, v := range a.visitors {
		if now.Sub(v.Last) > 30*time.Minute {
			delete(a.visitors, k)
		}
	}
	for k, v := range a.review {
		if now.After(v.Until) {
			delete(a.review, k)
		}
	}
	if a.Retention > 0 {
		a.Run("UPDATE messages SET text=NULL,media_id=NULL WHERE created_at<? AND (text IS NOT NULL OR media_id IS NOT NULL)", now.AddDate(0, 0, -a.Retention).UnixMilli())
	}
	a.Run("DELETE FROM hits WHERE created_at<?", now.AddDate(0, 0, -7).UnixMilli())
}
func Run(ctx context.Context) int {
	token := tg.Env("BOT_TOKEN", "")
	c := ConfigEnv()
	if token == "" || c.Owner <= 0 {
		log.Print("请填写 BOT_TOKEN 和 ADMIN_ID")
		return 2
	}
	a, e := Open(c)
	if e != nil {
		log.Print("打开私聊数据库失败")
		return 1
	}
	defer a.Close()
	return tg.Poll(ctx, token, a.Handle, []models.BotCommand{{Command: "start", Description: "开始对话"}, {Command: "help", Description: "使用帮助"}, {Command: "menu", Description: "主人面板"}})
}
func (a *App) user(id int64) store.Row { return a.One("SELECT * FROM users WHERE id=?", id) }
func label(u store.Row) string {
	return strings.TrimSpace(u["first_name"] + " @" + u["username"] + " · " + u["id"] + " " + u["note"])
}
func (a *App) trust(id int64) {
	a.Run("UPDATE users SET trusted=1,verified=1,verified_at=coalesce(verified_at,?) WHERE id=? AND banned=0", time.Now().UnixMilli(), id)
}
func (a *App) ban(id int64, reason string) {
	a.Run("UPDATE users SET banned=1,trusted=0,ban_reason=?,banned_at=? WHERE id=?", reason, time.Now().UnixMilli(), id)
	a.Run("DELETE FROM settings WHERE key IN (?,?)", onceKey(id), noticeKey(id))
	delete(a.visitors, id)
	for k, v := range a.review {
		if v.Msg.Chat.ID == id {
			delete(a.review, k)
		}
	}
}
func (a *App) Handle(api tg.API, u *models.Update) {
	a.clean()
	if r := u.MessageReaction; r != nil {
		a.react(api, r)
		return
	}
	if q := u.CallbackQuery; q != nil {
		if !tg.Valid(q) {
			return
		}
		if strings.HasPrefix(q.Data, "ap:") {
			a.appealCallback(api, q)
			return
		}
		if q.From.ID == a.Owner {
			a.callback(api, q)
		} else if strings.HasPrefix(q.Data, "vf:") {
			a.verify(api, q)
		}
		return
	}
	if m := u.EditedMessage; tg.Private(m) {
		a.edit(api, m)
		return
	}
	m := u.Message
	if !tg.Private(m) {
		return
	}
	if m.Chat.ID == a.Owner {
		a.admin(api, m)
		return
	}
	id := m.Chat.ID
	now := time.Now()
	prev := a.user(id)
	a.Run(`INSERT INTO users(id,username,first_name,first_seen,last_seen) VALUES(?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET username=excluded.username,first_name=excluded.first_name,last_seen=excluded.last_seen`, id, m.From.Username, m.From.FirstName, now.UnixMilli(), now.UnixMilli())
	user := a.user(id)
	if user.On("banned") {
		return
	}
	if a.appealText(api, m, user) {
		return
	}
	if m.Text == "/help" {
		api.Send(id, "直接发消息联系主人，发送 /start 开始验证。", nil)
		return
	}
	if strings.HasPrefix(m.Text, "/") && !strings.HasPrefix(m.Text, "/start") {
		return
	}
	s := a.visitors[id]
	if s == nil {
		s = &session{}
		a.visitors[id] = s
	}
	s.Last = now
	if !user.On("verified") && !user.On("trusted") && a.answerAnimation(api, id, s, m.Text) {
		return
	}
	once := a.Setting(onceKey(id), "") == "1"
	action, reason := a.spam.Decide(api.Ctx, id, a.Setting("antispam_level", "standard"), user.On("verified"), user.On("trusted") || once)
	start := strings.HasPrefix(m.Text, "/start")
	if action != antispam.Pass {
		s.Question = tg.Question{}
		s.Pending = nil
		if action == antispam.Block {
			a.block(api, m, user, reason)
			return
		}
		if start {
			api.Send(id, "请直接发送需要转交的消息。", nil)
			return
		}
		if !a.limited(s, now) {
			a.hold(api, m, user, reason)
		}
		return
	}
	if !user.On("verified") && !user.On("trusted") {
		if !start && len(s.Pending) < 10 && (!once || len(s.Pending) == 0) {
			s.Pending = append(s.Pending, m)
		}
		if start || now.After(s.Question.Until) {
			a.ask(api, id, s)
		} else {
			api.Send(id, "请先完成上方验证。", nil)
		}
		return
	}
	if start {
		api.Send(id, a.welcome(), nil)
		return
	}
	if !user.On("trusted") && a.limited(s, now) {
		return
	}
	if prev["first_name"] != user["first_name"] || prev["username"] != user["username"] {
		a.Run("UPDATE users SET announced=0 WHERE id=?", id)
	}
	if once {
		a.Run("DELETE FROM settings WHERE key=?", onceKey(id))
	}
	a.forward(api, m, false)
}
func (a *App) limited(s *session, now time.Time) bool {
	if a.Max == 0 || a.Window == 0 || a.Setting("rate_limit_on", "1") == "0" {
		return false
	}
	for len(s.Times) > 0 && now.Sub(s.Times[0]) >= time.Duration(a.Window)*time.Second {
		s.Times = s.Times[1:]
	}
	if len(s.Times) >= a.Max {
		return true
	}
	s.Times = append(s.Times, now)
	return false
}
func (a *App) welcome() string {
	if v := a.Setting("welcome_message", ""); v != "" {
		return v
	}
	return "现在可以直接发消息了。"
}
func (a *App) verify(api tg.API, q *models.CallbackQuery) {
	id := q.From.ID
	s := a.visitors[id]
	u := a.user(id)
	if s == nil || u == nil || u.On("banned") || u.On("verified") || s.Question.Answer == "" {
		api.Ack(q, "验证已结束，请重新发送消息")
		return
	}
	if s.Question.Kind == "math" {
		api.Ack(q, "请完成当前验证")
		return
	}
	if q.Data == "vf:trap" {
		a.Run("UPDATE users SET strikes=strikes+1 WHERE id=?", id)
		if u.Int("strikes") >= 1 {
			a.ban(id, "验证陷阱")
			api.Ack(q, "已封禁")
			api.Send(a.Owner, "验证陷阱自动封禁 "+label(u), nil)
		} else {
			api.Ack(q, "这是陷阱，再点一次将被封禁")
		}
		return
	}
	if time.Now().After(s.Question.Until) || q.Data != s.Question.Answer {
		api.Ack(q, "已换题")
		api.Delete(id, q.Message.Message.ID)
		a.ask(api, id, s)
		return
	}
	a.finishVerification(api, id, s, q)
}
func (a *App) finishVerification(api tg.API, id int64, s *session, q *models.CallbackQuery) {
	u := a.user(id)
	// A decision can change while the challenge is on screen.
	once := a.Setting(onceKey(id), "") == "1"
	action, reason := a.spam.Decide(api.Ctx, id, a.Setting("antispam_level", "standard"), false, u.On("trusted") || once)
	if once && len(s.Pending) > 0 {
		a.Run("DELETE FROM settings WHERE key=?", onceKey(id))
	}
	msgs := s.Pending
	s.Pending = nil
	s.Question = tg.Question{}
	if action != antispam.Pass {
		if q != nil {
			api.Ack(q, "")
		}
		for _, m := range msgs {
			if action == antispam.Block {
				a.block(api, m, u, reason)
			} else {
				a.hold(api, m, u, reason)
			}
		}
		return
	}
	a.Run("UPDATE users SET verified=1,verified_at=? WHERE id=?", time.Now().UnixMilli(), id)
	if q != nil {
		api.Ack(q, "验证通过")
		api.Edit(id, q.Message.Message.ID, "验证通过！"+a.welcome(), nil)
	} else {
		api.Send(id, "验证通过！"+a.welcome(), nil)
	}
	for _, m := range msgs {
		a.forward(api, m, false)
	}
}
func (a *App) block(api tg.API, m *models.Message, u store.Row, reason string) {
	id := u.Int("id")
	now := time.Now()
	a.offerAppeal(api, id)
	if a.Run("UPDATE users SET last_cas_notice=? WHERE id=? AND last_cas_notice<=?", now.UnixMilli(), id, now.Add(-24*time.Hour).UnixMilli()) == 0 {
		// A /start notice may precede the first actual message.
		if !strings.HasPrefix(m.Text, "/start") {
			for key, item := range a.review {
				if item.Msg.Chat.ID == id && strings.HasPrefix(item.Msg.Text, "/start") && now.Before(item.Until) {
					item.Msg = m
					a.review[key] = item
					break
				}
			}
		}
		return
	}
	key := rand.Text()[:16]
	a.review[key] = held{m, now.Add(24 * time.Hour)}
	if api.Send(a.Owner, "🛡️ "+reason+"，已拦截 "+label(u), tg.Keys{{tg.B("✅ 信任并放行", "trust:"+key)}}) == 0 {
		delete(a.review, key)
		a.Run("UPDATE users SET last_cas_notice=0 WHERE id=?", id)
	}
}
func (a *App) hold(api tg.API, m *models.Message, u store.Row, reason string) {
	key := rand.Text()[:16]
	a.review[key] = held{m, time.Now().Add(24 * time.Hour)}
	text := fmt.Sprintf("🔍 观察期审核\n%s\n%s\n%s", label(u), reason, tg.Clip(m.Text+m.Caption, 300))
	if api.Send(a.Owner, text, tg.Keys{{tg.B("放行", "allow:"+key), tg.B("放行并信任", "trust:"+key), tg.B("封禁", "deny:"+key)}}) == 0 {
		delete(a.review, key)
		api.Send(m.Chat.ID, "提交审核失败，请稍后重试。", nil)
		return
	}
	api.Send(m.Chat.ID, "消息已提交主人审核。", nil)
}
func (a *App) edit(api tg.API, m *models.Message) {
	id := m.Chat.ID
	target := a.Owner
	var mid int
	if id == a.Owner {
		r := a.One("SELECT * FROM messages WHERE admin_msg_id=? AND direction='out' ORDER BY id DESC LIMIT 1", m.ID)
		mid = int(r.Int("user_msg_id"))
		target = r.Int("user_id")
	} else {
		r := a.One("SELECT * FROM messages WHERE user_id=? AND user_msg_id=? AND direction='in' ORDER BY id DESC LIMIT 1", id, m.ID)
		mid = int(r.Int("admin_msg_id"))
		if mid == 0 {
			return
		}
		u := a.user(id)
		if u == nil || u.On("banned") {
			return
		}
		act, reason := a.spam.Decide(api.Ctx, id, a.Setting("antispam_level", "standard"), u.On("verified"), u.On("trusted"))
		if act == antispam.Block {
			a.block(api, m, u, reason)
			return
		}
		if act == antispam.Review {
			a.hold(api, m, u, reason)
			return
		}
		if !u.On("trusted") && a.filtered(api, u, m.Text+m.Caption) {
			return
		}
	}
	if mid <= 0 || target <= 0 {
		return
	}
	if m.Text != "" {
		api.Edit(target, mid, m.Text, nil)
	} else {
		api.EditMessageCaption(api.Ctx, &bot.EditMessageCaptionParams{ChatID: target, MessageID: mid, Caption: m.Caption})
	}
}
