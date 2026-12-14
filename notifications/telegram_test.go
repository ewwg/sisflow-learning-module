package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// fakeTelegramAPI поднимает локальный сервер, притворяющийся api.telegram.org.
// Позволяет проверить весь путь TelegramSender.Send без реального бота.
func fakeTelegramAPI(t *testing.T, ok bool, description string) (*TelegramSender, *[]byte) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/bottest-token/") {
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		// NewBotAPIWithClient при создании бота вызывает getMe
		var resp map[string]interface{}
		switch strings.TrimPrefix(r.URL.Path, "/bottest-token/") {
		case "getMe":
			resp = map[string]interface{}{
				"ok":     true,
				"result": map[string]interface{}{"id": 1001, "is_bot": true, "first_name": "TestBot", "username": "test_bot"},
			}
		case "sendMessage":
			resp = map[string]interface{}{
				"ok":          ok,
				"result":      map[string]interface{}{"message_id": 1, "date": 1700000000, "chat": map[string]interface{}{"id": 42, "type": "private"}, "text": "ok"},
				"description": description,
			}
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		body, _ := json.Marshal(resp)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	bot, err := tgbotapi.NewBotAPIWithClient("test-token", srv.URL+"/bot%s/%s", srv.Client())
	if err != nil {
		t.Fatal(err)
	}

	// Перехват отправленного JSON: враппер над HTTP-клиентом бота
	var lastBody []byte
	bot.Client = captureClient{inner: srv.Client(), seen: &lastBody}

	return &TelegramSender{bot: bot}, &lastBody
}

type captureClient struct {
	inner *http.Client
	seen  *[]byte
}

func (c captureClient) Do(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		if b, err := io.ReadAll(req.Body); err == nil {
			*c.seen = b
			req.Body = io.NopCloser(bytes.NewReader(b))
		}
	}
	return c.inner.Do(req)
}

// Сквозной тест: float64-метаданные (как после JSON) + HTML-экранирование + ParseMode
func TestTelegramSendRealFlow(t *testing.T) {
	ts, lastBody := fakeTelegramAPI(t, true, "")

	err := ts.Send(context.Background(), Message{
		UserID: 42,
		Title:  "Напоминание <встреча>",
		Body:   "Начало в 15:00 & переговорка №3",
		// как после JSON round-trip: int64 -> float64
		Metadata: map[string]interface{}{"telegram_id": float64(42)},
	})
	if err != nil {
		t.Fatalf("send failed: %v", err)
	}

	// v5.5.1 отправляет параметры как form-urlencoded
	sent, err := url.ParseQuery(string(*lastBody))
	if err != nil {
		t.Fatalf("bad request body: %v (%s)", err, *lastBody)
	}
	t.Logf("sent body: %s", *lastBody)

	if sent.Get("parse_mode") != "HTML" {
		t.Errorf("parse_mode = %v, want HTML", sent.Get("parse_mode"))
	}
	if sent.Get("chat_id") != "42" {
		t.Errorf("chat_id = %v, want 42", sent.Get("chat_id"))
	}
	text := sent.Get("text")
	if !strings.Contains(text, "&lt;встреча&gt;") {
		t.Errorf("title not HTML-escaped: %q", text)
	}
	if strings.Contains(text, "<встреча>") {
		t.Errorf("raw HTML passed to API: %q", text)
	}
}

// Ошибка API оборачивается и уводит канал в fallback
func TestTelegramSendAPIError(t *testing.T) {
	ts, _ := fakeTelegramAPI(t, false, "Bad Request: can't parse entities")

	err := ts.Send(context.Background(), Message{
		Metadata: map[string]interface{}{"telegram_id": int64(42)},
	})
	if err == nil || !strings.Contains(err.Error(), "telegram send failed") {
		t.Fatalf("expected wrapped error, got: %v", err)
	}
	t.Logf("api error: %v", err)
}

func TestTelegramSendUsesConfiguredDefaultChatID(t *testing.T) {
	ts, lastBody := fakeTelegramAPI(t, true, "")
	ts.defaultChatID = 42
	if err := ts.Send(context.Background(), Message{Title: "Assigned", Body: "Course"}); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	sent, err := url.ParseQuery(string(*lastBody))
	if err != nil {
		t.Fatal(err)
	}
	if sent.Get("chat_id") != "42" {
		t.Fatalf("chat_id = %q, want 42", sent.Get("chat_id"))
	}
}

func TestTelegramSendRequiresChatID(t *testing.T) {
	ts, _ := fakeTelegramAPI(t, true, "")
	err := ts.Send(context.Background(), Message{Title: "Assigned"})
	if err == nil || !strings.Contains(err.Error(), "chat_id is not configured") {
		t.Fatalf("expected missing chat id error, got %v", err)
	}
}

func TestTelegramHTTPClientRequiresCompleteSOCKS5Config(t *testing.T) {
	_, err := newTelegramHTTPClient(TelegramProxyConfig{Type: "socks5", Host: "127.0.0.1"})
	if err == nil || !strings.Contains(err.Error(), "host and port are required") {
		t.Fatalf("expected incomplete proxy config error, got %v", err)
	}
}

func TestTelegramHTTPClientRejectsUnsupportedProxyType(t *testing.T) {
	_, err := newTelegramHTTPClient(TelegramProxyConfig{Type: "http", Host: "127.0.0.1", Port: 8080})
	if err == nil || !strings.Contains(err.Error(), "only socks5 is supported") {
		t.Fatalf("expected unsupported proxy type error, got %v", err)
	}
}

func TestTelegramHTTPClientBuildsSOCKS5Transport(t *testing.T) {
	client, err := newTelegramHTTPClient(TelegramProxyConfig{Type: "socks5", Host: "127.0.0.1", Port: 19999})
	if err != nil {
		t.Fatalf("create SOCKS5 client: %v", err)
	}
	if client.Timeout == 0 {
		t.Fatal("expected bounded Telegram HTTP timeout")
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.DialContext == nil {
		t.Fatal("expected HTTP transport with SOCKS5 dialer")
	}
}
