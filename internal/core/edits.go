package core

import (
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/antispam"
	"porchlight/internal/store"
	"porchlight/internal/tg"
	"strings"
)

// A queued copy uses Telegram's current message. Keep the reviewed version
// and the content checked by the filters in sync with edits.
func (a *App) edit(api tg.API, m *models.Message) {
	id := m.Chat.ID
	if id == a.Owner {
		r := a.One("SELECT user_id,user_msg_id FROM messages WHERE admin_msg_id=? AND direction='out' ORDER BY id DESC LIMIT 1", m.ID)
		target := r.Int("user_id")
		if target <= 0 || r.Int("user_msg_id") <= 0 {
			return
		}
		// /r messages contain routing information which must stay private.
		if strings.HasPrefix(strings.TrimSpace(m.Text), "/") {
			cmd, arg := split(strings.TrimSpace(m.Text))
			if cmd != "/r" {
				return
			}
			if m.ReplyToMessage == nil {
				who, body := split(arg)
				if tg.ID(who) != target {
					return
				}
				arg = body
			}
			if arg == "" {
				return
			}
			copy := *m
			copy.Text = arg
			m = &copy
		}
		a.syncEdit(api, m, target, int(r.Int("user_msg_id")), nil)
		return
	}
	u := a.user(id)
	if u == nil || u.On("banned") {
		return
	}
	if s := a.visitors[id]; s != nil {
		for i, queued := range s.Pending {
			if queued.ID == m.ID {
				s.Pending[i] = m
				return
			}
		}
	}
	for k, item := range a.review {
		if item.Msg.Chat.ID != id || item.Msg.ID != m.ID {
			continue
		}
		if item.trustOnly {
			item.Msg = m
			a.review[k] = item
			return
		}
		delete(a.review, k)
		if !u.On("trusted") && a.filtered(api, u, moderationText(m)) {
			return
		}
		a.holdMessage(api, m, u, "内容已修改，请重新审核", item.editTarget)
		return
	}
	r := a.One("SELECT id,admin_msg_id FROM messages WHERE user_id=? AND user_msg_id=? AND direction='in' ORDER BY id DESC LIMIT 1", id, m.ID)
	mid := int(r.Int("admin_msg_id"))
	if mid <= 0 {
		return
	}
	act, reason := a.spam.Decide(api.Ctx, id, a.Setting("antispam_level", "standard"), u.On("verified"), u.On("trusted"))
	if act == antispam.Block {
		a.blockEdit(api, m, u, reason, mid)
		return
	}
	if act == antispam.Review {
		a.holdMessage(api, m, u, reason, mid)
		return
	}
	if !u.On("trusted") {
		if a.filtered(api, u, moderationText(m)) {
			return
		}
		if a.Probation > 0 && a.Setting("probation_on", "1") == "1" && risky(m) &&
			a.One("SELECT id FROM (SELECT id FROM messages WHERE user_id=? AND direction='in' ORDER BY id LIMIT ?) WHERE id=?", id, a.Probation, r.Int("id")) != nil {
			a.holdMessage(api, m, u, "观察期消息修改后含链接、提及或手机号", mid)
			return
		}
	}
	a.syncEdit(api, m, a.Owner, mid, u)
}

// Edit the original copy without creating new mappings or counting a new message.
func (a *App) syncEdit(api tg.API, m *models.Message, target int64, mid int, u store.Row) bool {
	var markup *models.InlineKeyboardMarkup
	if u != nil {
		markup = &models.InlineKeyboardMarkup{InlineKeyboard: actions(u)}
	}
	var err error
	if m.Text != "" {
		_, err = api.EditMessageText(api.Ctx, &bot.EditMessageTextParams{ChatID: target, MessageID: mid, Text: m.Text, ReplyMarkup: markup})
	} else {
		caption := m.Caption
		if u != nil && caption != "" {
			caption = tg.Clip("👤 "+u["first_name"]+"："+caption, 1023)
		}
		_, err = api.EditMessageCaption(api.Ctx, &bot.EditMessageCaptionParams{ChatID: target, MessageID: mid, Caption: caption, ReplyMarkup: markup})
	}
	if err != nil {
		return false
	}
	if a.Log {
		uid, userMsg, adminMsg := m.Chat.ID, m.ID, mid
		if target != a.Owner {
			uid, userMsg, adminMsg = target, mid, m.ID
		}
		a.Run("UPDATE messages SET text=? WHERE user_id=? AND user_msg_id=? AND admin_msg_id=? AND text IS NOT NULL", m.Text+m.Caption, uid, userMsg, adminMsg)
	}
	return true
}
