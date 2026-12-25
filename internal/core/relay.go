package core

import (
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"golang.org/x/text/unicode/norm"
	"porchlight/internal/store"
	"porchlight/internal/tg"
	"regexp"
	"strings"
	"time"
)

var invisible = regexp.MustCompile("[\u00AD\u034F\u061C\u180E\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFEFF]")
var risk = regexp.MustCompile(`(?i)https?://|t\.me/|telegram\.me/|[a-z0-9-]+\.(com|net|org|io|cn|me|top|vip|xyz|app|cc|bet)\b|@[a-z][a-z0-9_]{3,}|1[3-9][0-9]{9}`)
var latin = regexp.MustCompile(`^[a-z0-9]{4,}$`)
var separators = regexp.MustCompile(`[\s._*/|·-]+`)

func normalize(s string) string {
	return invisible.ReplaceAllString(strings.ToLower(norm.NFKC.String(s)), "")
}
func (a *App) filtered(api tg.API, u store.Row, text string) bool {
	if text == "" || a.Setting("filter_on", "1") == "0" {
		return false
	}
	text = normalize(text)
	compact := separators.ReplaceAllString(text, "")
	for i, word := range a.wordsCache {
		if !strings.Contains(text, word) && !(compact != text && a.compactWords[i] && strings.Contains(compact, word)) {
			continue
		}
		id := u.Int("id")
		now := time.Now()
		a.Run("INSERT INTO hits(user_id,word,created_at) VALUES(?,?,?)", id, word, now.UnixMilli())
		window := tg.ID(a.Setting("autoban_window_min", "10"))
		count := a.One("SELECT count(*) n FROM hits WHERE user_id=? AND created_at>=?", id, now.Add(-time.Duration(window)*time.Minute).UnixMilli()).Int("n")
		msg := fmt.Sprintf("已拦截 %s，命中「%s」，%d 分钟内第 %d 次。", label(u), word, window, count)
		if a.Setting("autoban_on", "1") == "1" && count >= tg.ID(a.Setting("autoban_max", "3")) {
			a.ban(id, "自动封禁："+word)
			a.Run("DELETE FROM hits WHERE user_id=?", id)
			if a.Setting("silent_ban", "0") == "1" {
				return true
			}
			msg += "已自动封禁。"
		}
		api.Send(a.Owner, msg, nil)
		return true
	}
	return false
}
func media(m *models.Message) (string, string) {
	switch {
	case m.Text != "":
		return "text", ""
	case len(m.Photo) > 0:
		return "photo", m.Photo[len(m.Photo)-1].FileID
	case m.Animation != nil:
		return "animation", m.Animation.FileID
	case m.Sticker != nil:
		return "sticker", m.Sticker.FileID
	case m.Document != nil:
		return "document", m.Document.FileID
	case m.Video != nil:
		return "video", m.Video.FileID
	case m.VideoNote != nil:
		return "video_note", m.VideoNote.FileID
	case m.Audio != nil:
		return "audio", m.Audio.FileID
	case m.Voice != nil:
		return "voice", m.Voice.FileID
	case m.Location != nil:
		return "location", ""
	case m.Contact != nil:
		return "contact", ""
	}
	return "other", ""
}
func (a *App) record(id int64, dir string, m *models.Message, uid, aid int) {
	var text, file any
	kind := "card"
	if m != nil {
		var f string
		kind, f = media(m)
		if a.Log {
			text = m.Text + m.Caption
			if f != "" {
				file = f
			}
		}
	}
	a.Run("INSERT INTO messages(user_id,direction,type,text,media_id,user_msg_id,admin_msg_id,created_at) VALUES(?,?,?,?,?,?,?,?)", id, dir, kind, text, file, uid, aid, time.Now().UnixMilli())
}
func actions(u store.Row) tg.Keys {
	id := u["id"]
	t := tg.B("信任", "addtrust:"+id)
	if u.On("trusted") {
		t = tg.B("已信任", "askoff:"+id)
	}
	return tg.Keys{{tg.B(tg.Clip(label(u), 36), "who:"+id), t, tg.B("封禁", "askban:"+id)}}
}
func (a *App) forward(api tg.API, m *models.Message, approved bool) bool {
	id := m.Chat.ID
	u := a.user(id)
	if u == nil || u.On("banned") {
		return false
	}
	text := m.Text + m.Caption
	if !u.On("trusted") {
		if a.filtered(api, u, moderationText(m)) {
			return false
		}
		if !approved && a.Setting("probation_on", "1") == "1" && u.Int("passed_count") < int64(a.Probation) && risky(m) {
			a.hold(api, m, u, "含链接、提及或手机号")
			return false
		}
	}
	if !u.On("announced") {
		mid := api.Send(a.Owner, "👤 访客名片\n"+label(u), actions(u))
		if mid > 0 {
			a.record(id, "card", nil, 0, mid)
			a.Run("UPDATE users SET announced=1 WHERE id=?", id)
		}
	}
	p := &bot.CopyMessageParams{ChatID: a.Owner, FromChatID: id, MessageID: m.ID, ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: actions(u)}}
	if m.Caption != "" {
		p.Caption = tg.Clip("👤 "+u["first_name"]+"："+m.Caption, 1023)
	}
	sent, err := a.copyWithReply(api, m, p)
	if err != nil {
		api.Send(id, "消息未送达，请稍后重试。", nil)
		return false
	}
	a.record(id, "in", m, m.ID, sent.ID)
	a.Run("UPDATE users SET passed_count=passed_count+1 WHERE id=?", id)
	text = normalize(text)
	for _, r := range a.Rows("SELECT * FROM autoreplies ORDER BY length(keyword) DESC,id") {
		if text == r["keyword"] || r["match_mode"] != "exact" && strings.Contains(text, r["keyword"]) {
			api.Send(id, r["reply"], nil)
			return true
		}
	}
	if a.Setting("away_on", "0") == "1" && time.Since(time.UnixMilli(u.Int("last_away_notice"))) > time.Hour {
		api.Send(id, a.Setting("away_message", "主人暂时离线，你的留言已收到。"), nil)
		a.Run("UPDATE users SET last_away_notice=? WHERE id=?", time.Now().UnixMilli(), id)
	}
	return true
}

func risky(m *models.Message) bool {
	for _, entities := range [][]models.MessageEntity{m.Entities, m.CaptionEntities} {
		for _, e := range entities {
			switch e.Type {
			case "text_link", "text_mention", "url", "mention", "phone_number":
				return true
			}
		}
	}
	return risk.MatchString(normalize(m.Text + m.Caption))
}

// A hyperlink's visible label may be unrelated to its destination.
func moderationText(m *models.Message) string {
	var links strings.Builder
	for _, group := range [][]models.MessageEntity{m.Entities, m.CaptionEntities} {
		for _, e := range group {
			if e.Type == "text_link" && e.URL != "" {
				links.WriteString(e.URL)
				links.WriteByte('\n')
			}
		}
	}
	return links.String() + m.Text + m.Caption
}
