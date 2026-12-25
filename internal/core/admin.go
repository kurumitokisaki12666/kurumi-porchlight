package core

import (
	"crypto/rand"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"os"
	"path/filepath"
	"porchlight/internal/antispam"
	"porchlight/internal/store"
	"porchlight/internal/tg"
	"strconv"
	"strings"
	"time"
)

func (a *App) backup(api tg.API) error {
	f, e := os.CreateTemp(filepath.Dir(a.File), ".backup-*.db")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	f.Close()
	if _, e = a.Exec("VACUUM INTO ?", f.Name()); e != nil {
		return e
	}
	f, e = os.Open(f.Name())
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = api.SendDocument(api.Ctx, &bot.SendDocumentParams{ChatID: a.Owner, Document: &models.InputFileUpload{Filename: "porchlight-backup-" + time.Now().Format("20060102-150405") + ".db", Data: f}})
	return e
}
func split(s string) (string, string) {
	p, q, _ := strings.Cut(strings.TrimSpace(s), " ")
	return p, strings.TrimSpace(q)
}
func (a *App) target(m *models.Message, arg string) (store.Row, string) {
	if r := m.ReplyToMessage; r != nil {
		row := a.One("SELECT user_id FROM messages WHERE admin_msg_id=? ORDER BY id DESC LIMIT 1", r.ID)
		return a.user(row.Int("user_id")), arg
	}
	who, rest := split(arg)
	if strings.HasPrefix(who, "@") && len(who) > 1 {
		return a.One("SELECT * FROM users WHERE username=? COLLATE NOCASE ORDER BY last_seen DESC LIMIT 1", who[1:]), rest
	}
	return a.user(tg.ID(who)), rest
}
func (a *App) admin(api tg.API, m *models.Message) {
	send := func(s string) { api.Send(a.Owner, s, nil) }
	text := strings.TrimSpace(m.Text)
	if a.input != "" && !strings.HasPrefix(text, "/") && text != "" && m.ReplyToMessage == nil {
		text = a.input + " " + text
		a.input = ""
	}
	cmd, arg := split(text)
	switch cmd {
	case "/start":
		api.Send(a.Owner, "📬 私聊信箱已就绪\n\n把这个机器人的链接发给访客。收到来信后，直接回复消息或名片就能回信。\n\n用 /menu 调整过滤、观察期和离开提示。", tg.Keys{{tg.B("⚙️ 主人面板", "cmd:menu"), tg.B("📖 使用帮助", "cmd:help")}})
		return
	case "/menu", "⚙️", "/settings":
		a.settings(api, 0)
		return
	case "/appeals":
		rows := a.Rows("SELECT user_id FROM appeals WHERE status='pending' ORDER BY created_at LIMIT 10")
		if len(rows) == 0 {
			send("暂无待处理申诉")
		}
		for _, r := range rows {
			a.appealCard(api, r.Int("user_id"))
		}
		return
	case "/help":
		send("回复来信或名片即可回信。\n/menu /appeals /stats /backup /broadcast /cancel\n/ban /unban /banned /trust /untrust /trusted /id /note /find /history /r /del\n/words /addword /delword /filter_on /filter_off\n/autoban /autoban_set 10m 3 /autoban_on /autoban_off /autoban_reset\n/ar add 关键词 | 回复 /ar list /ar del 编号\n/awaymsg 文案 /welcome 文案")
		return
	case "/cancel":
		a.input = ""
		a.confirm = ""
		a.announcement = ""
		send("已取消")
		return
	case "/stats":
		x := a.One("SELECT count(*) n,sum(verified) v,sum(trusted) t,sum(banned) b FROM users")
		send(fmt.Sprintf("访客 %s · 已验证 %d · 信任 %d · 封禁 %d\n消息 %d · 今日活跃 %d", x["n"], x.Int("v"), x.Int("t"), x.Int("b"), a.One("SELECT count(*) n FROM messages WHERE direction!='card'").Int("n"), a.One("SELECT count(distinct user_id) n FROM messages WHERE created_at>=? AND direction!='card'", localDayStart(time.Now()).UnixMilli()).Int("n")))
		return
	case "/backup":
		if a.backup(api) != nil {
			send("备份失败，请检查磁盘与发送权限。")
		}
		return
	case "/broadcast":
		if a.DisableBroadcast {
			send("广播已关闭")
			return
		}
		if arg == "" {
			send("用法 /broadcast 公告")
			return
		}
		a.confirm = rand.Text()[:16]
		a.confirmUntil = time.Now().Add(5 * time.Minute)
		a.announcement = arg
		n := a.One("SELECT count(*) n FROM users WHERE verified=1 AND banned=0")
		api.Send(a.Owner, "确认发送给 "+n["n"]+" 人？\n"+arg, tg.Keys{{tg.B("确认", "go:"+a.confirm), tg.B("取消", "cancel:"+a.confirm)}})
		return
	case "/addword", "/delword":
		a.wordCommand(api, cmd, arg)
		return
	case "🗒️":
		a.wordPanel(api, 0, 0)
		return
	case "/words", "/banned", "/trusted":
		a.list(api, cmd[1:], 0)
		return
	case "/filter_on", "/filter_off", "/autoban_on", "/autoban_off":
		key, v, _ := strings.Cut(cmd[1:], "_")
		a.Set(key+"_on", map[bool]int{true: 1}[v == "on"])
		a.settings(api, 0)
		return
	case "/autoban":
		send("自动封禁 " + a.Setting("autoban_on", "1") + " · " + a.Setting("autoban_window_min", "10") + " 分钟内 " + a.Setting("autoban_max", "3") + " 次")
		return
	case "/autoban_set":
		x, y := split(arg)
		win, n := tg.ID(strings.TrimSuffix(x, "m")), tg.ID(y)
		if win < 1 || win > 10080 || n < 1 || n > 100 {
			send("用法 /autoban_set 10m 3")
			return
		}
		a.Set("autoban_window_min", win)
		a.Set("autoban_max", n)
		send("已更新")
		return
	case "/welcome", "/awaymsg":
		if arg == "-" {
			arg = ""
		}
		key := "welcome_message"
		if cmd == "/awaymsg" {
			key = "away_message"
		}
		a.Set(key, tg.Clip(arg, 1000))
		send("文案已保存")
		return
	case "/ar":
		op, v := split(arg)
		if op == "add" {
			k, r, _ := strings.Cut(v, "|")
			k = strings.TrimSpace(normalize(k))
			r = strings.TrimSpace(r)
			if k == "" || r == "" {
				send("用法 /ar add 关键词 | 回复")
				return
			}
			a.Run("INSERT INTO autoreplies(keyword,reply,created_at) VALUES(?,?,?) ON CONFLICT(keyword) DO UPDATE SET reply=excluded.reply", k, tg.Clip(r, 1000), time.Now().UnixMilli())
		} else if op == "del" {
			a.Run("DELETE FROM autoreplies WHERE id=?", tg.ID(v))
		}
		a.list(api, "ar", 0)
		return
	case "/find":
		like := "%" + strings.TrimPrefix(arg, "@") + "%"
		s := "搜索结果"
		for _, u := range a.Rows("SELECT * FROM users WHERE id=? OR username LIKE ? OR note LIKE ? OR first_name LIKE ? ORDER BY last_seen DESC LIMIT 20", tg.ID(arg), like, like, like) {
			s += "\n" + label(u)
		}
		send(s)
		return
	case "/del":
		if m.ReplyToMessage != nil {
			r := a.One("SELECT * FROM messages WHERE direction='out' AND admin_msg_id=? ORDER BY id DESC LIMIT 1", m.ReplyToMessage.ID)
			if r != nil {
				_, err := api.DeleteMessage(api.Ctx, &bot.DeleteMessageParams{ChatID: r.Int("user_id"), MessageID: int(r.Int("user_msg_id"))})
				if err == nil {
					send("已撤回")
					return
				}
			}
		}
		send("请回复可撤回的已发消息。")
		return
	}
	// Plain text only has a destination when the owner replies to a mapped message.
	if m.ReplyToMessage == nil && !strings.HasPrefix(cmd, "/") {
		send("请回复访客消息或名片，或使用 /r ID 内容。")
		return
	}
	u, rest := a.target(m, arg)
	if u == nil {
		send("请回复访客消息，或指定访客 ID。")
		return
	}
	id := u.Int("id")
	switch cmd {
	case "/id":
		send(label(u))
		return
	case "/ban":
		a.ban(id, "手动封禁")
	case "/unban":
		a.Run("UPDATE users SET banned=0,ban_reason='',strikes=0 WHERE id=?", id)
	case "/trust":
		if u.On("banned") {
			send("请先解封")
			return
		}
		a.trust(id)
	case "/untrust":
		a.Run("UPDATE users SET trusted=0 WHERE id=?", id)
	case "/note":
		if rest == "-" {
			rest = ""
		}
		a.Run("UPDATE users SET note=? WHERE id=?", tg.Clip(rest, 100), id)
	case "/autoban_reset":
		a.Run("DELETE FROM hits WHERE user_id=?", id)
	case "/history":
		s := label(u)
		for _, r := range a.Rows("SELECT * FROM messages WHERE user_id=? AND direction!='card' ORDER BY id DESC LIMIT 15", id) {
			s += "\n" + r["direction"] + " " + r["type"] + " " + tg.Clip(r["text"], 150)
		}
		send(s)
		return
	case "/r":
		if rest == "" {
			send("用法 /r ID 内容")
			return
		}
		mid := api.Send(id, rest, nil)
		if mid > 0 {
			copy := *m
			copy.Text = rest
			a.record(id, "out", &copy, mid, m.ID)
		} else {
			send("发送失败")
		}
		return
	default:
		if strings.HasPrefix(cmd, "/") {
			send("发送 /help 查看命令")
			return
		}
		sent, e := a.copyWithReply(api, m, &bot.CopyMessageParams{ChatID: id, FromChatID: a.Owner, MessageID: m.ID})
		if e != nil {
			send("发送失败")
			return
		}
		a.record(id, "out", m, sent.ID, m.ID)
		return
	}
	send("已更新 " + label(a.user(id)))
}
func (a *App) settings(api tg.API, mid int) {
	level := antispam.Labels[a.Setting("antispam_level", "standard")]
	text := "⚙️ 设置\n验证：彩色动态图 · 24 选 1\n🛡️ 反广告强度：" + level + "\n关闭不查。宽松单库命中送审、双库拦截。标准命中即拦截。严格还检查已验证访客。信任访客始终豁免。"
	keys := tg.Keys{{tg.B("🛡️ 反广告强度："+level, "set:spam")}}
	for _, v := range [][2]string{{"silent_ban", "静默封禁"}, {"appeal_on", "允许申诉"}, {"filter_on", "屏蔽词"}, {"probation_on", "观察期"}, {"rate_limit_on", "限流"}, {"autoban_on", "自动封禁"}, {"away_on", "离开回复"}} {
		def := "1"
		if v[0] == "away_on" || v[0] == "silent_ban" {
			def = "0"
		}
		keys = append(keys, []tg.Button{tg.B(v[1]+"："+map[bool]string{true: "开", false: "关"}[a.Setting(v[0], def) == "1"], "set:"+v[0])})
	}
	keys = append(keys, []tg.Button{tg.B("🗒️ 屏蔽词", "words:0"), tg.B("封禁", "banned:0"), tg.B("自动回复", "ar:0")}, []tg.Button{tg.B("欢迎语", "input:welcome"), tg.B("离开文案", "input:awaymsg"), tg.B("规则", "input:autoban_set")}, []tg.Button{tg.B("统计", "cmd:stats"), tg.B("备份", "cmd:backup"), tg.B("帮助", "cmd:help")})
	if mid > 0 {
		api.Edit(a.Owner, mid, text, keys)
	} else {
		api.Send(a.Owner, text, keys)
	}
}
func (a *App) list(api tg.API, kind string, page int) {
	if kind == "words" {
		a.wordPanel(api, 0, page)
		return
	}
	query := map[string]string{"ar": "SELECT id,keyword||' → '||reply title FROM autoreplies", "banned": "SELECT id,first_name title FROM users WHERE banned=1", "trusted": "SELECT id,first_name title FROM users WHERE trusted=1"}[kind]
	if query == "" {
		return
	}
	page = max(0, min(page, 1000000))
	rows := a.Rows(query+" ORDER BY id LIMIT 9 OFFSET ?", 8*page)
	var keys tg.Keys
	for _, r := range rows[:min(8, len(rows))] {
		keys = append(keys, []tg.Button{tg.B("移除 "+r["id"]+" "+tg.Clip(r["title"], 32), "remove:"+kind+":"+r["id"])})
	}
	nav := []tg.Button{}
	if page > 0 {
		nav = append(nav, tg.B("上一页", kind+":"+strconv.Itoa(page-1)))
	}
	if len(rows) > 8 {
		nav = append(nav, tg.B("下一页", kind+":"+strconv.Itoa(page+1)))
	}
	if len(nav) > 0 {
		keys = append(keys, nav)
	}
	if kind == "ar" {
		keys = append(keys, []tg.Button{tg.B("添加", "input:ar add")})
	}
	api.Send(a.Owner, fmt.Sprintf("第 %d 页 · 点击移除对应条目", page+1), keys)
}
func next(choices []string, v string) string {
	for i, x := range choices {
		if x == v {
			return choices[(i+1)%len(choices)]
		}
	}
	return choices[0]
}
func (a *App) callback(api tg.API, q *models.CallbackQuery) {
	op, v, _ := strings.Cut(q.Data, ":")
	mid := q.Message.Message.ID
	id := tg.ID(v)
	ack := func(s string) { api.Ack(q, s) }
	switch op {
	case "set":
		switch v {
		case "spam":
			a.Set("antispam_level", next(antispam.Levels, a.Setting("antispam_level", "standard")))
		case "silent_ban", "appeal_on", "filter_on", "probation_on", "away_on", "autoban_on", "rate_limit_on":
			def := "1"
			if v == "away_on" || v == "silent_ban" {
				def = "0"
			}
			a.Set(v, map[bool]int{true: 1}[a.Setting(v, def) == "0"])
			if v == "appeal_on" && a.Setting(v, "1") == "0" {
				for _, s := range a.visitors {
					s.Appeal = nil
				}
			}
		}
		ack("已更新")
		a.settings(api, mid)
		return
	case "allow", "trust", "deny":
		h, ok := a.review[v]
		if h.trustOnly && op != "trust" {
			ack("此操作不适用")
			return
		}
		delete(a.review, v)
		if !ok || time.Now().After(h.Until) {
			ack("已过期或已处理")
			return
		}
		id = h.Msg.Chat.ID
		u := a.user(id)
		if u == nil || u.On("banned") {
			ack("访客已封禁")
			return
		}
		if op == "deny" {
			a.ban(id, "审核封禁")
			ack("已封禁")
			api.Edit(a.Owner, mid, "已封禁 "+label(u), nil)
			return
		}
		if op == "trust" {
			a.trust(id)
		}
		ack("已处理")
		s := "已放行 "
		if h.editTarget > 0 {
			current := a.user(id)
			blocked := !current.On("trusted") && a.filtered(api, current, moderationText(h.Msg))
			if blocked || !a.syncEdit(api, h.Msg, a.Owner, h.editTarget, current) {
				s = "修改未同步 "
			}
		} else if !strings.HasPrefix(h.Msg.Text, "/start") && !a.forward(api, h.Msg, true) {
			s = "消息未转发 "
		}
		api.Edit(a.Owner, mid, s+label(u), nil)
		return
	case "who", "askban", "askoff", "addtrust", "ban", "off":
		u := a.user(id)
		if u == nil {
			ack("访客不存在")
			return
		}
		switch op {
		case "who":
			ack(label(u))
			return
		case "askban":
			api.Send(a.Owner, label(u), tg.Keys{{tg.B("确认封禁", "ban:"+v)}})
		case "askoff":
			api.Send(a.Owner, label(u), tg.Keys{{tg.B("确认取消信任", "off:"+v)}})
		case "ban":
			a.ban(id, "手动封禁")
		case "addtrust":
			a.trust(id)
		case "off":
			a.Run("UPDATE users SET trusted=0 WHERE id=?", id)
		}
		api.EditMessageReplyMarkup(api.Ctx, &bot.EditMessageReplyMarkupParams{ChatID: a.Owner, MessageID: mid, ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: actions(a.user(id))}})
	case "bw":
		ack("")
		a.groupPanel(api, mid, v)
		return
	case "words":
		ack("")
		a.wordPanel(api, mid, int(id))
		return
	case "ar", "banned", "trusted":
		a.list(api, op, int(id))
	case "remove":
		kind, k, _ := strings.Cut(v, ":")
		sql := map[string]string{"words": "DELETE FROM blockwords WHERE id=?", "ar": "DELETE FROM autoreplies WHERE id=?", "banned": "UPDATE users SET banned=0,strikes=0,ban_reason='' WHERE id=?", "trusted": "UPDATE users SET trusted=0 WHERE id=?"}[kind]
		if sql != "" {
			a.Run(sql, tg.ID(k))
			if kind == "words" {
				a.reloadWordsCache()
			}
			a.list(api, kind, 0)
		}
	case "seed":
		a.ResetWordGroups()
		a.list(api, "words", 0)
	case "cmd":
		ack("")
		a.admin(api, &models.Message{Text: "/" + v})
		return
	case "input":
		a.input = "/" + v
		api.Send(a.Owner, "请发送 /"+v+" 的参数，/cancel 取消。", nil)
	case "cancel", "go":
		if a.DisableBroadcast || a.confirm == "" || v != a.confirm || time.Now().After(a.confirmUntil) {
			ack("广播已过期")
			return
		}
		msg := a.announcement
		a.confirm = ""
		a.announcement = ""
		if op == "go" {
			ack("开始广播")
			targets := a.Rows("SELECT id FROM users WHERE verified=1 AND banned=0")
			go func() {
				for _, r := range targets {
					select {
					case <-api.Ctx.Done():
						return
					case <-time.After(100 * time.Millisecond):
						api.Send(r.Int("id"), msg, nil)
					}
				}
			}()
			return
		}
	}
	ack("已处理")
}

func localDayStart(now time.Time) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location())
}
