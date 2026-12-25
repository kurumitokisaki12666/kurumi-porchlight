package platform

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"github.com/go-telegram/bot/models"
	"log"
	"os"
	"path/filepath"
	"porchlight/internal/antispam"
	"porchlight/internal/core"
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
	pads        map[int64]*core.Keypad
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
		tg.API{Bot: b, Ctx: short}.Send(id, "🕰 刻刻帝的指针停下了……\n"+msg, tg.Keys{{tg.B("🌑 查看我的分身", "home")}})
	}})
	defer h.sup.Close()
	for _, r := range h.Rows("SELECT * FROM tenants WHERE status='running' AND NOT EXISTS (SELECT 1 FROM users WHERE user_id=owner_id AND banned=1)") {
		h.start(r)
	}
	registerCommands(ctx, b, h.admin)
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
func (h *Host) adminCmd(api tg.API, text string) bool {
	cmd, arg, _ := strings.Cut(text, " ")
	id := tg.ID(strings.TrimSpace(arg))
	switch cmd {
	case "/admin":
		rs := h.Rows("SELECT * FROM tenants ORDER BY clone_no")
		s := fmt.Sprintf("🕰 刻刻帝概览\n%s\n契约者 %d 人 · 分身 %d/%d", divider, h.One("SELECT count(*) n FROM users").Int("n"), len(rs), h.max)
		if len(rs) == 0 {
			s += "\n影子之中暂无分身。"
		}
		for _, r := range rs {
			s += "\nNo." + r["clone_no"] + " @" + r["bot_username"] + " 主人 " + r["owner_id"] + " " + state(r)
			if len(s) > 3000 {
				api.Send(h.admin, s, nil)
				s = ""
			}
		}
		api.Send(h.admin, s+"\n\n/ban 用户ID · /unban 用户ID\n/deltenant 用户ID · /reverify 重新验证自己", nil)
	case "/ban", "/unban", "/deltenant":
		if id <= 0 || cmd == "/ban" && id == h.admin {
			api.Send(h.admin, "请检查用户 ID", nil)
			return true
		}
		if cmd == "/deltenant" && h.tenant(id) == nil {
			api.Send(h.admin, "影子中没有这位用户的分身。", nil)
			return true
		}
		if cmd != "/deltenant" {
			h.Run("INSERT INTO users(user_id,created_at,banned) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET banned=excluded.banned,verify_fails=0,verify_locked_until=0", id, time.Now().UnixMilli(), cmd == "/ban")
		}
		delete(h.pads, id)
		if cmd != "/unban" && !h.stop(id, cmd == "/deltenant") {
			api.Send(h.admin, "删除失败，请检查数据目录。", nil)
			return true
		}
		notice := map[string]string{"/ban": "已封禁，分身已回到影子里休息。", "/unban": "已解封，可以自行唤醒分身。", "/deltenant": "分身已消散，名额已释放。"}
		api.Send(h.admin, fmt.Sprintf("🕰 %d · %s", id, notice[cmd]), nil)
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
	var mid int
	if q := u.CallbackQuery; q != nil {
		if !tg.Valid(q) {
			return
		}
		if !strings.HasPrefix(q.Data, "vf:") {
			api.Ack(q, "")
		}
		mid = q.Message.Message.ID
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
		for k, p := range h.pads {
			if p.Expired(now) {
				delete(h.pads, k)
			}
		}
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
		if strings.HasPrefix(action, "vf:") {
			api.Ack(u.CallbackQuery, "已被封禁")
		} else {
			api.Send(id, "影子暂时不会回应你。账号已被封禁，如有疑问请联系站长。", nil)
		}
		return
	}
	if !h.gate(api, id, r, text, action, u.CallbackQuery, mid, now) {
		return
	}
	tenant := h.tenant(id)
	if h.replace == nil {
		h.replace = make(map[int64]time.Time)
	}
	if h.attempts == nil {
		h.attempts = make(map[int64][]time.Time)
	}
	if text == "/menu" || action != "" {
		delete(h.replace, id)
	}
	banner := ""
	switch action {
	case "bind", "replace":
		if action == "bind" && tenant != nil {
			banner = "啊啦，你已经有一位分身了。"
			break
		}
		if action == "replace" && tenant == nil {
			banner = "先召唤一位分身，再来换钥匙吧。"
			break
		}
		if bindingView(tenant).show(api, id, mid) {
			h.replace[id] = now.Add(5 * time.Minute)
		}
		return
	case "keep":
		banner = "呵呵，舍不得了呢。她还在，什么都没删。"
	case "sleep":
		if tenant != nil {
			h.stop(id, false)
			banner = "月色正好。她已经回到影子里休息，来信记录和设置都替你留着。"
		}
	case "wake":
		if tenant != nil && tenant["status"] != "running" {
			h.start(tenant)
			if h.tenant(id)["status"] == "running" {
				banner = "听见了吗？指针又开始走了。请稍等片刻，再打开分身。"
			} else {
				banner = "她没能醒来。请检查钥匙，或联系站长。"
			}
		}
	case "delete":
		if tenant != nil {
			confirm := removal{action: "remove:" + rand.Text(), created: tenant["created_at"], bot: tenant["bot_id"], until: now.Add(5 * time.Minute)}
			if deleteView(tenant, confirm.action).show(api, id, mid) {
				if h.removals == nil {
					h.removals = make(map[int64]removal)
				}
				h.removals[id] = confirm
			}
			return
		}
	default:
		if strings.HasPrefix(action, "remove:") {
			if tenant == nil || pending.action != action || !now.Before(pending.until) || pending.created != tenant["created_at"] || pending.bot != tenant["bot_id"] {
				banner = "这次确认已经失效，分身数据没有改变。"
			} else if !h.stop(id, true) {
				banner = "消散未完成，请联系站长检查数据目录。"
			} else {
				banner = "🌑 No." + tenant["clone_no"] + " 已消散，记录和设置已清除。想再见她时，随时来找我。"
			}
		}
	}
	if token := tokenPattern.FindString(text); token != "" {
		replace := now.Before(h.replace[id])
		delete(h.replace, id)
		if tenant != nil && !replace {
			h.menuView(id, "我没有动原来的钥匙。请先点「更换 Token」，再发送新 Token。").show(api, id, mid)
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
			h.menuView(id, "这把钥匙没能打开门。请向 @BotFather 核对 Token 后再试。").show(api, id, mid)
			return
		}
		if h.bind(id, me.ID, me.Username, token, replace) != nil {
			h.menuView(id, "召唤未完成。请确认还有名额、验证有效，且机器人尚未被绑定。").show(api, id, mid)
			return
		}
		h.start(h.tenant(id))
		if h.tenant(id)["status"] == "running" {
			banner = "🕰 召唤成功。她睁开眼睛了。先去对她说声 /start，再把入口交给访客。好好使唤她吧。"
			if replace && tenant != nil {
				banner = "🔑 钥匙换好了。编号和记录都还在，去看看她吧。"
			}
		} else {
			banner = "契约已保存，但分身没能醒来。请联系站长。"
		}
	} else if now.Before(h.replace[id]) {
		api.Send(id, "没有找到完整的 Token。请从 @BotFather 复制整串发来。", tg.Keys{{tg.B("取消", "home")}})
		return
	}
	h.menuView(id, banner).show(api, id, mid)
}
