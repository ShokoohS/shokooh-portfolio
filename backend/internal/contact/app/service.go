package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/email"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

const (
	MaxAttempts    = 5
	DeliveryBatch  = 20
	DefaultPerPage = 20
	MaxPerPage     = 100
)

var ErrRateLimited = errors.New("contact: too many submissions")

type MessageView struct {
	ID                 uuid.UUID  `json:"id"`
	Name               string     `json:"name"`
	Email              string     `json:"email"`
	Subject            string     `json:"subject"`
	Body               string     `json:"body"`
	Locale             string     `json:"locale"`
	Status             string     `json:"status"`
	UserAgent          string     `json:"user_agent,omitempty"`
	Referer            string     `json:"referer,omitempty"`
	NotificationStatus string     `json:"notification_status"`
	Attempts           int        `json:"notification_attempts"`
	LastError          *string    `json:"notification_last_error,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	ReadAt             *time.Time `json:"read_at,omitempty"`
}

type Repository interface {
	Create(ctx context.Context, message domain.Message) (domain.Message, error)
	List(ctx context.Context, status, search *string, limit, offset int32) ([]domain.Message, int64, error)
	ByID(ctx context.Context, id uuid.UUID) (domain.Message, error)
	SetStatus(ctx context.Context, id uuid.UUID, status domain.Status) (domain.Message, error)
	CountUnread(ctx context.Context) (int64, error)
	ClaimPending(ctx context.Context, batch int32) ([]domain.Message, error)
	MarkSent(ctx context.Context, id uuid.UUID) error
	MarkFailed(ctx context.Context, id uuid.UUID, status domain.NotificationStatus, lastError string, next *time.Time) error
}

type Config struct {
	PerHour      int
	IPHashSecret []byte
}

type Service struct {
	repository Repository
	sender     email.Sender
	limiter    *security.Limiter
	cfg        Config
	log        *slog.Logger
	now        func() time.Time
}

func NewService(repository Repository, sender email.Sender, limiter *security.Limiter, cfg Config, log *slog.Logger) *Service {
	return &Service{
		repository: repository,
		sender:     sender,
		limiter:    limiter,
		cfg:        cfg,
		log:        log,
		now:        time.Now,
	}
}

type SubmitCommand struct {
	Submission domain.Submission
	ClientIP   string
	UserAgent  string
	Referer    string
}

func (s *Service) Submit(ctx context.Context, cmd SubmitCommand) (MessageView, error) {
	decision := s.limiter.Allow(ctx, "contact:ip:"+cmd.ClientIP,
		security.Rule{Limit: s.cfg.PerHour, Window: time.Hour})
	if !decision.Allowed {
		return MessageView{}, ErrRateLimited
	}

	submission := cmd.Submission.Normalised()
	if err := submission.Validate(); err != nil {
		return MessageView{}, err
	}

	status := domain.StatusUnread
	notification := domain.NotificationPending

	if automated, reason := submission.LooksAutomated(); automated {
		status = domain.StatusSpam
		notification = domain.NotificationSkipped
		s.log.Info("contact submission classified as automated",
			slog.String("reason", reason))
	}

	if !s.sender.Enabled() && notification == domain.NotificationPending {
		notification = domain.NotificationSkipped
	}

	var nextAttempt *time.Time
	if notification == domain.NotificationPending {
		moment := s.now()
		nextAttempt = &moment
	}

	message := domain.Message{
		ID:                 uuid.Must(uuid.NewV7()),
		Name:               submission.Name,
		Email:              submission.Email,
		Subject:            submission.Subject,
		Body:               submission.Body,
		Locale:             submission.Locale,
		Status:             status,
		IPHash:             security.HashIdentifier(cmd.ClientIP, s.cfg.IPHashSecret),
		UserAgent:          truncate(cmd.UserAgent, 512),
		Referer:            truncate(cmd.Referer, 512),
		NotificationStatus: notification,
		NextAttemptAt:      nextAttempt,
	}

	stored, err := s.repository.Create(ctx, message)
	if err != nil {
		return MessageView{}, fmt.Errorf("store contact message: %w", err)
	}

	return toView(stored), nil
}

func (s *Service) List(ctx context.Context, status, search *string, page, perPage int) ([]MessageView, int64, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > MaxPerPage {
		perPage = DefaultPerPage
	}

	messages, total, err := s.repository.List(ctx, status, search,
		kernel.ToInt32(perPage), kernel.ToInt32((page-1)*perPage))
	if err != nil {
		return nil, 0, fmt.Errorf("list contact messages: %w", err)
	}

	views := make([]MessageView, 0, len(messages))
	for i := range messages {
		views = append(views, toView(messages[i]))
	}
	return views, total, nil
}

func (s *Service) ByID(ctx context.Context, id uuid.UUID) (MessageView, error) {
	message, err := s.repository.ByID(ctx, id)
	if err != nil {
		return MessageView{}, err
	}
	return toView(message), nil
}

func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, status domain.Status) (MessageView, error) {
	message, err := s.repository.SetStatus(ctx, id, status)
	if err != nil {
		return MessageView{}, err
	}
	return toView(message), nil
}

func (s *Service) CountUnread(ctx context.Context) (int64, error) {
	return s.repository.CountUnread(ctx)
}

func (s *Service) DeliverPending(ctx context.Context) (sent int, err error) {
	if !s.sender.Enabled() {
		return 0, nil
	}

	claimed, err := s.repository.ClaimPending(ctx, DeliveryBatch)
	if err != nil {
		return 0, fmt.Errorf("claim pending notifications: %w", err)
	}

	for i := range claimed {
		message := &claimed[i]

		sendErr := s.sender.Send(ctx, email.Message{
			Subject: notificationSubject(message),
			Body:    notificationBody(message),
			ReplyTo: message.Email,
		})

		if sendErr == nil {
			if err := s.repository.MarkSent(ctx, message.ID); err != nil {
				s.log.Error("marking a notification as sent failed",
					slog.String("message_id", message.ID.String()),
					slog.String("error", err.Error()))
				continue
			}
			sent++
			continue
		}

		s.recordFailure(ctx, message, sendErr)
	}

	return sent, nil
}

func (s *Service) recordFailure(ctx context.Context, message *domain.Message, sendErr error) {
	status := domain.NotificationPending
	var next *time.Time

	if message.Attempts >= MaxAttempts {
		status = domain.NotificationFailed
		s.log.Error("giving up on a contact notification after repeated failures",
			slog.String("message_id", message.ID.String()),
			slog.Int("attempts", message.Attempts),
			slog.String("error", sendErr.Error()))
	} else {
		retryAt := s.now().Add(domain.BackoffFor(message.Attempts))
		next = &retryAt
		s.log.Warn("contact notification failed; will retry",
			slog.String("message_id", message.ID.String()),
			slog.Int("attempt", message.Attempts),
			slog.Time("retry_at", retryAt))
	}

	if err := s.repository.MarkFailed(ctx, message.ID, status, sendErr.Error(), next); err != nil {
		s.log.Error("recording a notification failure failed",
			slog.String("message_id", message.ID.String()),
			slog.String("error", err.Error()))
	}
}

func notificationSubject(message *domain.Message) string {
	if message.Subject != "" {
		return "Portfolio contact: " + message.Subject
	}
	return "Portfolio contact from " + message.Name
}

func notificationBody(message *domain.Message) string {
	var builder strings.Builder

	builder.WriteString("A new message arrived through the portfolio contact form.\n\n")
	builder.WriteString("From:    " + message.Name + " <" + message.Email + ">\n")
	builder.WriteString("Locale:  " + message.Locale.String() + "\n")
	builder.WriteString("Received: " + message.CreatedAt.UTC().Format(time.RFC1123) + "\n")
	if message.Subject != "" {
		builder.WriteString("Subject: " + message.Subject + "\n")
	}
	builder.WriteString("\n---\n\n")
	builder.WriteString(message.Body)
	builder.WriteString("\n\n---\nReply directly to this email to answer the sender.\n")

	return builder.String()
}

func toView(message domain.Message) MessageView {
	return MessageView{
		ID:                 message.ID,
		Name:               message.Name,
		Email:              message.Email,
		Subject:            message.Subject,
		Body:               message.Body,
		Locale:             message.Locale.String(),
		Status:             message.Status.String(),
		UserAgent:          message.UserAgent,
		Referer:            message.Referer,
		NotificationStatus: message.NotificationStatus.String(),
		Attempts:           message.Attempts,
		LastError:          message.LastError,
		CreatedAt:          message.CreatedAt,
		ReadAt:             message.ReadAt,
	}
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
