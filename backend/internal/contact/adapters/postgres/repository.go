package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/adapters/postgres/contactdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *contactdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: contactdb.New(pool)}
}

func (r *Repository) Create(ctx context.Context, message domain.Message) (domain.Message, error) {
	row, err := r.queries.CreateContactMessage(ctx, contactdb.CreateContactMessageParams{
		ID:                        message.ID,
		Name:                      message.Name,
		Email:                     message.Email,
		Subject:                   message.Subject,
		Body:                      message.Body,
		Locale:                    message.Locale.String(),
		Status:                    message.Status.String(),
		IpHash:                    message.IPHash,
		UserAgent:                 message.UserAgent,
		Referer:                   message.Referer,
		NotificationStatus:        message.NotificationStatus.String(),
		NotificationNextAttemptAt: message.NextAttemptAt,
	})
	if err != nil {
		return domain.Message{}, fmt.Errorf("insert contact message: %w", err)
	}
	return toMessage(row)
}

func (r *Repository) List(ctx context.Context, status, search *string, limit, offset int32) ([]domain.Message, int64, error) {
	rows, err := r.queries.ListContactMessages(ctx, contactdb.ListContactMessagesParams{
		Status:     status,
		Search:     search,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("select contact messages: %w", err)
	}

	total, err := r.queries.CountContactMessages(ctx, contactdb.CountContactMessagesParams{
		Status: status,
		Search: search,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count contact messages: %w", err)
	}

	messages := make([]domain.Message, 0, len(rows))
	for i := range rows {
		message, err := toMessage(rows[i])
		if err != nil {
			return nil, 0, err
		}
		messages = append(messages, message)
	}
	return messages, total, nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.Message, error) {
	row, err := r.queries.GetContactMessage(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Message{}, kernel.ErrNotFound
		}
		return domain.Message{}, fmt.Errorf("select contact message: %w", err)
	}
	return toMessage(row)
}

func (r *Repository) SetStatus(ctx context.Context, id uuid.UUID, status domain.Status) (domain.Message, error) {
	row, err := r.queries.SetContactMessageStatus(ctx, contactdb.SetContactMessageStatusParams{
		ID:     id,
		Status: status.String(),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Message{}, kernel.ErrNotFound
		}
		return domain.Message{}, fmt.Errorf("update contact message status: %w", err)
	}
	return toMessage(row)
}

func (r *Repository) CountUnread(ctx context.Context) (int64, error) {
	count, err := r.queries.CountUnreadContactMessages(ctx)
	if err != nil {
		return 0, fmt.Errorf("count unread contact messages: %w", err)
	}
	return count, nil
}

func (r *Repository) ClaimPending(ctx context.Context, batch int32) ([]domain.Message, error) {
	rows, err := r.queries.ClaimPendingNotifications(ctx, batch)
	if err != nil {
		return nil, fmt.Errorf("claim pending notifications: %w", err)
	}

	messages := make([]domain.Message, 0, len(rows))
	for i := range rows {
		message, err := toMessage(rows[i])
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}

func (r *Repository) MarkSent(ctx context.Context, id uuid.UUID) error {
	if err := r.queries.MarkNotificationSent(ctx, id); err != nil {
		return fmt.Errorf("mark notification sent: %w", err)
	}
	return nil
}

func (r *Repository) MarkFailed(ctx context.Context, id uuid.UUID, status domain.NotificationStatus, lastError string, next *time.Time) error {
	trimmed := lastError
	if len(trimmed) > 500 {
		trimmed = trimmed[:500]
	}

	err := r.queries.MarkNotificationFailed(ctx, contactdb.MarkNotificationFailedParams{
		ID:            id,
		Status:        status.String(),
		LastError:     &trimmed,
		NextAttemptAt: next,
	})
	if err != nil {
		return fmt.Errorf("mark notification failed: %w", err)
	}
	return nil
}

func toMessage(row contactdb.ContactMessage) (domain.Message, error) {
	locale, err := kernel.ParseLocale(row.Locale)
	if err != nil {
		return domain.Message{}, fmt.Errorf("contact message %s: %w", row.ID, err)
	}
	status, err := domain.ParseStatus(row.Status)
	if err != nil {
		return domain.Message{}, fmt.Errorf("contact message %s: %w", row.ID, err)
	}

	return domain.Message{
		ID:                 row.ID,
		Name:               row.Name,
		Email:              row.Email,
		Subject:            row.Subject,
		Body:               row.Body,
		Locale:             locale,
		Status:             status,
		IPHash:             row.IpHash,
		UserAgent:          row.UserAgent,
		Referer:            row.Referer,
		NotificationStatus: domain.NotificationStatus(row.NotificationStatus),
		Attempts:           int(row.NotificationAttempts),
		LastError:          row.NotificationLastError,
		NextAttemptAt:      row.NotificationNextAttemptAt,
		CreatedAt:          row.CreatedAt,
		ReadAt:             row.ReadAt,
		ArchivedAt:         row.ArchivedAt,
	}, nil
}
