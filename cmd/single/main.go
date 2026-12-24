package main

import (
	"bufio"
	"context"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"os"
	"porchlight/internal/core"
	"porchlight/internal/tg"
	"strings"
	"time"
)

func setup() int {
	in := bufio.NewScanner(os.Stdin)
	fmt.Print("请输入 BotFather Token：")
	if !in.Scan() {
		return 1
	}
	token := strings.TrimSpace(in.Text())
	if strings.ContainsAny(token, " \t#$'\"") || !strings.Contains(token, ":") {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var id int64
	b, e := tg.New(token, func(_ tg.API, u *models.Update) {
		if tg.Private(u.Message) && id == 0 {
			id = u.Message.Chat.ID
			cancel()
		}
	}, cancel)
	if e != nil {
		return 1
	}
	me, e := b.GetMe(ctx)
	if e != nil {
		fmt.Println("无法验证 Token")
		return 1
	}
	fmt.Printf("请向 @%s 发送 /start，等待 3 分钟。\n", me.Username)
	b.DeleteWebhook(ctx, &bot.DeleteWebhookParams{DropPendingUpdates: false})
	b.Start(ctx)
	fmt.Printf("识别到 %d，请核对并重新输入自己的数字 ID：", id)
	if !in.Scan() || tg.ID(in.Text()) <= 0 {
		return 1
	}
	f, e := os.OpenFile(".env", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		fmt.Println("无法新建 .env，已有配置不会被覆盖")
		return 1
	}
	_, e = fmt.Fprintf(f, "BOT_TOKEN=%s\nADMIN_ID=%d\n", token, tg.ID(in.Text()))
	if f.Close() != nil || e != nil {
		return 1
	}
	return 0
}
func run() int {
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		return setup()
	}
	if tg.Load() != nil {
		fmt.Println("无法读取 .env")
		return 2
	}
	ctx, cancel := tg.Context()
	defer cancel()
	return core.Run(ctx)
}
func main() { os.Exit(run()) }
