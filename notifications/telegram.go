package notifications

import (
	"context"
	"fmt"
	"html"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"golang.org/x/net/proxy"
)

type TelegramSender struct {
	bot           *tgbotapi.BotAPI
	defaultChatID int64
}

// TelegramProxyConfig configures an optional outbound proxy for Telegram only.
type TelegramProxyConfig struct {
	Type string `json:"type"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

func newTelegramHTTPClient(cfg TelegramProxyConfig) (*http.Client, error) {
	typ := strings.ToLower(strings.TrimSpace(cfg.Type))
	host := strings.TrimSpace(cfg.Host)
	if typ == "" && host == "" && cfg.Port == 0 {
		return &http.Client{Timeout: 30 * time.Second}, nil
	}
	if typ != "socks5" {
		return nil, fmt.Errorf("unsupported Telegram proxy type %q: only socks5 is supported", cfg.Type)
	}
	if host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("invalid Telegram SOCKS5 proxy address: host and port are required")
	}

	dialer, err := proxy.SOCKS5("tcp", net.JoinHostPort(host, strconv.Itoa(cfg.Port)), nil, proxy.Direct)
	if err != nil {
		return nil, fmt.Errorf("create Telegram SOCKS5 dialer: %w", err)
	}

	transport := &http.Transport{}
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = defaultTransport.Clone()
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if contextDialer, ok := dialer.(proxy.ContextDialer); ok {
			return contextDialer.DialContext(ctx, network, address)
		}
		return dialer.Dial(network, address)
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}, nil
}

// telegramContextHTTPClient добавляет context к HTTP-запросам Telegram API,
// сохраняя исходный HTTP-клиент и настроенный API endpoint.
type telegramContextHTTPClient struct {
	ctx    context.Context
	client interface {
		Do(*http.Request) (*http.Response, error)
	}
}

func (c telegramContextHTTPClient) Do(req *http.Request) (*http.Response, error) {
	return c.client.Do(req.WithContext(c.ctx))
}

func NewTelegramSender(token string) (*TelegramSender, error) {
	return NewTelegramSenderWithChatID(token, 0)
}

// NewTelegramSenderWithChatID configures the single-recipient Telegram channel.
// A per-message telegram_id in Metadata overrides this default.
func NewTelegramSenderWithChatID(token string, chatID int64) (*TelegramSender, error) {
	return NewTelegramSenderWithConfig(token, chatID, TelegramProxyConfig{})
}

// NewTelegramSenderWithConfig creates the Telegram bot with an optional
// channel-specific SOCKS5 proxy. Other notification channels are unaffected.
func NewTelegramSenderWithConfig(token string, chatID int64, proxyCfg TelegramProxyConfig) (*TelegramSender, error) {
	client, err := newTelegramHTTPClient(proxyCfg)
	if err != nil {
		return nil, fmt.Errorf("telegram HTTP client init failed: %w", err)
	}
	bot, err := tgbotapi.NewBotAPIWithClient(token, tgbotapi.APIEndpoint, client)
	if err != nil {
		return nil, fmt.Errorf("telegram bot init failed: %w", err)
	}
	return &TelegramSender{bot: bot, defaultChatID: chatID}, nil
}

func (t *TelegramSender) Channel() Channel {
	return ChannelTelegram
}

// telegramIDFromMetadata достаёт telegram_id вне зависимости от типа:
// int64/int приходят при явной сборке Message, float64 — после JSON-сериализации.
func telegramIDFromMetadata(meta map[string]interface{}) (int64, bool) {
	switch v := meta["telegram_id"].(type) {
	case int64:
		return v, v != 0
	case int:
		return int64(v), v != 0
	case float64:
		if v == math.Trunc(v) {
			return int64(v), v != 0
		}
	}
	return 0, false
}

func (t *TelegramSender) Send(ctx context.Context, msg Message) error {
	telegramID, ok := telegramIDFromMetadata(msg.Metadata)
	if !ok {
		telegramID = t.defaultChatID
	}
	if telegramID == 0 {
		return fmt.Errorf("telegram chat_id is not configured (set notifications.telegram.chat_id or message metadata telegram_id)")
	}

	text := fmt.Sprintf(
		"<b>%s</b>\n\n%s",
		html.EscapeString(msg.Title),
		html.EscapeString(msg.Body),
	)

	tgMsg := tgbotapi.NewMessage(telegramID, text)
	tgMsg.ParseMode = "HTML"

	// Копируем BotAPI: сохраняются токен, приватный API endpoint
	// и прочие настройки, но HTTP-клиент получает context текущей отправки.
	bot := *t.bot

	client := bot.Client
	if client == nil {
		client = http.DefaultClient
	}

	bot.Client = telegramContextHTTPClient{
		ctx:    ctx,
		client: client,
	}

	_, err := bot.Send(tgMsg)
	if err != nil {
		return fmt.Errorf("telegram send failed: %w", err)
	}

	return nil
}
