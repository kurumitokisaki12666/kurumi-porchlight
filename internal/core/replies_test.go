package core

import (
	"encoding/json"
	"github.com/go-telegram/bot/models"
	"strings"
	"testing"
)

func TestReplies(t *testing.T) {
	for _, direction := range []string{"in", "out"} {
		for _, mode := range []string{"quote", "fallback", "missing", "plain"} {
			t.Run(direction+"-"+mode, func(t *testing.T) {
				f := fixtureFor(t)
				f.Run("INSERT INTO users(id,first_seen,last_seen,trusted,verified,announced) VALUES(1,0,0,1,1,1)")
				f.record(1, "in", message(1, "原文"), 17, 27)
				f.record(2, "in", message(2, "其他"), 17, 28)
				f.record(1, "card", nil, 0, 37)
				m := message(1, "回复")
				orig, want := 17, 27
				if direction == "out" {
					m = message(100, "回信")
					orig, want = 27, 17
				}
				if mode == "missing" {
					orig = 37
				}
				m.ReplyToMessage = &models.Message{ID: orig}
				if mode != "plain" {
					m.Quote = &models.TextQuote{Text: "原文", Entities: []models.MessageEntity{{Type: "bold", Offset: 0, Length: 2}}}
				}
				f.mu.Lock()
				f.badQuote = mode == "fallback"
				f.mu.Unlock()
				f.Handle(f.api, &models.Update{Message: m})
				f.mu.Lock()
				defer f.mu.Unlock()
				n := 1
				if f.badQuote {
					n = 2
				}
				if len(f.replies) != n {
					t.Fatal(f.replies)
				}
				for i, raw := range f.replies {
					if mode == "missing" {
						if raw != "" {
							t.Fatal(raw)
						}
						continue
					}
					var p models.ReplyParameters
					if json.Unmarshal([]byte(raw), &p) != nil || p.MessageID != want || !p.AllowSendingWithoutReply {
						t.Fatal(raw)
					}
					if i == 0 && mode != "plain" {
						if p.Quote != "原文" || len(p.QuoteEntities) != 1 {
							t.Fatal(raw)
						}
					} else if p.Quote != "" || len(p.QuoteEntities) != 0 {
						t.Fatal(raw)
					}
				}
			})
		}
	}
}
func TestQuoteLimit(t *testing.T) {
	q := &models.TextQuote{Text: strings.Repeat("😀", 513), Entities: []models.MessageEntity{{Type: "bold", Length: 1026}, {Type: "italic", Offset: 1024, Length: 2}}}
	r := replyParameters(9, q)
	if r.Quote != strings.Repeat("😀", 512) || len(r.QuoteEntities) != 1 || r.QuoteEntities[0].Length != 1024 {
		t.Fatal("quote UTF-16")
	}
}
