package core

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestReactions(t *testing.T) {
	f := fixtureFor(t)
	f.record(1, "in", message(1, "a"), 17, 27)
	f.record(2, "out", message(2, "b"), 17, 28)
	f.record(2, "card", nil, 0, 29)
	emoji := func(v string) models.ReactionType {
		return models.ReactionType{Type: "emoji", ReactionTypeEmoji: &models.ReactionTypeEmoji{Emoji: v}}
	}
	paid := models.ReactionType{Type: "paid"}
	custom := models.ReactionType{Type: "custom_emoji"}
	send := func(id int64, mid int, isBot bool, rs ...models.ReactionType) {
		f.Handle(f.api, &models.Update{MessageReaction: &models.MessageReactionUpdated{Chat: models.Chat{ID: id, Type: "private"}, MessageID: mid, User: &models.User{ID: id, IsBot: isBot}, NewReaction: rs}})
	}
	send(1, 17, false, paid, custom, emoji("👍"), emoji("❤"))
	send(100, 28, false, emoji("👍"))
	send(100, 27, false)
	send(2, 17, false)
	send(1, 17, true, emoji("👍"))
	send(1, 17, false, paid)
	send(1, 17, false, custom)
	send(100, 29, false, emoji("👍"))
	send(1, 19, false, emoji("👍"))
	for _, code := range []int{400, 403} {
		f.mu.Lock()
		f.reactionStatus = code
		f.mu.Unlock()
		send(1, 17, false, emoji("👍"))
	}
	const up = `[{"type":"emoji","emoji":"👍"}]`
	f.mu.Lock()
	defer f.mu.Unlock()
	want := []string{"100/27/" + up, "2/17/" + up, "1/17/[]", "100/28/[]", "100/27/" + up, "100/27/" + up}
	if !slices.Equal(f.reactions, want) || len(f.calls) != len(want) {
		t.Fatal(f.reactions, f.calls)
	}
}

func TestReactionFailureDoesNotStopRelay(t *testing.T) {
	f := fixtureFor(t)
	f.Run("INSERT INTO users(id,first_seen,last_seen,trusted,verified,announced) VALUES(1,0,0,1,1,1)")
	f.record(1, "in", message(1, "原文"), 17, 27)
	f.mu.Lock()
	f.reactionStatus = 400
	f.mu.Unlock()
	var u models.Update
	if err := json.Unmarshal([]byte(`{"message_reaction":{"chat":{"id":1,"type":"private"},"user":{"id":1,"is_bot":false},"message_id":17,"new_reaction":[{"type":"paid"},{"type":"emoji","emoji":"👍"}]}}`), &u); err != nil {
		t.Fatal(err)
	}
	f.Handle(f.api, &u)
	f.send(1, "继续转发")
	if !strings.Contains(f.all(), "setMessageReaction 100") || !strings.Contains(f.all(), "copyMessage 100") {
		t.Fatal(f.all())
	}
}
