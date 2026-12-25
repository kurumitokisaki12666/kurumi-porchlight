package core

import (
	"bytes"
	"crypto/rand"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/core/captcha"
	"porchlight/internal/tg"
)

type imageChallenge struct {
	prefix          string
	choices         [captcha.ChoiceCount]string
	answer, message int
	ready, until    time.Time
}

func (q imageChallenge) keyboard() *models.InlineKeyboardMarkup {
	var rows tg.Keys
	for i, text := range q.choices {
		if i%captcha.Columns == 0 {
			rows = append(rows, nil)
		}
		rows[i/captcha.Columns] = append(rows[i/captcha.Columns], tg.B(text, q.prefix+strconv.Itoa(i)))
	}
	rows = append(rows, []tg.Button{tg.B("换图", q.prefix+"new")})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// Keypad is one private chat's short-lived challenge. The caller owns the
// verification policy, including durable limits and post-verification actions.
type Keypad struct {
	Question   imageChallenge
	Challenges []time.Time
}

func (s *Keypad) Active(now time.Time) bool { return now.Before(s.Question.until) }

func (s *Keypad) Expired(now time.Time) bool {
	return !s.Active(now) && (len(s.Challenges) == 0 || now.Sub(s.Challenges[len(s.Challenges)-1]) >= 10*time.Second)
}

func (s *Keypad) Issue(api tg.API, id int64) bool {
	now := time.Now()
	for len(s.Challenges) > 0 && now.Sub(s.Challenges[0]) >= 10*time.Second {
		s.Challenges = s.Challenges[1:]
	}
	if len(s.Challenges) >= 5 {
		api.Send(id, "换图过于频繁，请稍后发送 /start。", nil)
		return false
	}
	s.Challenges = append(s.Challenges, now)
	return s.replaceImage(api, id)
}

// Retry is reserved for a failed submission already charged to the durable
// five-attempt budget. Manual refreshes must not starve automatic replacement.
func (s *Keypad) Retry(api tg.API, id int64) {
	s.replaceImage(api, id)
}

func (s *Keypad) replaceImage(api tg.API, id int64) bool {
	q := imageChallenge{prefix: "vf:" + rand.Text()[:16] + ":"}
	data, choices, answer, err := captcha.New()
	q.choices = choices
	var sent *models.Message
	if err == nil {
		sent, err = api.SendAnimation(api.Ctx, &bot.SendAnimationParams{ChatID: id, Animation: &models.InputFileUpload{Filename: "challenge.gif", Data: bytes.NewReader(data)}, ReplyMarkup: q.keyboard()})
	}
	if err != nil || sent == nil || sent.ID <= 0 {
		api.Send(id, "验证图发送失败，请稍后发送 /start 重试。", nil)
		return false
	}
	issued := time.Now()
	if old := s.Question.message; old != 0 && old != sent.ID {
		api.Delete(id, old)
	}
	q.answer, q.message = answer, sent.ID
	q.ready, q.until = issued.Add(600*time.Millisecond), issued.Add(5*time.Minute)
	s.Question = q
	return true
}

// FailedAttempt returns the persistent counter and the next allowed time.
func FailedAttempt(previous int64, now time.Time) (int64, int64) {
	if previous >= 4 {
		return 0, now.Add(10 * time.Minute).UnixMilli()
	}
	return previous + 1, 0
}

type KeyResult int

const (
	KeyPending KeyResult = iota
	KeyPassed
	KeyFailed
)

func (s *Keypad) Press(api tg.API, cb *models.CallbackQuery) KeyResult {
	if !tg.Valid(cb) {
		return KeyPending
	}
	id := cb.From.ID
	if s == nil || s.Question.message == 0 || s.Question.message != cb.Message.Message.ID || !strings.HasPrefix(cb.Data, s.Question.prefix) {
		api.Ack(cb, "请使用最新验证图")
		return KeyPending
	}
	q := &s.Question

	op := strings.TrimPrefix(cb.Data, q.prefix)
	now := time.Now()
	if !now.Before(q.until) || op == "new" {
		api.Ack(cb, "")
		s.Issue(api, id)
		return KeyPending
	}
	index, err := strconv.Atoi(op)
	if err != nil || index < 0 || index >= len(q.choices) || strconv.Itoa(index) != op {
		api.Ack(cb, "请点选与动图一致的整串字符")
		return KeyPending
	}
	// Consume the entire challenge before any further requests. Never report partial correctness.
	done := *q
	*q = imageChallenge{}
	// Consume even an instant correct click. A replay must never get a
	// second chance once the minimum display interval has passed.
	fast := now.Before(done.ready)
	wrong := fast || index != done.answer
	if fast {
		api.Ack(cb, "操作太快，请看清动图再选")
	} else if wrong {
		api.Ack(cb, "字符不符")
	} else {
		api.Ack(cb, "")
	}
	api.Delete(id, done.message)
	if wrong {
		return KeyFailed
	}
	return KeyPassed
}

func (a *App) verify(api tg.API, cb *models.CallbackQuery) {
	id := cb.From.ID
	s := a.visitors[id]
	u := a.user(id)
	if s == nil || u == nil || u.On("banned") || u.On("verified") || u.On("trusted") || u.Int("verify_locked_until") > time.Now().UnixMilli() {
		api.Ack(cb, "验证已结束")
		return
	}
	s.Last = time.Now()
	switch s.Press(api, cb) {
	case KeyFailed:
		n, lock := FailedAttempt(u.Int("verify_fails"), time.Now())
		a.Run("UPDATE users SET verify_fails=?,verify_locked_until=? WHERE id=?", n, lock, id)
		if lock > 0 {
			api.Send(id, "连续验证失败，请 10 分钟后发送 /start 重试。", nil)
			return
		}
		s.Retry(api, id)
	case KeyPassed:
		a.Run("UPDATE users SET verify_fails=0,verify_locked_until=0 WHERE id=?", id)
		a.finishVerification(api, id, s)
	}
}
