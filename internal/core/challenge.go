package core

import (
	"bytes"
	"crypto/rand"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/core/captcha"
	"porchlight/internal/tg"
)

type imageChallenge struct {
	answer, input, prefix, keys string
	message                     int
	until                       time.Time
}

func (q imageChallenge) keyboard() *models.InlineKeyboardMarkup {
	key := func(text, action string) tg.Button { return tg.B(text, q.prefix+action) }
	progress := strings.Repeat("● ", len(q.input)) + strings.Repeat("○ ", captcha.Length-len(q.input))
	rows := tg.Keys{{key(progress, "progress")}}
	for i := 0; i < len(q.keys); i += 4 {
		var keys []tg.Button
		for _, ch := range q.keys[i : i+4] {
			keys = append(keys, key(string(ch), string(ch)))
		}
		rows = append(rows, keys)
	}
	rows = append(rows, []tg.Button{key("⌫ 退格", "back"), key("换图", "new")})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (a *App) ask(api tg.API, id int64, s *session) {
	now := time.Now()
	if now.Before(s.lockedUntil) {
		return
	}
	for len(s.Challenges) > 0 && now.Sub(s.Challenges[0]) >= 10*time.Second {
		s.Challenges = s.Challenges[1:]
	}
	if len(s.Challenges) >= 5 {
		api.Send(id, "换图过于频繁，请稍后发送 /start。", nil)
		return
	}
	s.Challenges = append(s.Challenges, now)
	q := imageChallenge{prefix: "vf:" + rand.Text()[:16] + ":"}
	data, code, keys, err := captcha.New()
	q.keys = keys
	var sent *models.Message
	if err == nil {
		sent, err = api.SendAnimation(api.Ctx, &bot.SendAnimationParams{ChatID: id, Animation: &models.InputFileUpload{Filename: "challenge.gif", Data: bytes.NewReader(data)}, ReplyMarkup: q.keyboard()})
	}
	if err != nil || sent == nil || sent.ID <= 0 {
		api.Send(id, "验证图发送失败，请稍后发送 /start 重试。", nil)
		return
	}
	if old := s.Question.message; old != 0 && old != sent.ID {
		api.Delete(id, old)
	}
	q.answer, q.message, q.until = code, sent.ID, time.Now().Add(5*time.Minute)
	s.Question = q
}

func (a *App) verify(api tg.API, cb *models.CallbackQuery) {
	id := cb.From.ID
	s := a.visitors[id]
	if s == nil || s.Question.message == 0 || s.Question.message != cb.Message.Message.ID || !strings.HasPrefix(cb.Data, s.Question.prefix) {
		api.Ack(cb, "请使用最新验证图")
		return
	}
	u := a.user(id)
	if u == nil || u.On("banned") || u.On("verified") || u.On("trusted") {
		api.Ack(cb, "验证已结束")
		return
	}
	q := &s.Question
	s.Last = time.Now()
	op := strings.TrimPrefix(cb.Data, q.prefix)
	if s.Last.After(q.until) || op == "new" {
		api.Ack(cb, "")
		a.ask(api, id, s)
		return
	}
	switch {
	case op == "back" && len(q.input) > 0:
		q.input = q.input[:len(q.input)-1]
	case len(op) == 1 && strings.Contains(q.keys, op):
		q.input += op
	default:
		api.Ack(cb, "从左到右点选图中字符")
		return
	}
	if len(q.input) < captcha.Length {
		api.Ack(cb, "")
		api.EditMessageReplyMarkup(api.Ctx, &bot.EditMessageReplyMarkupParams{ChatID: id, MessageID: q.message, ReplyMarkup: q.keyboard()})
		return
	}
	// Consume the entire challenge before any further requests. Never report partial correctness.
	done := *q
	*q = imageChallenge{}
	if done.input != done.answer {
		s.failures++
		if s.failures >= 5 {
			s.lockedUntil = time.Now().Add(10 * time.Minute)
			s.failures = 0
			api.Ack(cb, "验证暂停")
			api.Send(id, "连续验证失败，请 10 分钟后发送 /start 重试。", nil)
			api.Delete(id, done.message)
			return
		}
		api.Ack(cb, "字符不符，请重试")
		api.Delete(id, done.message)
		a.ask(api, id, s)
		return
	}
	s.failures = 0
	api.Ack(cb, "")
	api.Delete(id, done.message)
	a.finishVerification(api, id, s)
}
