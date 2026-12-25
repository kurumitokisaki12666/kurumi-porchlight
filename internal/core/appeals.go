package core

import (
	"crypto/rand"
	"fmt"
	"github.com/go-telegram/bot/models"
	"porchlight/internal/antispam"
	"porchlight/internal/store"
	"porchlight/internal/tg"
	"strings"
	"time"
	"unicode/utf8"
)

type appealState struct {
	Question     tg.Question
	MessageID    int
	Platforms    string
	WaitingUntil time.Time
}

func noticeKey(id int64) string { return fmt.Sprintf("appeal_notice:%d", id) }
func onceKey(id int64) string   { return fmt.Sprintf("appeal_once:%d", id) }
func (a *App) canAppeal(id int64) bool {
	return a.Setting("appeal_on", "1") == "1" && a.One("SELECT status FROM appeals WHERE user_id=?", id) == nil
}
func (a *App) offerAppeal(api tg.API, id int64) {
	if !a.canAppeal(id) {
		return
	}
	if time.Since(time.UnixMilli(tg.ID(a.Setting(noticeKey(id), "0")))) < 10*time.Minute {
		return
	}
	if api.Send(id, "消息被反广告库拦截。如有误判，可提交一次申诉。", tg.Keys{{tg.B("📝 申请解封", "ap:start")}}) > 0 {
		a.Set(noticeKey(id), time.Now().UnixMilli())
	}
}

// A separate callback namespace prevents an appeal answer from verifying a visitor.
func appealQuestion() tg.Question {
	q := tg.EmojiChallenge()
	prefix := "ap:vf:" + rand.Text()[:16] + ":"
	q.Answer = prefix + q.Answer
	for _, row := range q.Keys {
		for i := range row {
			row[i].CallbackData = prefix + row[i].CallbackData
		}
	}
	return q
}
func (a *App) appealCallback(api tg.API, q *models.CallbackQuery) {
	if !tg.Valid(q) {
		return
	}
	id := q.From.ID
	if id == a.Owner {
		a.decideAppeal(api, q)
		return
	}
	u := a.user(id)
	if u == nil || u.On("banned") || u.On("trusted") || !a.canAppeal(id) {
		api.Ack(q, "无法重复申请或当前不可申诉")
		return
	}
	if q.Data == "ap:start" {
		if s := a.visitors[id]; s != nil && s.Appeal != nil && time.Now().Before(s.Appeal.WaitingUntil) {
			api.Ack(q, "请直接发送申诉文字")
			return
		}
		if a.Setting(noticeKey(id), "") == "" {
			api.Ack(q, "没有可申诉的拦截")
			return
		}
		action, reason := a.spam.Decide(api.Ctx, id, a.Setting("antispam_level", "standard"), u.On("verified"), false)
		if action != antispam.Block {
			api.Ack(q, "未确认反广告拦截，请重新发送消息")
			return
		}
		s := &session{Last: time.Now(), Appeal: &appealState{Question: appealQuestion(), Platforms: strings.ReplaceAll(strings.TrimPrefix(reason, "反广告库命中: "), "、", ", ")}}
		api.Ack(q, "")
		s.Appeal.MessageID = api.Send(id, "申诉验证 · "+s.Appeal.Question.Text, s.Appeal.Question.Keys)
		if s.Appeal.MessageID > 0 {
			a.visitors[id] = s
		}
		return
	}
	s := a.visitors[id]
	if !strings.HasPrefix(q.Data, "ap:vf:") || s == nil || s.Appeal == nil || s.Appeal.Question.Answer == "" {
		api.Ack(q, "无效或已处理")
		return
	}
	state := s.Appeal
	current := false
	for _, row := range state.Question.Keys {
		for _, b := range row {
			if b.CallbackData == q.Data {
				current = true
			}
		}
	}
	if !current || q.Message.Message.ID != state.MessageID {
		api.Ack(q, "请使用最新申诉题")
		return
	}
	if time.Now().After(state.Question.Until) || q.Data != state.Question.Answer {
		state.Question = appealQuestion()
		api.Ack(q, "已换题")
		api.Edit(id, q.Message.Message.ID, "申诉验证 · "+state.Question.Text, state.Question.Keys)
		return
	}
	state.Question = tg.Question{}
	s.Last = time.Now()
	state.WaitingUntil = s.Last.Add(30 * time.Minute)
	api.Ack(q, "验证通过")
	api.Edit(id, q.Message.Message.ID, "请在 30 分钟内发送一条不超过 500 字的纯文字申诉。", nil)
}
func (a *App) appealText(api tg.API, m *models.Message, u store.Row) bool {
	id := m.Chat.ID
	s := a.visitors[id]
	if s == nil || s.Appeal == nil {
		return false
	}
	st := s.Appeal
	if !a.canAppeal(id) || u.On("trusted") {
		s.Appeal = nil
		return false
	}
	if st.WaitingUntil.IsZero() {
		if time.Now().After(st.Question.Until) {
			s.Appeal = nil
			api.Send(id, "验证已过期，请重新点击申请解封。", nil)
		} else {
			api.Send(id, "请先完成申诉验证。", nil)
		}
		return true
	}
	if time.Now().After(st.WaitingUntil) {
		s.Appeal = nil
		api.Send(id, "已超时，请重新点击申请解封。", nil)
		return true
	}
	text := strings.TrimSpace(m.Text)
	if text == "" || strings.HasPrefix(text, "/") || utf8.RuneCountInString(text) > 500 {
		api.Send(id, "请只发送一条 1 到 500 字的文字说明。", nil)
		return true
	}
	s.Appeal = nil
	if a.Run("INSERT OR IGNORE INTO appeals(user_id,status,platforms,reason,created_at) VALUES(?,'pending',?,?,?)", id, st.Platforms, text, time.Now().UnixMilli()) != 1 {
		return true
	}
	api.Send(id, "已收到申诉，请等待主人审核。", nil)
	a.appealCard(api, id)
	return true
}
func (a *App) appealCard(api tg.API, id int64) {
	r := a.One("SELECT * FROM appeals WHERE user_id=? AND status='pending'", id)
	if r == nil {
		return
	}
	uid := r["user_id"]
	api.Send(a.Owner, "📝 解封申诉 · "+label(a.user(id))+"\n命中："+r["platforms"]+"\n说明："+r["reason"], tg.Keys{
		{tg.B("✅ 通过并加信任", "ap:trust:"+uid)},
		{tg.B("✅ 仅本次放行", "ap:ok:"+uid), tg.B("❌ 驳回", "ap:no:"+uid)},
	})
}
func (a *App) decideAppeal(api tg.API, q *models.CallbackQuery) {
	if !tg.Valid(q) || q.From.ID != a.Owner {
		return
	}
	op, raw, _ := strings.Cut(strings.TrimPrefix(q.Data, "ap:"), ":")
	id := tg.ID(raw)
	if id <= 0 || (op != "ok" && op != "trust" && op != "no") {
		api.Ack(q, "操作无效")
		return
	}
	status := "approved"
	msg := "申诉已通过，下一条消息可免反广告检查，请重新发送。"
	if op == "no" {
		status = "rejected"
		msg = "申诉未通过，无法再次申请。"
	} else if op == "trust" {
		msg = "申诉已通过，主人已将你加入信任名单。"
	}
	tx, e := a.Begin()
	if e != nil {
		panic(e)
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	res, e := tx.Exec(`UPDATE appeals SET status=?,decided_at=? WHERE user_id=? AND status='pending'
 AND EXISTS(SELECT 1 FROM users WHERE id=? AND banned=0)`, status, now, id, id)
	if e != nil {
		panic(e)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		tx.Rollback()
		api.Ack(q, "已处理或访客另有封禁")
		return
	}
	switch op {
	case "trust":
		_, e = tx.Exec("UPDATE users SET trusted=1,verified=1,verified_at=COALESCE(verified_at,?) WHERE id=?", now, id)
	case "ok":
		_, e = tx.Exec("INSERT OR REPLACE INTO settings VALUES(?,'1')", onceKey(id))
	}
	if e != nil {
		panic(e)
	}
	if e = tx.Commit(); e != nil {
		panic(e)
	}
	api.Ack(q, "已处理")
	api.Edit(a.Owner, q.Message.Message.ID, "申诉 "+raw+" · "+map[string]string{"trust": "已信任", "ok": "仅放行一次", "no": "已驳回"}[op], nil)
	api.Send(id, msg, nil)
}
