package notifications

import (
	"context"
	"crypto/tls"
	"fmt"
	"html"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

type EmailSender struct {
	host     string
	port     int
	username string
	password string
	from     string
}

type EmailConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

func NewEmailSender(cfg EmailConfig) *EmailSender {
	return &EmailSender{
		host:     cfg.Host,
		port:     cfg.Port,
		username: cfg.Username,
		password: cfg.Password,
		from:     cfg.From,
	}
}

func (e *EmailSender) Channel() Channel {
	return ChannelEmail
}

// sanitizeHeaderValue убирает перевод строк, чтобы значение заголовка
// (Subject, From, To) нельзя было использовать для header injection.
func sanitizeHeaderValue(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func (e *EmailSender) Send(ctx context.Context, msg Message) error {
	// Получаем email пользователя (должен быть в метаданных)
	email, ok := msg.Metadata["email"].(string)
	if !ok || email == "" {
		return fmt.Errorf("email not found in metadata")
	}

	addr := fmt.Sprintf("%s:%d", e.host, e.port)
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("email host parse failed: %w", err)
	}

	// Dial с учётом ctx: соединение не может «зависнуть» вне таймаута
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("email connect failed: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("email client init failed: %w", err)
	}
	defer c.Close()

	// Используем STARTTLS, если сервер его объявляет. При наличии учётных
	// данных запрещаем отправку AUTH по открытому соединению.
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("email STARTTLS failed: %w", err)
		}
	} else if e.username != "" || e.password != "" {
		return fmt.Errorf("email server does not support STARTTLS; refusing to send credentials")
	}

	// Auth только если задана учётка: локальные релеи вроде MailHog
	// работают без аутентификации
	if e.username != "" {
		auth := smtp.PlainAuth("", e.username, e.password, host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("email auth failed: %w", err)
		}
	}

	if err := c.Mail(e.from); err != nil {
		return fmt.Errorf("mail from failed: %w", err)
	}
	if err := c.Rcpt(email); err != nil {
		return fmt.Errorf("rcpt to failed: %w", err)
	}

	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("data init failed: %w", err)
	}

	// Subject кодируем по RFC 2047: заголовки письма — только ASCII
	subject := mime.QEncoding.Encode("utf-8", sanitizeHeaderValue(msg.Title))
	date := time.Now().Format(time.RFC1123Z)

	headers := []string{
		"From: " + sanitizeHeaderValue(e.from),
		"To: " + sanitizeHeaderValue(email),
		"Subject: " + subject,
		"Date: " + date,
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=UTF-8",
	}

	body := fmt.Sprintf(`
        <html>
        <body>
            <h2>%s</h2>
            <p>%s</p>
        </body>
        </html>
   `, html.EscapeString(sanitizeHeaderValue(msg.Title)), html.EscapeString(msg.Body))

	if _, err := w.Write([]byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body)); err != nil {
		w.Close()
		return fmt.Errorf("email write failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("email send failed: %w", err)
	}

	if err := c.Quit(); err != nil {
		return fmt.Errorf("email quit failed: %w", err)
	}

	return nil
}
