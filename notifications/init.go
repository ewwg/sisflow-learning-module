package notifications

import (
	"context"
	"database/sql"
)

type Config struct {
	Windows struct {
		Enabled bool   `json:"enabled"`
		AppID   string `json:"app_id"`
		BaseURL string `json:"base_url"`
	} `json:"windows"`
	Email    EmailConfig `json:"email"`
	Telegram struct {
		Token  string              `json:"token"`
		ChatID int64               `json:"chat_id"`
		Proxy  TelegramProxyConfig `json:"proxy"`
	} `json:"telegram"`
	Push struct {
		CredentialsPath string `json:"credentials_path"`
	} `json:"push"`
	Policy PolicyConfig `json:"policy"`
}

func InitService(ctx context.Context, cfg Config, db *sql.DB) (*MultiChannelService, error) {
	svc := NewService()
	svc.SetStore(db)
	if err := svc.SetPolicy(cfg.Policy); err != nil {
		return nil, err
	}

	// Email
	if cfg.Email.Host != "" {
		svc.Register(NewEmailSender(cfg.Email))
	}

	// Telegram
	if cfg.Telegram.Token != "" {
		tgSender, err := NewTelegramSenderWithConfig(cfg.Telegram.Token, cfg.Telegram.ChatID, cfg.Telegram.Proxy)
		if err != nil {
			return nil, err
		}
		svc.Register(tgSender)
	}

	// Push
	if cfg.Push.CredentialsPath != "" {
		pushSender, err := NewPushSender(ctx, cfg.Push.CredentialsPath)
		if err != nil {
			return nil, err
		}
		svc.Register(pushSender)
	}

	// Windows Toast is available only in an interactive Windows user session.
	if cfg.Windows.Enabled {
		svc.Register(NewWindowsSender(cfg.Windows.AppID, cfg.Windows.BaseURL))
	}

	// In-App requires PostgreSQL storage.
	if db != nil {
		svc.Register(NewInAppSender(db))
	}
	return svc, nil
}
