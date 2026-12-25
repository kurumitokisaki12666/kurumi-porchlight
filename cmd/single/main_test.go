package main

import (
	"github.com/go-telegram/bot/models"
	"testing"
)

func TestSetupOwner(t *testing.T) {
	m := &models.Message{From: &models.User{ID: 42}, Chat: models.Chat{Type: "private", ID: 42}, Text: "旧消息"}
	if setupOwner(m) != 0 {
		t.Fatal("unexpected message selected")
	}
	m.Text = "/start"
	if setupOwner(m) != 42 || !confirmOwner(42, "42") || confirmOwner(42, "43") || confirmOwner(0, "42") {
		t.Fatal("owner mismatch")
	}
}
