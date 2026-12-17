package notifications

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

// ---------- fakes ----------

type fakeSender struct {
	ch    Channel
	err   error
	calls int
}

func (f *fakeSender) Channel() Channel { return f.ch }
func (f *fakeSender) Send(context.Context, Message) error {
	f.calls++
	return f.err
}

// ---------- fallback logic ----------

func TestFallbackFirstSuccess(t *testing.T) {
	svc := NewService()
	email := &fakeSender{ch: ChannelEmail, err: errors.New("smtp down")}
	tg := &fakeSender{ch: ChannelTelegram}
	svc.Register(email)
	svc.Register(tg)

	err := svc.Send(context.Background(), Message{
		UserID:   1,
		Channels: []Channel{ChannelEmail, ChannelTelegram},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if email.calls != 1 || tg.calls != 1 {
		t.Fatalf("calls: email=%d telegram=%d", email.calls, tg.calls)
	}
}

func TestAllChannelsFail(t *testing.T) {
	svc := NewService()
	svc.Register(&fakeSender{ch: ChannelEmail, err: errors.New("smtp down")})
	svc.Register(&fakeSender{ch: ChannelTelegram, err: errors.New("tg down")})

	err := svc.Send(context.Background(), Message{UserID: 2, Channels: []Channel{ChannelEmail, ChannelTelegram}})
	if err == nil || !strings.Contains(err.Error(), "all channels failed") {
		t.Fatalf("expected 'all channels failed', got: %v", err)
	}
}

// Ни один канал не зарегистрирован: ошибка должна быть осмысленной, без %!w(<nil>)
func TestUnregisteredChannelsError(t *testing.T) {
	svc := NewService()
	err := svc.Send(context.Background(), Message{UserID: 3, Channels: []Channel{ChannelPush}})
	if err == nil {
		t.Fatal("expected error")
	}
	t.Logf("unregistered error: %q", err.Error())
	if strings.Contains(err.Error(), "%!w") {
		t.Fatalf("broken %%w with nil error: %q", err.Error())
	}
}

// ---------- metadata nil-safety ----------

func TestEmailNilMetadataNoPanic(t *testing.T) {
	e := NewEmailSender(EmailConfig{Host: "127.0.0.1", Port: 1})
	err := e.Send(context.Background(), Message{}) // Metadata == nil
	if err == nil || !strings.Contains(err.Error(), "email not found") {
		t.Fatalf("expected 'email not found', got: %v", err)
	}
}

// ---------- telegram_id: разные типы метаданных ----------

func TestTelegramIDFromMetadata(t *testing.T) {
	cases := []struct {
		name string
		in   map[string]interface{}
		want int64
		ok   bool
	}{
		{"int64 direct", map[string]interface{}{"telegram_id": int64(42)}, 42, true},
		{"int direct", map[string]interface{}{"telegram_id": int(42)}, 42, true},
		{"float64 after JSON", map[string]interface{}{"telegram_id": float64(42)}, 42, true},
		{"float64 fractional", map[string]interface{}{"telegram_id": 42.5}, 0, false},
		{"string", map[string]interface{}{"telegram_id": "42"}, 0, false},
		{"missing", map[string]interface{}{}, 0, false},
		{"nil map", nil, 0, false},
	}

	// подтверждаем: JSON round-trip превращает int64 в float64
	b, _ := json.Marshal(map[string]interface{}{"telegram_id": int64(42)})
	var viaQueue map[string]interface{}
	if err := json.Unmarshal(b, &viaQueue); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name string
		in   map[string]interface{}
		want int64
		ok   bool
	}{"int64 via JSON round-trip", viaQueue, 42, true})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := telegramIDFromMetadata(tc.in)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got (%d, %v), want (%d, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// ---------- фейковый SMTP: кодировка Subject и защита от header injection ----------

func newFakeSMTP(t *testing.T) (port int, captured <-chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	ch := make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		write := func(s string) {
			w.WriteString(s + "\r\n")
			w.Flush()
		}
		write("220 fake ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.TrimRight(line, "\r\n")
			if inData {
				if cmd == "." {
					inData = false
					ch <- data.String()
					write("250 queued")
				} else {
					data.WriteString(line)
				}
				continue
			}
			upper := strings.ToUpper(cmd)
			switch {
			case strings.HasPrefix(upper, "EHLO"):
				write("250-fake greets")
				write("250 HELP")
			case strings.HasPrefix(upper, "AUTH PLAIN"):
				write("235 ok")
			case strings.HasPrefix(upper, "DATA"):
				write("354 go")
				inData = true
			case strings.HasPrefix(upper, "QUIT"):
				write("221 bye")
				return
			default:
				write("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, ch
}

func TestEmailHeadersRealSMTPFlow(t *testing.T) {
	port, captured := newFakeSMTP(t)
	e := NewEmailSender(EmailConfig{
		Host: "127.0.0.1", Port: port,
		From: "noreply@example.com",
	})

	err := e.Send(context.Background(), Message{
		Title:    "Напоминание\r\nBcc: hacker@evil.com",
		Body:     "Привет, <b>мир</b>",
		Metadata: map[string]interface{}{"email": "user@example.com"},
	})
	if err != nil {
		t.Fatalf("send against fake SMTP failed: %v", err)
	}

	raw := <-captured
	t.Logf("captured message:\n%s", raw)

	// Заголовки письма — построчно: ни одна строка сообщения не должна
	// начинаться с "Bcc:" как отдельный header (это и есть header injection)
	for _, line := range strings.Split(raw, "\r\n") {
		if strings.HasPrefix(line, "Bcc:") {
			t.Errorf("HEADER INJECTION: строка %q пробилась как отдельный заголовок", line)
		}
	}
	if !strings.Contains(raw, "Subject: =?utf-8?") {
		t.Error("Subject не закодирован по RFC 2047")
	}
	if !strings.Contains(raw, "Date: ") {
		t.Error("отсутствует заголовок Date")
	}
}

func TestEmailRefusesCredentialsWithoutSTARTTLS(t *testing.T) {
	port, _ := newFakeSMTP(t)
	e := NewEmailSender(EmailConfig{
		Host: "127.0.0.1", Port: port,
		Username: "user", Password: "secret", From: "noreply@example.com",
	})
	err := e.Send(context.Background(), Message{
		Title: "test", Body: "test",
		Metadata: map[string]interface{}{"email": "user@example.com"},
	})
	if err == nil || !strings.Contains(err.Error(), "does not support STARTTLS") {
		t.Fatalf("expected STARTTLS requirement error, got %v", err)
	}
}

func TestServicePersistsExternalChannelDeliveryLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("local-user", "course", "Title", "Body", nil, sqlmock.AnyArg(), `{"email":"person@example.com"}`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at", "delivery_metadata"}).
			AddRow(int64(91), "local-user", "course", "Title", "Body", nil, now, nil, `{"email":"person@example.com"}`))
	mock.ExpectQuery("INSERT INTO public\\.notification_deliveries").
		WithArgs(int64(91), "email").
		WillReturnRows(sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at"}).
			AddRow(int64(1), int64(91), "email", "pending", 1, nil, nil, now, now))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").
		WithArgs(int64(91), "email", "failed", "smtp unavailable", nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("INSERT INTO public\\.notification_deliveries").
		WithArgs(int64(91), "telegram").
		WillReturnRows(sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at"}).
			AddRow(int64(2), int64(91), "telegram", "pending", 1, nil, nil, now, now))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").
		WithArgs(int64(91), "telegram", "sent", nil, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").
		WithArgs(int64(91), "telegram").
		WillReturnResult(sqlmock.NewResult(0, 1))

	svc := NewService()
	svc.SetStore(db)
	svc.Register(&fakeSender{ch: ChannelEmail, err: errors.New("smtp unavailable")})
	svc.Register(&fakeSender{ch: ChannelTelegram})
	if err := svc.Send(context.Background(), Message{UserKey: "local-user", Type: "course", Title: "Title", Body: "Body", Metadata: map[string]interface{}{"email": "person@example.com"}, Channels: []Channel{ChannelEmail, ChannelTelegram}}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationPolicyAllAttemptsEveryConfiguredChannel(t *testing.T) {
	svc := NewService()
	email := &fakeSender{ch: ChannelEmail, err: errors.New("smtp down")}
	telegram := &fakeSender{ch: ChannelTelegram}
	svc.Register(email)
	svc.Register(telegram)
	if err := svc.SetPolicy(PolicyConfig{Mode: "all", Channels: []Channel{ChannelEmail, ChannelTelegram}}); err != nil {
		t.Fatal(err)
	}
	err := svc.Send(context.Background(), Message{UserID: 10})
	if err == nil || !strings.Contains(err.Error(), "smtp down") {
		t.Fatalf("expected provider failure to be reported, got %v", err)
	}
	if email.calls != 1 || telegram.calls != 1 {
		t.Fatalf("all policy must attempt both channels: email=%d telegram=%d", email.calls, telegram.calls)
	}
}

func TestNotificationPolicyFallbackUsesConfiguredChannels(t *testing.T) {
	svc := NewService()
	email := &fakeSender{ch: ChannelEmail, err: errors.New("smtp down")}
	telegram := &fakeSender{ch: ChannelTelegram}
	svc.Register(email)
	svc.Register(telegram)
	if err := svc.SetPolicy(PolicyConfig{Mode: "fallback", Channels: []Channel{ChannelEmail, ChannelTelegram}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Send(context.Background(), Message{UserID: 11}); err != nil {
		t.Fatal(err)
	}
	if email.calls != 1 || telegram.calls != 1 {
		t.Fatalf("unexpected calls: email=%d telegram=%d", email.calls, telegram.calls)
	}
}

func TestNotificationPolicyExplicitMessageChannelsOverrideGlobalDefaults(t *testing.T) {
	svc := NewService()
	windows := &fakeSender{ch: ChannelWindows}
	inapp := &fakeSender{ch: ChannelInApp}
	svc.Register(windows)
	svc.Register(inapp)
	if err := svc.SetPolicy(PolicyConfig{Mode: "all", Channels: []Channel{ChannelWindows, ChannelInApp}}); err != nil {
		t.Fatal(err)
	}

	if err := svc.Send(context.Background(), Message{
		UserID: 12, Channels: []Channel{ChannelInApp},
	}); err != nil {
		t.Fatal(err)
	}
	if windows.calls != 0 || inapp.calls != 1 {
		t.Fatalf("explicit message channels must win: windows=%d inapp=%d", windows.calls, inapp.calls)
	}
}

func TestNotificationPolicyGlobalChannelsAreDefaultsWhenMessageHasNone(t *testing.T) {
	svc := NewService()
	windows := &fakeSender{ch: ChannelWindows}
	inapp := &fakeSender{ch: ChannelInApp}
	svc.Register(windows)
	svc.Register(inapp)
	if err := svc.SetPolicy(PolicyConfig{Mode: "all", Channels: []Channel{ChannelWindows, ChannelInApp}}); err != nil {
		t.Fatal(err)
	}

	if err := svc.Send(context.Background(), Message{UserID: 13}); err != nil {
		t.Fatal(err)
	}
	if windows.calls != 1 || inapp.calls != 1 {
		t.Fatalf("global defaults must be used when message channels are empty: windows=%d inapp=%d", windows.calls, inapp.calls)
	}
}

func TestNotificationPolicyRejectsUnknownMode(t *testing.T) {
	if err := NewService().SetPolicy(PolicyConfig{Mode: "sometimes"}); err == nil {
		t.Fatal("expected invalid mode error")
	}
}

func TestServiceRetryWorkerInheritsAllPolicy(t *testing.T) {
	svc := NewService()
	if err := svc.SetPolicy(PolicyConfig{Mode: "all"}); err != nil {
		t.Fatal(err)
	}
	worker := svc.NewRetryWorker("worker-all")
	if worker.Mode != "all" {
		t.Fatalf("retry worker mode = %q, want all", worker.Mode)
	}
}

func TestNotificationPolicyAllPersistsWindowsAndInAppIndependently(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()

	mock.ExpectQuery("INSERT INTO public\\.notifications").
		WithArgs("local-user", "course", "Title", "Body", nil, sqlmock.AnyArg(), "null").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "notification_type", "title", "body", "source_event_id", "created_at", "read_at", "delivery_metadata"}).
			AddRow(int64(101), "local-user", "course", "Title", "Body", nil, now, nil, `null`))

	mock.ExpectQuery("INSERT INTO public\\.notification_deliveries").
		WithArgs(int64(101), "windows").
		WillReturnRows(sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at"}).
			AddRow(int64(1), int64(101), "windows", "processing", 1, nil, nil, now, now))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").
		WithArgs(int64(101), "windows", "failed", "toast unavailable", nil).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("INSERT INTO public\\.notification_deliveries").
		WithArgs(int64(101), "inapp").
		WillReturnRows(sqlmock.NewRows([]string{"id", "notification_id", "channel", "status", "attempt_count", "last_error", "sent_at", "created_at", "updated_at"}).
			AddRow(int64(2), int64(101), "inapp", "processing", 1, nil, nil, now, now))
	mock.ExpectExec("UPDATE public\\.notification_deliveries").
		WithArgs(int64(101), "inapp", "sent", nil, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	windows := &fakeSender{ch: ChannelWindows, err: errors.New("toast unavailable")}
	inapp := &fakeSender{ch: ChannelInApp}
	svc := NewService()
	svc.SetStore(db)
	svc.Register(windows)
	svc.Register(inapp)
	if err := svc.SetPolicy(PolicyConfig{Mode: "all", Channels: []Channel{ChannelWindows, ChannelInApp}}); err != nil {
		t.Fatal(err)
	}

	err = svc.Send(context.Background(), Message{UserKey: "local-user", Type: "course", Title: "Title", Body: "Body"})
	if err == nil || !strings.Contains(err.Error(), "toast unavailable") {
		t.Fatalf("expected Windows failure to be reported while continuing In-App, got %v", err)
	}
	if windows.calls != 1 || inapp.calls != 1 {
		t.Fatalf("all policy must attempt both channels: windows=%d inapp=%d", windows.calls, inapp.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
