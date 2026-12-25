package platform

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"log"
	"os"
	"path/filepath"
	"porchlight/internal/antispam"
	"porchlight/internal/store"
	"porchlight/internal/supervisor"
	"porchlight/internal/tg"
	"regexp"
	"strings"
	"time"
)

type removal struct {
	action, created, bot string
	until                time.Time
}

type Host struct {
	removals    map[int64]removal
	nextCleanup time.Time
	*store.DB
	cipher       cipher.AEAD
	sup          *supervisor.Supervisor
	admin, botID int64
	max          int
	replace      map[int64]time.Time
	attempts     map[int64][]time.Time
}

func Run(ctx context.Context) int {
	key, e := newCipher(os.Getenv("PLATFORM_SECRET"))
	if e != nil {
		log.Print(e)
		return 2
	}
	token := tg.Env("HOST_BOT_TOKEN", "")
	admin := tg.ID(os.Getenv("ADMIN_ID"))
	if token == "" || admin <= 0 {
		log.Print("请填写 HOST_BOT_TOKEN 和 ADMIN_ID")
		return 2
	}
	data, e := filepath.Abs(tg.Env("DATA_DIR", "data"))
	if e != nil {
		return 1
	}
	db, e := open(filepath.Join(data, "platform.db"))
	if e != nil {
		log.Print("平台库打开失败")
		return 1
	}
	defer db.Close()
	if !acceptsKey(db, key) {
		log.Print("无法解密已有绑定，请检查原密钥及数据库。未更改启动状态。")
		return 2
	}
	service, e := antispam.Serve(antispam.New(antispam.Config{DB: db.DB, Key: tg.Env("CAS_API_KEY", ""), Shared: true}))
	if e != nil {
		log.Print("本地反广告服务启动失败")
		return 1
	}
	defer service.Close()
	h := &Host{DB: db, cipher: key, admin: admin, max: max(1, tg.Num("MAX_TENANTS", 25)), replace: map[int64]time.Time{}, attempts: map[int64][]time.Time{}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	b, e := tg.New(token, h.handle, cancel)
	if e != nil {
		return 1
	}
	me, e := b.GetMe(ctx)
	if e != nil {
		log.Print("本体 Token 无效或网络异常")
		return 1
	}
	h.botID = me.ID
	h.sup = supervisor.New(supervisor.Config{Data: data, URL: service.URL, Secret: service.Token, MessageLog: tg.Bool("TENANT_MESSAGE_LOG", true), DisableBroadcast: tg.Bool("TENANT_DISABLE_BROADCAST", false), OnError: func(id int64, msg string) {
		db.Exec("UPDATE tenants SET status='error' WHERE owner_id=?", id)
		short, done := context.WithTimeout(ctx, 5*time.Second)
		defer done()
		tg.API{Bot: b, Ctx: short}.Send(id, msg, nil)
	}})
	defer h.sup.Close()
	for _, r := range h.Rows("SELECT * FROM tenants WHERE status='running' AND NOT EXISTS (SELECT 1 FROM users WHERE user_id=owner_id AND banned=1)") {
		h.start(r)
	}
	b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "start", Description: "召唤分身"}, {Command: "menu", Description: "我的分身"}, {Command: "help", Description: "帮助"}, {Command: "reverify", Description: "重新验证"}}})
	log.Printf("狂三本体 @%s 已苏醒，上限 %d", me.Username, h.max)
	b.Start(ctx)
	return 0
}
func (h *Host) tenant(id int64) store.Row { return h.One("SELECT * FROM tenants WHERE owner_id=?", id) }
func (h *Host) start(r store.Row) {
	id := r.Int("owner_id")
	token, e := decrypt(h.cipher, r["token_enc"])
	status := "running"
	if e != nil || h.sup.Start(id, token) != nil {
		status = "error"
		log.Printf("分身 %d 启动失败，请检查密钥和数据目录", id)
	}
	h.Run("UPDATE tenants SET status=?,updated_at=? WHERE owner_id=?", status, time.Now().UnixMilli(), id)
}
func (h *Host) stop(id int64, remove bool) bool {
	delete(h.removals, id)
	delete(h.replace, id)
	h.sup.Stop(id)
	h.Run("UPDATE tenants SET status='stopped',updated_at=? WHERE owner_id=?", time.Now().UnixMilli(), id)
	if remove && id > 0 && h.tenant(id) != nil {
		if os.RemoveAll(h.sup.Dir(id)) != nil {
			return false
		}
		h.Run("DELETE FROM tenants WHERE owner_id=?", id)
	}
	return true
}
func (h *Host) menu(api tg.API, id int64) {
	r := h.tenant(id)
	if r == nil {
		api.Send(id, "🕰 狂三的刻刻帝 · 每人可绑定一个自己的 Bot。", tg.Keys{{tg.B("召唤我的分身", "bind")}})
		return
	}
	toggle := tg.B("唤醒", "wake")
	if r["status"] == "running" {
		toggle = tg.B("休息", "sleep")
	}
	api.Send(id, "🕰 分身 No."+r["clone_no"]+" @"+r["bot_username"]+" · "+r["status"], tg.Keys{{toggle, tg.B("更换 Token", "replace")}, {tg.B("删除分身", "delete"), tg.B("刷新", "home")}})
}
func (h *Host) challenge(api tg.API, id int64) {
	c := tg.EmojiChallenge()
	h.Run("INSERT OR REPLACE INTO challenges(user_id,answer,kind,expires_at) VALUES(?,?,?,?)", id, c.Answer[5:], c.Kind, c.Until.UnixMilli())
	api.Send(id, "🕰 本体验证 · "+c.Text, c.Keys)
}
func (h *Host) adminCmd(api tg.API, text string) bool {
	cmd, arg, _ := strings.Cut(text, " ")
	id := tg.ID(strings.TrimSpace(arg))
	switch cmd {
	case "/admin":
		rs := h.Rows("SELECT * FROM tenants ORDER BY clone_no")
		s := fmt.Sprintf("分身 %d/%d", len(rs), h.max)
		for _, r := range rs {
			s += "\nNo." + r["clone_no"] + " @" + r["bot_username"] + " 主人 " + r["owner_id"] + " " + r["status"]
			if len(s) > 3000 {
				api.Send(h.admin, s, nil)
				s = ""
			}
		}
		if s != "" {
			api.Send(h.admin, s, nil)
		}
	case "/ban", "/unban", "/deltenant":
		if id <= 0 || cmd == "/ban" && id == h.admin {
			api.Send(h.admin, "请检查用户 ID", nil)
			return true
		}
		if cmd != "/deltenant" {
			h.Run("INSERT INTO users(user_id,created_at,banned) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET banned=excluded.banned,verify_fails=0,verify_locked_until=0", id, time.Now().UnixMilli(), cmd == "/ban")
		}
		if cmd != "/unban" && !h.stop(id, cmd == "/deltenant") {
			api.Send(h.admin, "删除失败，请检查数据目录。", nil)
			return true
		}
		api.Send(h.admin, "操作已完成", nil)
	default:
		return false
	}
	return true
}

var tokenPattern = regexp.MustCompile(`[0-9]{5,}:[A-Za-z0-9_-]{30,}`)

func (h *Host) handle(api tg.API, u *models.Update) {
	if m := u.EditedMessage; tg.Private(m) {
		if tokenPattern.MatchString(m.Text) {
			api.Delete(m.Chat.ID, m.ID)
		}
		return
	}
	var id int64
	var text, action, name string
	if q := u.CallbackQuery; q != nil {
		if !tg.Valid(q) {
			return
		}
		api.Ack(q, "")
		id = q.From.ID
		name = q.From.Username
		action = q.Data
	} else if m := u.Message; tg.Private(m) {
		id = m.Chat.ID
		name = m.From.Username
		text = strings.TrimSpace(m.Text)
		if tokenPattern.MatchString(text) {
			api.Delete(id, m.ID)
		}
		if id == h.admin && h.adminCmd(api, text) {
			return
		}
	} else {
		return
	}
	now := time.Now()
	if !now.Before(h.nextCleanup) {
		h.nextCleanup = now.Add(time.Minute)
		for k, v := range h.removals {
			if !now.Before(v.until) {
				delete(h.removals, k)
			}
		}
		for k, v := range h.replace {
			if !now.Before(v) {
				delete(h.replace, k)
			}
		}
		for k, v := range h.attempts {
			if len(v) == 0 || now.Sub(v[len(v)-1]) >= time.Minute {
				delete(h.attempts, k)
			}
		}
	}
	// Each destructive prompt is bound to one owner and one binding, and consumed
	// by the next interaction, including cancellation or opening a new prompt.
	pending := h.removals[id]
	delete(h.removals, id)
	h.Run("INSERT INTO users(user_id,username,created_at) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET username=excluded.username", id, name, now.UnixMilli())
	r := h.One("SELECT * FROM users WHERE user_id=?", id)
	if r.On("banned") {
		return
	}
	if text == "/reverify" {
		h.Run("UPDATE users SET verified_until=0 WHERE user_id=?", id)
		r["verified_until"] = "0"
	}
	if r.Int("verify_locked_until") > now.UnixMilli() {
		api.Send(id, "验证已锁定，请稍后重试。", nil)
		return
	}
	if r.Int("verified_until") <= now.UnixMilli() {
		ch := h.One("SELECT * FROM challenges WHERE user_id=? AND expires_at>?", id, now.UnixMilli())
		if ch == nil || !strings.HasPrefix(action, "vf:") || action == "vf:skip" {
			h.challenge(api, id)
			return
		}
		prefix := map[string]string{"math": "vf:m:", "emoji": "vf:e:"}[ch["kind"]]
		if prefix == "" || action != prefix+ch["answer"] {
			n := r.Int("verify_fails") + 1
			var lock int64
			if n >= 5 {
				lock = now.Add(10 * time.Minute).UnixMilli()
				n = 0
			}
			h.Run("UPDATE users SET verify_fails=?,verify_locked_until=? WHERE user_id=?", n, lock, id)
			if lock > 0 {
				api.Send(id, "请 10 分钟后重试。", nil)
			} else {
				h.challenge(api, id)
			}
			return
		}
		h.Run("DELETE FROM challenges WHERE user_id=?", id)
		h.Run("UPDATE users SET verified_until=?,verify_fails=0,verify_locked_until=0 WHERE user_id=?", now.Add(30*24*time.Hour).UnixMilli(), id)
		h.menu(api, id)
		return
	}
	tenant := h.tenant(id)
	if text == "/help" {
		api.Send(id, "向 @BotFather 创建 Bot，仅在信任站长时私聊发送 Token。发送 /menu 管理分身。", nil)
		return
	}
	switch action {
	case "bind", "replace":
		if action == "replace" && tenant != nil {
			h.replace[id] = now.Add(5 * time.Minute)
		}
		api.Send(id, "请发送 @BotFather 提供的完整 Token。仅在信任站长时绑定。", tg.Keys{{tg.B("取消", "home")}})
		return
	case "home":
		delete(h.replace, id)
	case "sleep":
		h.stop(id, false)
	case "wake":
		if tenant != nil {
			h.start(tenant)
		}
	case "delete":
		if tenant != nil {
			if h.removals == nil {
				h.removals = make(map[int64]removal)
			}
			confirm := removal{action: "remove:" + rand.Text(), created: tenant["created_at"], bot: tenant["bot_id"], until: now.Add(5 * time.Minute)}
			if api.Send(id, "永久删除 @"+tenant["bot_username"]+" 的全部分身数据？五分钟内有效。", tg.Keys{{tg.B("确认删除", confirm.action), tg.B("取消", "home")}}) > 0 {
				h.removals[id] = confirm
			}
		}
		return
	default:
		if strings.HasPrefix(action, "remove:") {
			if tenant == nil || pending.action != action || !now.Before(pending.until) || pending.created != tenant["created_at"] || pending.bot != tenant["bot_id"] {
				api.Send(id, "确认已失效，请重新操作。", nil)
				return
			}
			if !h.stop(id, true) {
				api.Send(id, "删除失败", nil)
				return
			}
		}
	}
	if token := tokenPattern.FindString(text); token != "" {
		replace := now.Before(h.replace[id])
		delete(h.replace, id)
		if tenant != nil && !replace {
			h.menu(api, id)
			return
		}
		arr := h.attempts[id]
		for len(arr) > 0 && now.Sub(arr[0]) >= time.Minute {
			arr = arr[1:]
		}
		if len(arr) >= 5 {
			api.Send(id, "请求过多，请稍后重试。", nil)
			return
		}
		h.attempts[id] = append(arr, now)
		b, e := tg.New(token, nil, func() {})
		if e != nil {
			return
		}
		ctx, cancel := context.WithTimeout(api.Ctx, 10*time.Second)
		defer cancel()
		me, e := b.GetMe(ctx)
		if e != nil || !me.IsBot {
			api.Send(id, "无法验证 Token，请检查后重试。", nil)
			return
		}
		if h.bind(id, me.ID, me.Username, token, replace) != nil {
			api.Send(id, "绑定失败，请确认名额、验证状态以及 Bot 是否已被绑定。", nil)
			return
		}
		h.start(h.tenant(id))
	}
	h.menu(api, id)
}
