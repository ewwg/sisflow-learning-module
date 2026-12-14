// Пример использования модуля в воркере: сообщение собирается в очередь,
// воркер достаёт его и отправляет через MultiChannelService.
//
// ВАЖНО: если сообщение в очередь кладётся в JSON, все числовые поля метаданных
// приезжают в воркер как float64. Исправленный TelegramSender это учитывает
// (telegram.go, telegramIDFromMetadata). Если вы строите Message прямо в Go —
// кладите telegram_id как int64.
package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/sisflow/learning-module/notifications"

	_ "github.com/jackc/pgx/v5/stdlib" // драйвер PostgreSQL
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("pgx", "postgres://user:pass@localhost:5432/app?sslmode=disable")
	if err != nil {
		log.Fatalf("db open failed: %v", err)
	}
	defer db.Close()

	cfg := notifications.Config{
		Email: notifications.EmailConfig{
			Host:     "smtp.example.com",
			Port:     587,
			Username: "noreply@example.com",
			Password: "***",
			From:     "noreply@example.com",
		},
	}
	cfg.Telegram.Token = "123456:ABC-DEF"

	svc, err := notifications.InitService(ctx, cfg, db)
	if err != nil {
		log.Fatalf("notifications init failed: %v", err)
	}

	// Приоритет: push -> telegram -> email, последний шанс — in-app (в БД)
	msg := notifications.Message{
		UserID:   42,
		Title:    "Напоминание о встрече",
		Body:     "Встреча начнётся в 15:00, переговорка №3. Ссылка: <https://example.com/meet>",
		Channels: []notifications.Channel{notifications.ChannelPush, notifications.ChannelTelegram, notifications.ChannelEmail, notifications.ChannelInApp},
		Metadata: map[string]interface{}{
			"email":       "user@example.com",
			"telegram_id": int64(123456789),
			"push_token":  "fcm-device-token",
		},
	}

	if err := svc.Send(ctx, msg); err != nil {
		log.Printf("notify user %d failed: %v", msg.UserID, err)
	}
}
