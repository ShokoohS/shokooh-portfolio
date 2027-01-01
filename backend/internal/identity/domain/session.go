package domain

import (
	"time"

	"github.com/google/uuid"
)

type SessionLifetime struct {
	Idle     time.Duration
	Absolute time.Duration
}

type Session struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	TokenHash         []byte
	IPHash            []byte
	UserAgent         string
	CreatedAt         time.Time
	LastSeenAt        time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
	RevokedAt         *time.Time
}

func NewSession(id, userID uuid.UUID, tokenHash, ipHash []byte, userAgent string, lifetime SessionLifetime, now time.Time) Session {
	absolute := now.Add(lifetime.Absolute)
	idle := now.Add(lifetime.Idle)
	if idle.After(absolute) {
		idle = absolute
	}

	return Session{
		ID:                id,
		UserID:            userID,
		TokenHash:         tokenHash,
		IPHash:            ipHash,
		UserAgent:         userAgent,
		CreatedAt:         now,
		LastSeenAt:        now,
		IdleExpiresAt:     idle,
		AbsoluteExpiresAt: absolute,
	}
}

func (s Session) IsActive(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.IdleExpiresAt) && now.Before(s.AbsoluteExpiresAt)
}

func (s Session) NextIdleExpiry(lifetime SessionLifetime, now time.Time) time.Time {
	extended := now.Add(lifetime.Idle)
	if extended.After(s.AbsoluteExpiresAt) {
		return s.AbsoluteExpiresAt
	}
	return extended
}

func (s Session) ShouldExtend(lifetime SessionLifetime, now time.Time) bool {
	elapsed := now.Sub(s.LastSeenAt)
	return elapsed >= lifetime.Idle/20
}

type Principal struct {
	UserID      uuid.UUID
	SessionID   uuid.UUID
	Email       string
	DisplayName string
	Role        Role
}

func (p Principal) Grants(permission Permission) bool {
	return p.Role.Grants(permission)
}
