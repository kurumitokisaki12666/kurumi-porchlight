package core

import (
	"github.com/go-telegram/bot/models"
	"porchlight/internal/tg"
	"strings"
	"testing"
	"time"
)

func known(t *testing.T) *fixture {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.Run("INSERT INTO users(id,verified,first_seen,last_seen) VALUES(42,1,0,0)")
	return f
}

func TestNoImplicitRecipient(t *testing.T) {
	f := known(t)
	f.send(100, "预算 42 元")
	if strings.Contains(f.all(), "copyMessage 42") {
		t.Fatal("unaddressed text relayed")
	}
	f.send(100, "/r 42 你好")
	if !strings.Contains(f.all(), "sendMessage 42 你好") {
		t.Fatal("explicit address failed")
	}
}
func TestPendingEditFiltered(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.send(3, "hello")
	f.Handle(f.api, &models.Update{EditedMessage: message(3, "usdt")})
	f.solve(3)
	if strings.Contains(f.all(), "copyMessage") || !strings.Contains(f.all(), "已拦截") {
		t.Fatal("pending edit escaped filter")
	}
}
func TestReviewEditInvalidatesCard(t *testing.T) {
	f := known(t)
	f.Probation = 3
	f.send(42, "https://example.com")
	var key string
	for k := range f.review {
		key = k
	}
	if key == "" {
		t.Fatal("no review")
	}
	f.Handle(f.api, &models.Update{EditedMessage: message(42, "https://other.com")})
	f.click(100, "allow:"+key)
	if strings.Contains(f.all(), "copyMessage") {
		t.Fatal("stale approval relayed changed message")
	}
}
func TestEditedLinkDuringProbation(t *testing.T) {
	f := known(t)
	f.Probation = 1
	f.send(42, "hello")
	f.Handle(f.api, &models.Update{EditedMessage: message(42, "https://example.com")})
	if strings.Contains(f.all(), "editMessageText 100 https:") || len(f.review) != 1 {
		t.Fatal("no probation review on edit")
	}
	for k := range f.review {
		f.click(100, "allow:"+k)
	}
	if strings.Count(f.all(), "copyMessage 100") != 1 || !strings.Contains(f.all(), "editMessageText 100 https:") {
		t.Fatal("edit not applied in place")
	}
}
func TestBlockCardOnlyPermitsTrust(t *testing.T) {
	f := fixtureFor(t)
	f.hit(42)
	f.send(42, "hello")
	for k := range f.review {
		f.click(100, "allow:"+k)
	}
	if strings.Contains(f.all(), "copyMessage") {
		t.Fatal("unsupported action released block")
	}
}
func TestOnceDoesNotDropExtraMessageSilently(t *testing.T) {
	f := fixtureFor(t)
	f.hit(42)
	f.Set(onceKey(42), "1")
	f.send(42, "first")
	f.send(42, "second")
	if !strings.Contains(f.all(), "未暂存") {
		t.Fatal("missing refusal notice")
	}
}

func TestChangedReviewStillFilters(t *testing.T) {
	f := known(t)
	f.Probation = 1
	f.send(42, "hello")
	edit := func(text string) { f.Handle(f.api, &models.Update{EditedMessage: message(42, text)}) }
	edit("https://example.org")
	edit("usdt")
	for k := range f.review {
		f.click(100, "allow:"+k)
	}
	if strings.Contains(f.all(), "editMessageText 100 usdt") || !strings.Contains(f.all(), "已拦截") {
		t.Fatal("reviewed edit skipped word filter")
	}
}
func TestHiddenTargetIsVisibleToReviewer(t *testing.T) {
	f := known(t)
	f.Probation = 1
	m := message(42, "点击查看")
	m.Entities = []models.MessageEntity{{Type: "text_link", Offset: 0, Length: 4, URL: "https://example.com/abc"}}
	f.Handle(f.api, &models.Update{Message: m})
	if !strings.Contains(f.all(), "https://example.com/abc") || strings.Contains(f.all(), "copyMessage") {
		t.Fatal("link missing from review")
	}
}
func TestReplyEditPrivacy(t *testing.T) {
	f := known(t)
	f.send(100, "/r 42 first")
	for _, v := range []string{"/r 42 changed", "/r 43 other", "/note 42 private"} {
		f.Handle(f.api, &models.Update{EditedMessage: message(100, v)})
	}
	if !strings.Contains(f.all(), "editMessageText 42 changed") || strings.Count(f.all(), "editMessageText 42") != 1 || f.One("SELECT text FROM messages WHERE direction='out'")["text"] != "changed" {
		t.Fatal(f.all())
	}
}
func TestReviewPreservesCurrentMapping(t *testing.T) {
	f := known(t)
	f.Probation = 1
	f.send(42, "hello")
	f.Handle(f.api, &models.Update{EditedMessage: message(42, "https://example.com")})
	for k := range f.review {
		f.click(100, "allow:"+k)
	}
	if f.user(42).Int("passed_count") != 1 || f.One("SELECT text FROM messages WHERE direction='in'")["text"] != "https://example.com" {
		t.Fatal("edit changed counts or stale history")
	}
}

func BenchmarkWordFilter(b *testing.B) {
	a, err := Open(Config{File: ":memory:", Seed: true})
	if err != nil {
		b.Fatal(err)
	}
	defer a.Close()
	b.ReportAllocs()
	for b.Loop() {
		a.filtered(tg.API{}, nil, "你好，周末的会议安排好了吗？")
	}
}

func TestEditedHistoryRespectsPrivacy(t *testing.T) {
	f := known(t)
	f.Log = false
	f.send(42, "hello")
	f.Handle(f.api, &models.Update{EditedMessage: message(42, "私密")})
	if f.One("SELECT id FROM messages WHERE text IS NOT NULL") != nil {
		t.Fatal("edit enabled message logging")
	}
}
func TestHiddenLinkMatchesFilter(t *testing.T) {
	f := known(t)
	m := message(42, "正常标题")
	m.Entities = []models.MessageEntity{{Type: "text_link", Offset: 0, Length: 4, URL: "https://example.org/usdt"}}
	f.Handle(f.api, &models.Update{Message: m})
	if !strings.Contains(f.all(), "已拦截") || strings.Contains(f.all(), "copyMessage") {
		t.Fatal("hidden URL skipped filtering")
	}
}
func TestLocalStatsBoundary(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, loc)
	if now.Sub(localDayStart(now)) != time.Hour {
		t.Fatal("incorrect day boundary")
	}
}
