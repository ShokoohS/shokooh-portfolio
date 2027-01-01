package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

var ErrNotConfigured = errors.New("email: no recipient is configured")

type Message struct {
	To      string
	Subject string
	Body    string
	ReplyTo string
}

type Sender interface {
	Send(ctx context.Context, message Message) error
	DefaultRecipient() string
	Enabled() bool
}

type SMTPSender struct {
	cfg config.Email
}

func NewSMTP(cfg config.Email) *SMTPSender {
	return &SMTPSender{cfg: cfg}
}

func (s *SMTPSender) Enabled() bool { return strings.TrimSpace(s.cfg.NotifyTo) != "" }

func (s *SMTPSender) DefaultRecipient() string { return s.cfg.NotifyTo }

func (s *SMTPSender) Send(ctx context.Context, message Message) error {
	if !s.Enabled() {
		return ErrNotConfigured
	}
	if message.To == "" {
		message.To = s.cfg.NotifyTo
	}

	address := net.JoinHostPort(s.cfg.Host, fmt.Sprint(s.cfg.Port))

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", address, err)
	}

	client, err := smtp.NewClient(connection, s.cfg.Host)
	if err != nil {
		_ = connection.Close()
		return fmt.Errorf("start smtp session: %w", err)
	}
	defer func() { _ = client.Close() }()

	if s.cfg.UseTLS {
		if err := client.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("start tls: %w", err)
		}
	}

	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("authenticate: %w", err)
		}
	}

	if err := client.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("set sender: %w", err)
	}
	if err := client.Rcpt(message.To); err != nil {
		return fmt.Errorf("set recipient: %w", err)
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("open message body: %w", err)
	}

	if _, err := writer.Write([]byte(s.compose(message))); err != nil {
		_ = writer.Close()
		return fmt.Errorf("write message: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("finish message: %w", err)
	}

	return client.Quit()
}

func (s *SMTPSender) compose(message Message) string {
	var builder strings.Builder

	builder.WriteString("From: " + s.cfg.From + "\r\n")
	builder.WriteString("To: " + message.To + "\r\n")
	if message.ReplyTo != "" {
		builder.WriteString("Reply-To: " + sanitiseHeader(message.ReplyTo) + "\r\n")
	}
	builder.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", sanitiseHeader(message.Subject)) + "\r\n")
	builder.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	builder.WriteString("MIME-Version: 1.0\r\n")
	builder.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	builder.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	builder.WriteString("Auto-Submitted: auto-generated\r\n")
	builder.WriteString("\r\n")
	builder.WriteString(strings.ReplaceAll(message.Body, "\r\n", "\n"))

	return builder.String()
}

func sanitiseHeader(value string) string {
	cleaned := strings.NewReplacer("\r", " ", "\n", " ", "\x00", "").Replace(value)
	if len(cleaned) > 300 {
		cleaned = cleaned[:300]
	}
	return strings.TrimSpace(cleaned)
}
