package core

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/core/captcha"
	"porchlight/internal/tg"
)

func (a *App) ask(api tg.API, id int64, s *session) {
	now := time.Now()
	for len(s.Challenges) > 0 && now.Sub(s.Challenges[0]) >= 10*time.Second {
		s.Challenges = s.Challenges[1:]
	}
	if len(s.Challenges) >= 5 {
		api.Send(id, "换题过于频繁，请稍后发送 /start。", nil)
		return
	}
	s.Challenges = append(s.Challenges, now)
	q := tg.Challenge(a.Setting("verify_mode", a.Mode), true)
	if q.Kind != "math" {
		s.Question = q
		api.Send(id, q.Text, q.Keys)
		return
	}
	s.Question = tg.Question{}
	data, answer, err := captcha.New()
	if err == nil {
		_, err = api.SendAnimation(api.Ctx, &bot.SendAnimationParams{ChatID: id, Animation: &models.InputFileUpload{Filename: "challenge.gif", Data: bytes.NewReader(data)}})
	}
	if err != nil {
		api.Send(id, "验证图发送失败，请稍后发送 /start 重试。", nil)
		return
	}
	q.Answer = strconv.Itoa(answer)
	s.Question = q
}

// Consume numeric attempts before moderation or queuing so answers stay private.
func (a *App) answerAnimation(api tg.API, id int64, s *session, text string) bool {
	if s.Question.Kind != "math" {
		return false
	}
	answer := strings.TrimSpace(text)
	if answer == "" || strings.Trim(answer, "0123456789") != "" {
		return false
	}
	if time.Now().After(s.Question.Until) || answer != s.Question.Answer {
		s.Question.Until = time.Time{}
		a.ask(api, id, s)
		return true
	}
	a.finishVerification(api, id, s, nil)
	return true
}
