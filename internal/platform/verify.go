package platform

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"
	"porchlight/internal/core"
	"porchlight/internal/store"
	"porchlight/internal/tg"
)

func (h *Host) issue(api tg.API, id int64) bool {
	if h.pads == nil {
		h.pads = make(map[int64]*core.Keypad)
	}
	if h.pads[id] == nil {
		h.pads[id] = &core.Keypad{}
	}
	return h.pads[id].Issue(api, id)
}

// Reverification affects only the caller. A failed upload never revokes a
// valid session, and requesting a new image cannot clear the failure counter.
func (h *Host) gate(api tg.API, id int64, u store.Row, text, action string, cb *models.CallbackQuery, mid int, now time.Time) bool {
	verified := u.Int("verified_until") > now.UnixMilli()
	key := strings.HasPrefix(action, "vf:")
	if text == "/start" || strings.HasPrefix(text, "/start ") || action == "welcome" {
		delete(h.replace, id)
		h.welcome(id, verified).show(api, id, mid)
		return false
	}
	if text == "/help" || action == "help" {
		delete(h.replace, id)
		helpView().show(api, id, mid)
		return false
	}
	if lock := u.Int("verify_locked_until"); lock > now.UnixMilli() {
		if key {
			api.Ack(cb, "时钟暂时停下了")
			return false
		}
		api.Send(id, fmt.Sprintf("🕰 刻刻帝暂时停摆。还有 %d 分钟，请稍后再来。", (lock-now.UnixMilli()+59999)/60000), nil)
		return false
	}
	if text == "/reverify" {
		delete(h.replace, id)
		if h.issue(api, id) {
			h.Run("UPDATE users SET verified_until=0 WHERE user_id=?", id)
			h.Run("DELETE FROM challenges WHERE user_id=?", id)
		}
		return false
	}
	if verified {
		if key {
			api.Ack(cb, "契约已经生效，无须再验证。")
			return false
		}
		return true
	}
	if !key {
		if h.pads[id] != nil && h.pads[id].Active(now) && action == "" && text != "/menu" {
			api.Send(id, "啊啦，不用打字。选出和动图一模一样的那一串就好。", nil)
			return false
		}
		h.issue(api, id)
		return false
	}
	if h.pads[id] == nil {
		api.Ack(cb, "这张图已失效，请发送 /reverify")
		return false
	}
	h.verdict(api, id, u, h.pads[id].Press(api, cb), now)
	return false
}

func (h *Host) verdict(api tg.API, id int64, u store.Row, result core.KeyResult, now time.Time) {
	switch result {
	case core.KeyFailed:
		n := u.Int("verify_fails") + 1
		var lock int64
		if n >= 5 {
			lock = now.Add(10 * time.Minute).UnixMilli()
			n = 0
		}
		h.Run("UPDATE users SET verify_fails=?,verify_locked_until=? WHERE user_id=?", n, lock, id)
		if lock > 0 {
			delete(h.pads, id)
			api.Send(id, "🕰 先让时钟歇一歇吧。十分钟后，发送 /reverify 再试。", nil)
		} else {
			api.Send(id, fmt.Sprintf("啊啦，指针差了一点。再看一遍吧。（%d/5）", n), nil)
			h.issue(api, id)
		}
	case core.KeyPassed:
		delete(h.pads, id)
		h.Run("DELETE FROM challenges WHERE user_id=?", id)
		h.Run("UPDATE users SET verified_until=?,verify_fails=0,verify_locked_until=0 WHERE user_id=?", now.Add(30*24*time.Hour).UnixMilli(), id)
		h.menuView(id, "🕰 契约成立。接下来的三十天，我会记得你的。").show(api, id, 0)
	}
}
