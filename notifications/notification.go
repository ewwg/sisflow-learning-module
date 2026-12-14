package notifications

import "context"

// Типы каналов
type Channel string

const (
	ChannelEmail    Channel = "email"
	ChannelPush     Channel = "push"
	ChannelTelegram Channel = "telegram"
	ChannelInApp    Channel = "inapp"
	ChannelWindows  Channel = "windows"
)

// Сообщение для отправки
type Message struct {
	NotificationID int64 // populated by MultiChannelService when persistence is enabled
	UserID         int64
	UserKey        string // string identity used by the current SisFlow runtime
	Type           string
	SourceEventID  string
	Title          string
	Body           string
	Channels       []Channel // приоритет: первый успешный канал
	Metadata       map[string]interface{}
}

// Интерфейс отправителя
type Sender interface {
	Send(ctx context.Context, msg Message) error
	Channel() Channel
}

// Интерфейс сервиса уведомлений
type Service interface {
	Send(ctx context.Context, msg Message) error
}
