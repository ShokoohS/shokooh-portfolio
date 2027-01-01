package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

const (
	ActionLoginSucceeded   = "identity.login.succeeded"
	ActionLoginFailed      = "identity.login.failed"
	ActionLoginRateLimited = "identity.login.rate_limited"
	ActionLogout           = "identity.logout"
	ActionPasswordChanged  = "identity.password.changed"
	ActionOwnerSeeded      = "identity.owner.seeded"

	sessionCacheTTL = 5 * time.Minute
)

var ErrRateLimited = errors.New("identity: too many attempts")

type Config struct {
	Lifetime        domain.SessionLifetime
	LoginPerMinute  int
	IPHashSecret    []byte
	SessionCacheTTL time.Duration
}

type Service struct {
	users    UserRepository
	sessions SessionRepository
	audit    AuditRepository
	cache    SessionCache
	hasher   *security.PasswordHasher
	limiter  *security.Limiter
	cfg      Config
	log      *slog.Logger
	now      func() time.Time
}

func NewService(
	users UserRepository,
	sessions SessionRepository,
	audit AuditRepository,
	cache SessionCache,
	hasher *security.PasswordHasher,
	limiter *security.Limiter,
	cfg Config,
	log *slog.Logger,
) *Service {
	if cfg.SessionCacheTTL == 0 {
		cfg.SessionCacheTTL = sessionCacheTTL
	}
	return &Service{
		users:    users,
		sessions: sessions,
		audit:    audit,
		cache:    cache,
		hasher:   hasher,
		limiter:  limiter,
		cfg:      cfg,
		log:      log,
		now:      time.Now,
	}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

type LoginCommand struct {
	Email     string
	Password  string
	ClientIP  string
	UserAgent string
}

type LoginResult struct {
	Token     string
	Principal domain.Principal
	ExpiresAt time.Time
}

func (s *Service) Login(ctx context.Context, cmd LoginCommand) (LoginResult, error) {
	rule := security.Rule{Limit: s.cfg.LoginPerMinute, Window: time.Minute}
	ipKey := "login:ip:" + cmd.ClientIP
	emailKey := "login:email:" + cmd.Email

	if decision := s.limiter.Allow(ctx, ipKey, rule); !decision.Allowed {
		s.record(ctx, AuditEntry{Action: ActionLoginRateLimited, IPHash: s.hashIP(cmd.ClientIP)})
		return LoginResult{}, ErrRateLimited
	}
	if decision := s.limiter.Allow(ctx, emailKey, rule); !decision.Allowed {
		s.record(ctx, AuditEntry{Action: ActionLoginRateLimited, IPHash: s.hashIP(cmd.ClientIP)})
		return LoginResult{}, ErrRateLimited
	}

	email, err := domain.NewEmail(cmd.Email)
	if err != nil {
		s.hasher.VerifyDummy()
		return LoginResult{}, domain.ErrInvalidCredentials
	}

	user, err := s.users.ByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			s.hasher.VerifyDummy()
			s.recordFailure(ctx, cmd, "unknown_email")
			return LoginResult{}, domain.ErrInvalidCredentials
		}
		return LoginResult{}, fmt.Errorf("look up user: %w", err)
	}

	verification, err := s.hasher.Verify(cmd.Password, user.PasswordHash)
	if err != nil {
		return LoginResult{}, fmt.Errorf("verify password: %w", err)
	}
	if !verification.Matches {
		s.recordFailure(ctx, cmd, "bad_password")
		return LoginResult{}, domain.ErrInvalidCredentials
	}

	if err := user.CanSignIn(); err != nil {
		s.recordFailure(ctx, cmd, "inactive_account")
		return LoginResult{}, domain.ErrInvalidCredentials
	}

	if verification.NeedsRehash {
		s.rehash(ctx, user, cmd.Password)
	}

	result, err := s.issueSession(ctx, user, cmd)
	if err != nil {
		return LoginResult{}, err
	}

	s.limiter.Reset(ctx, ipKey)
	s.limiter.Reset(ctx, emailKey)

	email0 := user.Email.String()
	s.record(ctx, AuditEntry{
		ActorUserID: &user.ID,
		ActorEmail:  &email0,
		Action:      ActionLoginSucceeded,
		IPHash:      s.hashIP(cmd.ClientIP),
	})

	return result, nil
}

func (s *Service) issueSession(ctx context.Context, user domain.User, cmd LoginCommand) (LoginResult, error) {
	token, err := security.NewToken()
	if err != nil {
		return LoginResult{}, fmt.Errorf("generate session token: %w", err)
	}

	session := domain.NewSession(
		uuid.Must(uuid.NewV7()),
		user.ID,
		security.HashToken(token),
		s.hashIP(cmd.ClientIP),
		truncate(cmd.UserAgent, 512),
		s.cfg.Lifetime,
		s.now(),
	)

	if err := s.sessions.CreateAndRecordLogin(ctx, session); err != nil {
		return LoginResult{}, fmt.Errorf("persist session: %w", err)
	}

	return LoginResult{
		Token: token,
		Principal: domain.Principal{
			UserID:      user.ID,
			SessionID:   session.ID,
			Email:       user.Email.String(),
			DisplayName: user.DisplayName,
			Role:        user.Role,
		},
		ExpiresAt: session.IdleExpiresAt,
	}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	if token == "" {
		return domain.Principal{}, domain.ErrSessionNotFound
	}
	tokenHash := security.HashToken(token)

	if principal, found := s.cache.Principal(ctx, tokenHash); found {
		return principal, nil
	}

	session, principal, err := s.sessions.ByTokenHash(ctx, tokenHash)
	if err != nil {
		return domain.Principal{}, err
	}

	now := s.now()
	if !session.IsActive(now) {
		return domain.Principal{}, domain.ErrSessionNotFound
	}

	if session.ShouldExtend(s.cfg.Lifetime, now) {
		next := session.NextIdleExpiry(s.cfg.Lifetime, now)
		if err := s.sessions.Touch(ctx, session.ID, next); err != nil {
			s.log.Warn("extending session failed",
				slog.String("session_id", session.ID.String()),
				slog.String("error", err.Error()))
		}
	}

	s.cache.Remember(ctx, tokenHash, principal, s.cacheTTL(session, now))
	return principal, nil
}

func (s *Service) cacheTTL(session domain.Session, now time.Time) time.Duration {
	remaining := session.AbsoluteExpiresAt.Sub(now)
	if remaining < s.cfg.SessionCacheTTL {
		return remaining
	}
	return s.cfg.SessionCacheTTL
}

func (s *Service) Logout(ctx context.Context, token string, principal domain.Principal) error {
	tokenHash := security.HashToken(token)

	if err := s.sessions.Revoke(ctx, tokenHash); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	s.cache.Forget(ctx, tokenHash)

	email := principal.Email
	s.record(ctx, AuditEntry{
		ActorUserID: &principal.UserID,
		ActorEmail:  &email,
		Action:      ActionLogout,
	})
	return nil
}

type ChangePasswordCommand struct {
	Current  string
	Next     string
	ClientIP string
}

func (s *Service) ChangePassword(ctx context.Context, principal domain.Principal, cmd ChangePasswordCommand) error {
	user, err := s.users.ByID(ctx, principal.UserID)
	if err != nil {
		return err
	}

	verification, err := s.hasher.Verify(cmd.Current, user.PasswordHash)
	if err != nil {
		return fmt.Errorf("verify current password: %w", err)
	}
	if !verification.Matches {
		return domain.ErrInvalidCredentials
	}

	if security.ConstantTimeEqualString(cmd.Current, cmd.Next) {
		return domain.ErrPasswordReused
	}

	password, err := domain.NewPassword(cmd.Next)
	if err != nil {
		return err
	}

	hash, err := s.hasher.Hash(password.Expose())
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}

	if err := s.users.UpdatePassword(ctx, user.ID, hash); err != nil {
		return fmt.Errorf("store new password: %w", err)
	}

	revoked, err := s.sessions.RevokeAllForUser(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("revoke sessions after password change: %w", err)
	}
	s.cache.Forget(ctx, revoked...)

	email := user.Email.String()
	s.record(ctx, AuditEntry{
		ActorUserID: &user.ID,
		ActorEmail:  &email,
		Action:      ActionPasswordChanged,
		IPHash:      s.hashIP(cmd.ClientIP),
	})
	return nil
}

type SeedOwnerCommand struct {
	Email       string
	Password    string
	DisplayName string
}

func (s *Service) SeedOwner(ctx context.Context, cmd SeedOwnerCommand) (domain.User, error) {
	count, err := s.users.Count(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return domain.User{}, domain.ErrUserAlreadyExists
	}

	email, err := domain.NewEmail(cmd.Email)
	if err != nil {
		return domain.User{}, err
	}

	password, err := domain.NewPassword(cmd.Password)
	if err != nil {
		return domain.User{}, err
	}

	hash, err := s.hasher.Hash(password.Expose())
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}

	user, err := domain.NewUser(uuid.Must(uuid.NewV7()), email, hash, cmd.DisplayName, domain.RoleOwner)
	if err != nil {
		return domain.User{}, err
	}

	created, err := s.users.Create(ctx, user)
	if err != nil {
		return domain.User{}, err
	}

	address := created.Email.String()
	s.record(ctx, AuditEntry{
		ActorUserID: &created.ID,
		ActorEmail:  &address,
		Action:      ActionOwnerSeeded,
	})
	return created, nil
}

func (s *Service) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	return s.sessions.DeleteExpired(ctx)
}

func (s *Service) rehash(ctx context.Context, user domain.User, plain string) {
	hash, err := s.hasher.Hash(plain)
	if err != nil {
		s.log.Warn("rehashing password failed", slog.String("error", err.Error()))
		return
	}
	if err := s.users.UpdatePassword(ctx, user.ID, hash); err != nil {
		s.log.Warn("storing rehashed password failed", slog.String("error", err.Error()))
		return
	}
	s.log.Info("password rehashed with current argon2 parameters",
		slog.String("user_id", user.ID.String()))
}

func (s *Service) recordFailure(ctx context.Context, cmd LoginCommand, reason string) {
	s.record(ctx, AuditEntry{
		Action:   ActionLoginFailed,
		Metadata: map[string]any{"reason": reason},
		IPHash:   s.hashIP(cmd.ClientIP),
	})
}

func (s *Service) record(ctx context.Context, entry AuditEntry) {
	if err := s.audit.Append(ctx, entry); err != nil {
		s.log.Error("appending audit entry failed",
			slog.String("action", entry.Action),
			slog.String("error", err.Error()))
	}
}

func (s *Service) hashIP(ip string) []byte {
	return security.HashIdentifier(ip, s.cfg.IPHashSecret)
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
