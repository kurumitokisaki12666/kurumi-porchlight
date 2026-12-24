package tg

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/joho/godotenv"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Button = models.InlineKeyboardButton
type Keys = [][]Button

func B(text, data string) Button { return Button{Text: text, CallbackData: data} }
func Env(k, def string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	return v
}
func Num(k string, def int) int {
	v, e := strconv.Atoi(Env(k, ""))
	if e != nil || v < 0 {
		return def
	}
	return v
}
func Bool(k string, def bool) bool {
	v := strings.ToLower(Env(k, ""))
	if v == "" {
		return def
	}
	return v == "true" || v == "yes" || v == "1" || v == "on"
}
func ID(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }
func Clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}
func Load() error {
	err := godotenv.Load()
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

type API struct {
	*bot.Bot
	Ctx context.Context
}
type Handler func(API, *models.Update)

func New(token string, handler Handler, onAuth func()) (*bot.Bot, error) {
	return bot.New(token, bot.WithSkipGetMe(), bot.WithAllowedUpdates(bot.AllowedUpdates{"message", "edited_message", "callback_query", "message_reaction"}), bot.WithNotAsyncHandlers(), bot.WithWorkers(1),
		bot.WithHTTPClient(30*time.Second, &http.Client{Timeout: 40 * time.Second}),
		bot.WithErrorsHandler(func(e error) {
			if errors.Is(e, bot.ErrorUnauthorized) {
				onAuth()
				return
			}
			if !errors.Is(e, context.Canceled) {
				log.Print("Telegram 长轮询异常，稍后重试")
			}
		}), bot.WithDefaultHandler(func(ctx context.Context, b *bot.Bot, u *models.Update) {
			defer func() {
				if recover() != nil {
					log.Printf("处理更新 %d 失败，请检查数据库与配置", u.ID)
				}
			}()
			handler(API{b, ctx}, u)
		}))
}
func Poll(ctx context.Context, token string, h Handler, commands []models.BotCommand) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	denied := make(chan struct{}, 1)
	b, err := New(token, h, func() {
		select {
		case denied <- struct{}{}:
		default:
		}
		cancel()
	})
	if err != nil {
		return 1
	}
	me, err := b.GetMe(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		log.Print("无法连接 Telegram，请检查网络和 Token")
		if errors.Is(err, bot.ErrorUnauthorized) || errors.Is(err, bot.ErrorNotFound) {
			return 41
		}
		return 1
	}
	b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: commands})
	log.Printf("@%s 已启动", me.Username)
	b.Start(ctx)
	select {
	case <-denied:
		return 41
	default:
		return 0
	}
}
func (a API) Send(id int64, text string, k Keys) int {
	p := &bot.SendMessageParams{ChatID: id, Text: Clip(text, 3500)}
	if len(k) > 0 {
		p.ReplyMarkup = &models.InlineKeyboardMarkup{InlineKeyboard: k}
	}
	m, e := a.SendMessage(a.Ctx, p)
	if e != nil {
		log.Print("消息发送失败")
		return 0
	}
	return m.ID
}
func (a API) Edit(id int64, mid int, text string, k Keys) {
	p := &bot.EditMessageTextParams{ChatID: id, MessageID: mid, Text: Clip(text, 3500)}
	if len(k) > 0 {
		p.ReplyMarkup = &models.InlineKeyboardMarkup{InlineKeyboard: k}
	}
	a.EditMessageText(a.Ctx, p)
}
func (a API) Ack(q *models.CallbackQuery, s string) {
	a.AnswerCallbackQuery(a.Ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID, Text: Clip(s, 160)})
}
func (a API) Delete(id int64, mid int) {
	a.DeleteMessage(a.Ctx, &bot.DeleteMessageParams{ChatID: id, MessageID: mid})
}
func Private(m *models.Message) bool {
	return m != nil && m.Chat.Type == "private" && m.From != nil && !m.From.IsBot && m.From.ID == m.Chat.ID
}
func Valid(q *models.CallbackQuery) bool {
	m := q.Message.Message
	return m != nil && m.Chat.Type == "private" && m.Chat.ID == q.From.ID && !q.From.IsBot
}
func pick(n int) int {
	v, e := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if e != nil {
		panic(e)
	}
	return int(v.Int64())
}

type Question struct {
	Kind, Answer, Text string
	Keys               Keys
	Until              time.Time
}

func Challenge(mode string, traps bool) Question {
	kinds := []string{"math", "emoji"}
	if traps {
		kinds = append(kinds, "buttons")
	}
	if mode != "math" && mode != "emoji" && !(traps && mode == "buttons") {
		mode = kinds[pick(len(kinds))]
	}
	q := Question{Kind: mode, Until: time.Now().Add(5 * time.Minute)}
	options := []string{"🐱", "🐻", "🐼", "🐯", "🐸", "🐶"}
	width := 3
	switch mode {
	case "math":
		if traps {
			return q
		} // Private verification uses a rendered problem.
		a, b := pick(15)+1, pick(15)+1
		q.Text = fmt.Sprintf("请选择正确结果：%d + %d = ?", a, b)
		width = 2
		options = nil
		for i := 0; i < 4; i++ {
			options = append(options, strconv.Itoa(a+b+i))
		}
		for i := 3; i > 0; i-- {
			j := pick(i + 1)
			options[i], options[j] = options[j], options[i]
		}
		q.Answer = "vf:m:" + strconv.Itoa(a+b)
	case "emoji":
		i := pick(len(options))
		q.Text = "请找出 " + options[i]
		q.Answer = fmt.Sprintf("vf:e:%d", i)
	case "buttons":
		q.Text = "请点击真人按钮完成验证，注意陷阱。"
		q.Answer = "vf:ok"
		options = nil
		q.Keys = Keys{{B("我是真人", "vf:ok")}}
	}
	for i, v := range options {
		if i%width == 0 {
			q.Keys = append(q.Keys, []Button{})
		}
		data := "vf:m:" + v
		if mode == "emoji" {
			data = fmt.Sprintf("vf:e:%d", i)
		}
		q.Keys[i/width] = append(q.Keys[i/width], B(v, data))
	}
	q.Keys = append(q.Keys, []Button{B("换一题", "vf:skip")})
	if traps {
		j := len(q.Keys) - 1
		if mode == "buttons" {
			j = 0
		}
		q.Keys[j] = append(q.Keys[j], B("免验证直接进入", "vf:trap"))
		if pick(2) == 1 {
			q.Keys[j][0], q.Keys[j][1] = q.Keys[j][1], q.Keys[j][0]
		}
	}
	return q
}
