// Смоук-тест: прогоняет одно тестовое сообщение через каждый настроенный канал
// по отдельности и печатает результат по каждому. Позволяет быстро проверить,
// что конкретный канал реально доставляет, не разворачивая приложение.
//
// Канал включается заданием его переменных окружения (пустые — канал пропускается):
//
//	Email    SMTP_HOST SMTP_PORT(587) SMTP_USER SMTP_PASS MAIL_FROM MAIL_TO
//	Telegram TG_TOKEN TG_CHAT_ID
//	Push     FCM_CREDENTIALS (путь к service account JSON) FCM_TOKEN
//	In-App   DATABASE_URL (нужна таблица из schema.sql)
//	Windows  WINDOWS_TOAST=1 [WINDOWS_APP_ID=SisFlow] (только Windows, интерактивная сессия)
//
// Примеры:
//
//	# только email через локальный MailHog (письмо смотреть на http://localhost:8025)
//	SMTP_HOST=localhost SMTP_PORT=1025 MAIL_TO=me@example.com go run ./cmd/smoketest
//
//	# telegram (токен от @BotFather, chat_id от @userinfobot)
//	TG_TOKEN=123456:ABC TG_CHAT_ID=42 go run ./cmd/smoketest
//
//	# push (service account JSON тестового проекта Firebase + токен устройства)
//	FCM_CREDENTIALS=./firebase-sa.json FCM_TOKEN=<device-token> go run ./cmd/smoketest
//
//	# in-app (нужна таблица из schema.sql)
//	DATABASE_URL=postgres://postgres:test@localhost:5432/postgres?sslmode=disable go run ./cmd/smoketest
//
//	# Windows Toast (запускать из обычной пользовательской сессии Windows)
//	$env:WINDOWS_TOAST="1"; go run ./cmd/smoketest
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // драйвер PostgreSQL
	"github.com/sisflow/learning-module/notifications"
)

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	svc := notifications.NewService()
	var channels []notifications.Channel

	// Email
	if host := os.Getenv("SMTP_HOST"); host != "" {
		svc.Register(notifications.NewEmailSender(notifications.EmailConfig{
			Host:     host,
			Port:     envInt("SMTP_PORT", 587),
			Username: os.Getenv("SMTP_USER"),
			Password: os.Getenv("SMTP_PASS"),
			From:     os.Getenv("MAIL_FROM"),
		}))
		channels = append(channels, notifications.ChannelEmail)
	}

	// Telegram
	if tok, chat := os.Getenv("TG_TOKEN"), os.Getenv("TG_CHAT_ID"); tok != "" && chat != "" {
		tg, err := notifications.NewTelegramSender(tok)
		if err != nil {
			fmt.Printf("❌ telegram: init failed: %v\n", err)
			os.Exit(1)
		}
		svc.Register(tg)
		channels = append(channels, notifications.ChannelTelegram)
	}

	// Push (FCM)
	if cred := os.Getenv("FCM_CREDENTIALS"); cred != "" {
		p, err := notifications.NewPushSender(ctx, cred)
		if err != nil {
			fmt.Printf("❌ push: init failed: %v\n", err)
			os.Exit(1)
		}
		svc.Register(p)
		channels = append(channels, notifications.ChannelPush)
	}

	// Windows Toast (requires the Windows sender registered by InitService support).
	if os.Getenv("WINDOWS_TOAST") == "1" {
		appID := os.Getenv("WINDOWS_APP_ID")
		svc.Register(notifications.NewWindowsSender(appID, ""))
		channels = append(channels, notifications.ChannelWindows)
	}

	// In-App
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			fmt.Printf("❌ inapp: db open failed: %v\n", err)
			os.Exit(1)
		}
		defer db.Close()
		svc.Register(notifications.NewInAppSender(db))
		channels = append(channels, notifications.ChannelInApp)
	}

	if len(channels) == 0 {
		fmt.Println("не задан ни один канал; см. шапку файла: SMTP_HOST / TG_TOKEN / FCM_CREDENTIALS / DATABASE_URL / WINDOWS_TOAST")
		os.Exit(1)
	}

	// Метаданные под каждый включённый канал
	metadata := map[string]interface{}{}
	if v := os.Getenv("MAIL_TO"); v != "" {
		metadata["email"] = v
	}
	if v := os.Getenv("TG_CHAT_ID"); v != "" {
		n, _ := strconv.ParseInt(v, 10, 64)
		metadata["telegram_id"] = n
	}
	if v := os.Getenv("FCM_TOKEN"); v != "" {
		metadata["push_token"] = v
	}

	base := notifications.Message{
		UserID:   0, // смоук: user_id не важен
		Title:    "Смоук-тест уведомлений",
		Body:     "Если вы видите это сообщение — канал доставляет. Время: " + time.Now().UTC().Format(time.RFC3339),
		Metadata: metadata,
	}

	delivered := 0
	for _, ch := range channels {
		msg := base
		msg.Channels = []notifications.Channel{ch} // один канал за раз — виден результат каждого

		if err := svc.Send(ctx, msg); err != nil {
			fmt.Printf("❌ %-8s %v\n", ch, err)
			continue
		}
		fmt.Printf("✅ %-8s доставлено\n", ch)
		delivered++
	}

	if delivered == 0 {
		fmt.Println("ни один канал не доставил")
		os.Exit(1)
	}
}
