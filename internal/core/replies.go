package core

import (
	"errors"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/tg"
	"unicode/utf16"
)

// Telegram entity offsets and JS slice limits use UTF-16 code units.
func replyParameters(mid int, q *models.TextQuote) *models.ReplyParameters {
	if mid <= 0 {
		return nil
	}
	r := &models.ReplyParameters{MessageID: mid, AllowSendingWithoutReply: true}
	if q == nil || q.Text == "" {
		return r
	}
	n := 0
	for i, ch := range q.Text {
		width := utf16.RuneLen(ch)
		if n+width > 1024 {
			r.Quote = q.Text[:i]
			break
		}
		n += width
	}
	if r.Quote == "" {
		r.Quote = q.Text
	}
	for _, e := range q.Entities {
		if e.Offset < 0 || e.Offset >= n || e.Length <= 0 {
			continue
		}
		e.Length = min(e.Length, n-e.Offset)
		r.QuoteEntities = append(r.QuoteEntities, e)
	}
	return r
}

func (a *App) copyWithReply(api tg.API, m *models.Message, p *bot.CopyMessageParams) (*models.MessageID, error) {
	if reply := m.ReplyToMessage; reply != nil && reply.ID > 0 {
		var mid int64
		if m.Chat.ID == a.Owner {
			mid = a.One("SELECT user_msg_id FROM messages WHERE user_id=? AND admin_msg_id=? ORDER BY id DESC LIMIT 1", p.ChatID, reply.ID).Int("user_msg_id")
		} else {
			mid = a.One("SELECT admin_msg_id FROM messages WHERE user_id=? AND user_msg_id=? ORDER BY id DESC LIMIT 1", m.Chat.ID, reply.ID).Int("admin_msg_id")
		}
		p.ReplyParameters = replyParameters(int(mid), m.Quote)
	}
	sent, err := api.CopyMessage(api.Ctx, p)
	if r := p.ReplyParameters; r != nil && r.Quote != "" && errors.Is(err, bot.ErrorBadRequest) {
		p.ReplyParameters = replyParameters(r.MessageID, nil)
		return api.CopyMessage(api.Ctx, p)
	}
	return sent, err
}
