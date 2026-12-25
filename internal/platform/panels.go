package platform

import (
	"context"
	"fmt"
	"html"
	"log"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/store"
	"porchlight/internal/tg"
)

const trustNotice = "🔐 <b>把钥匙交给我之前</b>\nToken 会用 AES-256-GCM 加密保存在站长服务器。站长在技术上能控制机器人、读取留存的消息。默认保留聊天内容 90 天。请只向信任的站长绑定，随时可在 @BotFather 吊销 Token。"
const divider = "━━━━━━━━━━━━━━"

type panel struct {
	text string
	keys tg.Keys
}

func card(title, body string, keys tg.Keys) panel {
	return panel{"<b>" + title + "</b>\n" + divider + "\n" + body, keys}
}

func (p panel) show(api tg.API, id int64, mid int) bool {
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: p.keys}
	if mid > 0 {
		_, e := api.EditMessageText(api.Ctx, &bot.EditMessageTextParams{ChatID: id, MessageID: mid, Text: p.text, ParseMode: models.ParseModeHTML, ReplyMarkup: kb})
		if e == nil || strings.Contains(strings.ToLower(e.Error()), "message is not modified") {
			return true
		}
	}
	m, e := api.SendMessage(api.Ctx, &bot.SendMessageParams{ChatID: id, Text: p.text, ParseMode: models.ParseModeHTML, ReplyMarkup: kb})
	if e != nil || m == nil || m.ID == 0 {
		log.Print("本体面板发送失败")
		return false
	}
	return true
}

func link(label, url string) tg.Button { return tg.Button{Text: label, URL: url} }
func back() tg.Button                  { return tg.B("🕰 返回本体", "welcome") }
func stamp(ms int64) string {
	return time.UnixMilli(ms).In(time.FixedZone("UTC+8", 8*3600)).Format("2006-01-02 15:04")
}
func state(r store.Row) string {
	switch r["status"] {
	case "running":
		return "🟢 已唤醒，正在替你守门"
	case "stopped":
		return "🌙 在影子里休息，数据已保留"
	default:
		return "⚠️ 暂时失联，请检查 Token 或重新唤醒"
	}
}
func (h *Host) capacity() string {
	return fmt.Sprintf("🌑 影子之中已有 %d / %d 个分身", h.One("SELECT count(*) n FROM tenants").Int("n"), h.max)
}
func (h *Host) welcome(id int64, verified bool) panel {
	body := "啊啦，欢迎来到刻刻帝的影子之中。\n\n我是时崎狂三的本体。把你在 @BotFather 创建的机器人交给我，我便能让一个分身替你守门。有人来信，她会悄悄把消息送到你手里。"
	entry := tg.B("🗝 叩响时之门 · 开始验证", "verify")
	if verified {
		entry = tg.B("🌑 进入分身面板", "home")
		if r := h.tenant(id); r != nil {
			body = fmt.Sprintf("啊啦，你回来了。\n\n还记得那一天吗？你把钥匙交给了我。自那以后，影子里便多了属于你的 <b>No.%s</b>。\n\n@%s\n%s", r["clone_no"], html.EscapeString(r["bot_username"]), state(r))
		} else {
			body += "\n\n契约的第一步已经完成。现在，只差一把钥匙了。"
		}
	} else {
		body += "\n\n先让我认一认你，好吗？点下方按钮，选出和动图一模一样的那一串吧。"
	}
	return card("🕰 狂三的刻刻帝 · 分身托管", body+"\n\n"+h.capacity(), tg.Keys{{entry}, {tg.B("📖 初次见面 · 使用说明", "help")}})
}
func (h *Host) menuView(id int64, banner string) panel {
	r := h.tenant(id)
	if banner != "" {
		banner += "\n\n"
	}
	if r == nil {
		return card("🌑 我的分身", banner+"影子里还没有你的分身。\n每人可以召唤一位。给她起好名字，再带着 @BotFather 给你的钥匙来见我吧。\n\n"+h.capacity(), tg.Keys{{tg.B("🕰 召唤我的分身", "bind")}, {tg.B("📖 召唤指南", "help"), back()}})
	}
	toggle := tg.B("▶️ 唤醒分身", "wake")
	if r["status"] == "running" {
		toggle = tg.B("⏸ 让分身休息", "sleep")
	}
	body := fmt.Sprintf("%s🤖 @%s\n%s\n🕰 召唤于 %s（北京时间）\n\n把下方的入口交给访客吧。回信、封禁和屏蔽词都在分身里处理。这些琐事，就交给她去做。", banner, html.EscapeString(r["bot_username"]), state(r), stamp(r.Int("created_at")))
	return card("🌑 我的分身 · No."+r["clone_no"], body, tg.Keys{
		{link("🔗 打开分身 · 访客入口", "https://t.me/"+r["bot_username"])},
		{toggle, tg.B("🔑 更换 Token", "replace")},
		{tg.B("🔄 刷新状态", "home"), tg.B("🗑 消散分身", "delete")},
		{tg.B("📖 使用说明", "help"), back()}})
}
func helpView() panel {
	return card("📖 刻刻帝 · 使用说明", "<b>本体与分身</b>\n在这里用 /menu 管理分身。第一次召唤前，从 24 个选项里点一下与动图一致的完整答案。需要重新验证自己时，发送 /reverify。\n\n<b>让她替你收信</b>\n先打开分身，发送 /start，再把她的链接交给访客。回复来信或名片即可回信。在分身里发送 /menu 调整过滤和观察期。\n\n<b>休息与消散</b>\n休息只是停下时钟，记录还在。消散会永久删除分身数据。\n\n"+trustNotice, tg.Keys{{tg.B("🌑 我的分身", "home"), back()}})
}
func bindingView(r store.Row) panel {
	title := "🕰 召唤你的分身"
	body := "先去 @BotFather 发送 /newbot，为她选一个名字和用户名。停掉正在使用这个机器人的其他程序。"
	if r != nil {
		title = "🔑 更换分身的 Token"
		body = fmt.Sprintf("想给 No.%s（@%s）换一把钥匙吗？编号和已有数据都会保留。请在 @BotFather 取得新 Token。", r["clone_no"], html.EscapeString(r["bot_username"]))
	}
	return card(title, body+"\n\n"+trustNotice+"\n\n请在五分钟内把完整 Token 发到这里。我会尝试删除原消息，请确认聊天里没有残留。", tg.Keys{{link("🤖 打开 @BotFather", "https://t.me/BotFather")}, {tg.B("↩️ 取消，返回面板", "home")}})
}
func deleteView(r store.Row, action string) panel {
	return card("🗑 让分身消散？", fmt.Sprintf("真的要让 No.%s（@%s）回到永远的黑暗里吗？\n\n<b>访客记录和设置将永久删除，无法恢复。</b>\n如果只是想让她歇一会儿，请取消后选择「让分身休息」。\n\n本次确认五分钟内有效。", r["clone_no"], html.EscapeString(r["bot_username"])), tg.Keys{{tg.B("↩️ 取消，留下她", "keep")}, {tg.B("确认消散并删除数据", action)}})
}
func registerCommands(ctx context.Context, b *bot.Bot, admin int64) {
	public := []models.BotCommand{{Command: "start", Description: "走进刻刻帝 · 初次见面"}, {Command: "menu", Description: "分身面板 · 召唤与管理"}, {Command: "help", Description: "使用说明与托管须知"}, {Command: "reverify", Description: "重新验证自己 · 动态字符图"}}
	private := append(public, models.BotCommand{Command: "admin", Description: "刻刻帝概览"}, models.BotCommand{Command: "ban", Description: "封禁用户"}, models.BotCommand{Command: "unban", Description: "解除封禁"}, models.BotCommand{Command: "deltenant", Description: "清除指定分身"})
	// Replace legacy scoped menus as well as the default menu.
	for _, cfg := range []bot.SetMyCommandsParams{{Commands: public}, {Commands: public, Scope: &models.BotCommandScopeAllPrivateChats{}}, {Commands: private, Scope: &models.BotCommandScopeChat{ChatID: admin}}} {
		if _, err := b.SetMyCommands(ctx, &cfg); err != nil {
			log.Print("本体命令菜单更新失败")
		}
	}
}
