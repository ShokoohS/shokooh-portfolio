package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
)

type UserRepository interface {
	ByEmail(ctx context.Context, email domain.Email) (domain.User, error)
	ByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	Create(ctx context.Context, user domain.User) (domain.User, error)
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
	Count(ctx context.Context) (int64, error)
}

type SessionRepository interface {
	CreateAndRecordLogin(ctx context.Context, session domain.Session) error
	ByTokenHash(ctx context.Context, tokenHash []byte) (domain.Session, domain.Principal, error)
	Touch(ctx context.Context, id uuid.UUID, idleExpiresAt time.Time) error
	Revoke(ctx context.Context, tokenHash []byte) error
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) ([][]byte, error)
	DeleteExpired(ctx context.Context) (int64, error)
}

type AuditEntry struct {
	ActorUserID *uuid.UUID
	ActorEmail  *string
	Action      string
	EntityType  *string
	EntityID    *uuid.UUID
	Metadata    map[string]any
	IPHash      []byte
}

type AuditRepository interface {
	Append(ctx context.Context, entry AuditEntry) error
}

type SessionCache interface {
	Principal(ctx context.Context, tokenHash []byte) (domain.Principal, bool)
	Remember(ctx context.Context, tokenHash []byte, principal domain.Principal, ttl time.Duration)
	Forget(ctx context.Context, tokenHashes ...[]byte)
}
