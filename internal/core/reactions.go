package core

import (
	"context"
	"log/slog"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/tg"
)

func (a *App) react(api tg.API, event *models.MessageReactionUpdated) {
	id := event.Chat.ID
	if event.Chat.Type != "private" || event.User == nil || event.User.IsBot || event.User.ID != id || id <= 0 || event.MessageID <= 0 {
		return
	}
	// A non-nil empty slice sends an explicit [] on removal.
	reactions := []models.ReactionType{}
	for _, r := range event.NewReaction {
		if r.Type == models.ReactionTypeTypeEmoji && r.ReactionTypeEmoji != nil && r.ReactionTypeEmoji.Emoji != "" {
			reactions = append(reactions, r)
			break
		}
	}
	if len(event.NewReaction) > 0 && len(reactions) == 0 {
		return
	}
	target := a.Owner
	var mid int64
	if id == a.Owner {
		row := a.One("SELECT user_id,user_msg_id FROM messages WHERE admin_msg_id=? AND user_msg_id>0 AND direction!='card' ORDER BY id DESC LIMIT 1", event.MessageID)
		target, mid = row.Int("user_id"), row.Int("user_msg_id")
	} else {
		if a.user(id).On("banned") {
			return
		}
		mid = a.One("SELECT admin_msg_id FROM messages WHERE user_id=? AND user_msg_id=? AND direction!='card' ORDER BY id DESC LIMIT 1", id, event.MessageID).Int("admin_msg_id")
	}
	if target <= 0 || mid <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(api.Ctx, 2*time.Second)
	defer cancel()
	_, err := api.SetMessageReaction(ctx, &bot.SetMessageReactionParams{ChatID: target, MessageID: int(mid), Reaction: reactions})
	if err != nil {
		slog.Debug("表情回应同步失败，已跳过", "message_id", mid)
	}
}
