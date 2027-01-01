package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/adapters/postgres/identitydb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
)

const uniqueViolation = "23505"

type Repository struct {
	pool    *pgxpool.Pool
	queries *identitydb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: identitydb.New(pool)}
}

func (r *Repository) ByEmail(ctx context.Context, email domain.Email) (domain.User, error) {
	row, err := r.queries.GetAdminUserByEmail(ctx, email.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, fmt.Errorf("select admin user by email: %w", err)
	}
	return toUser(row)
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	row, err := r.queries.GetAdminUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, fmt.Errorf("select admin user by id: %w", err)
	}
	return toUser(row)
}

func (r *Repository) Create(ctx context.Context, user domain.User) (domain.User, error) {
	row, err := r.queries.CreateAdminUser(ctx, identitydb.CreateAdminUserParams{
		ID:           user.ID,
		Email:        user.Email.String(),
		PasswordHash: user.PasswordHash,
		DisplayName:  user.DisplayName,
		Role:         user.Role.String(),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return domain.User{}, domain.ErrUserAlreadyExists
		}
		return domain.User{}, fmt.Errorf("insert admin user: %w", err)
	}
	return toUser(row)
}

func (r *Repository) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	err := r.queries.UpdateAdminUserPassword(ctx, identitydb.UpdateAdminUserPasswordParams{
		ID:           id,
		PasswordHash: passwordHash,
	})
	if err != nil {
		return fmt.Errorf("update admin user password: %w", err)
	}
	return nil
}

func (r *Repository) Count(ctx context.Context) (int64, error) {
	count, err := r.queries.CountAdminUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("count admin users: %w", err)
	}
	return count, nil
}

func (r *Repository) CreateAndRecordLogin(ctx context.Context, session domain.Session) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	if _, err := queries.CreateSession(ctx, identitydb.CreateSessionParams{
		ID:                session.ID,
		UserID:            session.UserID,
		TokenHash:         session.TokenHash,
		IpHash:            session.IPHash,
		UserAgent:         session.UserAgent,
		IdleExpiresAt:     session.IdleExpiresAt,
		AbsoluteExpiresAt: session.AbsoluteExpiresAt,
	}); err != nil {
		return fmt.Errorf("insert session: %w", err)
	}

	if err := queries.RecordAdminUserLogin(ctx, session.UserID); err != nil {
		return fmt.Errorf("record login timestamp: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit session transaction: %w", err)
	}
	return nil
}

func (r *Repository) ByTokenHash(ctx context.Context, tokenHash []byte) (domain.Session, domain.Principal, error) {
	row, err := r.queries.GetActiveSessionByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Session{}, domain.Principal{}, domain.ErrSessionNotFound
		}
		return domain.Session{}, domain.Principal{}, fmt.Errorf("select session by token hash: %w", err)
	}

	if !row.IsActive {
		return domain.Session{}, domain.Principal{}, domain.ErrAccountInactive
	}

	role, err := domain.ParseRole(row.Role)
	if err != nil {
		return domain.Session{}, domain.Principal{}, fmt.Errorf("session %s: %w", row.AdminSession.ID, err)
	}

	return toSession(row.AdminSession), domain.Principal{
		UserID:      row.AdminSession.UserID,
		SessionID:   row.AdminSession.ID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		Role:        role,
	}, nil
}

func (r *Repository) Touch(ctx context.Context, id uuid.UUID, idleExpiresAt time.Time) error {
	err := r.queries.TouchSession(ctx, identitydb.TouchSessionParams{
		ID:            id,
		IdleExpiresAt: idleExpiresAt,
	})
	if err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

func (r *Repository) Revoke(ctx context.Context, tokenHash []byte) error {
	if err := r.queries.RevokeSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (r *Repository) RevokeAllForUser(ctx context.Context, userID uuid.UUID) ([][]byte, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin revoke transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	sessions, err := queries.ListActiveSessionsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list active sessions: %w", err)
	}

	if err := queries.RevokeAllSessionsForUser(ctx, userID); err != nil {
		return nil, fmt.Errorf("revoke active sessions: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit revoke transaction: %w", err)
	}

	hashes := make([][]byte, 0, len(sessions))
	for i := range sessions {
		hashes = append(hashes, sessions[i].TokenHash)
	}
	return hashes, nil
}

func (r *Repository) DeleteExpired(ctx context.Context) (int64, error) {
	removed, err := r.queries.DeleteExpiredSessions(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return removed, nil
}

func (r *Repository) Append(ctx context.Context, entry app.AuditEntry) error {
	metadata := []byte("{}")
	if len(entry.Metadata) > 0 {
		encoded, err := json.Marshal(entry.Metadata)
		if err != nil {
			return fmt.Errorf("encode audit metadata: %w", err)
		}
		metadata = encoded
	}

	err := r.queries.AppendAuditLog(ctx, identitydb.AppendAuditLogParams{
		ID:          uuid.Must(uuid.NewV7()),
		ActorUserID: entry.ActorUserID,
		ActorEmail:  entry.ActorEmail,
		Action:      entry.Action,
		EntityType:  entry.EntityType,
		EntityID:    entry.EntityID,
		Metadata:    metadata,
		IpHash:      entry.IPHash,
	})
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func toUser(row identitydb.AdminUser) (domain.User, error) {
	email, err := domain.NewEmail(row.Email)
	if err != nil {
		return domain.User{}, fmt.Errorf("user %s has an unusable email: %w", row.ID, err)
	}

	role, err := domain.ParseRole(row.Role)
	if err != nil {
		return domain.User{}, fmt.Errorf("user %s: %w", row.ID, err)
	}

	return domain.User{
		ID:           row.ID,
		Email:        email,
		PasswordHash: row.PasswordHash,
		DisplayName:  row.DisplayName,
		Role:         role,
		IsActive:     row.IsActive,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
		LastLoginAt:  row.LastLoginAt,
	}, nil
}

func toSession(row identitydb.AdminSession) domain.Session {
	return domain.Session{
		ID:                row.ID,
		UserID:            row.UserID,
		TokenHash:         row.TokenHash,
		IPHash:            row.IpHash,
		UserAgent:         row.UserAgent,
		CreatedAt:         row.CreatedAt,
		LastSeenAt:        row.LastSeenAt,
		IdleExpiresAt:     row.IdleExpiresAt,
		AbsoluteExpiresAt: row.AbsoluteExpiresAt,
		RevokedAt:         row.RevokedAt,
	}
}
