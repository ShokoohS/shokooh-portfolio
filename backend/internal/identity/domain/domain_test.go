package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEmailIsNormalised(t *testing.T) {
	email, err := NewEmail("  Owner@Example.COM  ")
	if err != nil {
		t.Fatalf("NewEmail failed: %v", err)
	}
	if email.String() != "owner@example.com" {
		t.Errorf("Email = %q, want \"owner@example.com\"", email.String())
	}
}

func TestEmailRejectsInvalidAddresses(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"whitespace only":  "   ",
		"no at sign":       "ownerexample.com",
		"no domain":        "owner@",
		"display name":     "Owner <owner@example.com>",
		"trailing comment": "owner@example.com (owner)",
		"too long":         strings.Repeat("a", 250) + "@example.com",
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewEmail(raw); err == nil {
				t.Errorf("NewEmail(%q) accepted an invalid address", raw)
			}
		})
	}
}

func TestPasswordPolicy(t *testing.T) {
	cases := map[string]struct {
		raw      string
		accepted bool
	}{
		"letters and digits":   {"correcthorse1234", true},
		"letters and symbols":  {"correct-horse-battery!", true},
		"too short":            {"Short1!", false},
		"letters only":         {"correcthorsebattery", false},
		"whitespace only":      {"                    ", false},
		"too long":             {strings.Repeat("a1", 200), false},
		"unicode with digits":  {"رمزعبوربسیارطولانی1234", true},
		"exactly twelve chars": {"abcdefghij12", true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewPassword(tc.raw)
			if tc.accepted && err != nil {
				t.Errorf("NewPassword rejected an acceptable password: %v", err)
			}
			if !tc.accepted && err == nil {
				t.Error("NewPassword accepted a password that violates the policy")
			}
		})
	}
}

func TestPasswordNeverPrintsItself(t *testing.T) {
	password, err := NewPassword("correcthorse1234")
	if err != nil {
		t.Fatalf("NewPassword failed: %v", err)
	}

	if strings.Contains(password.String(), "correcthorse") {
		t.Error("String() leaked the password")
	}
	if strings.Contains(password.GoString(), "correcthorse") {
		t.Error("GoString() leaked the password")
	}
	if password.Expose() != "correcthorse1234" {
		t.Error("Expose() did not return the password")
	}
}

func TestOwnerRoleGrantsEveryPermission(t *testing.T) {
	for _, permission := range []Permission{
		PermissionContentRead, PermissionContentWrite, PermissionContentPublish,
		PermissionMediaWrite, PermissionMessagesRead, PermissionMessagesWrite,
		PermissionSettingsWrite, PermissionAnalyticsRead, PermissionAuditRead,
		PermissionUsersManage,
	} {
		if !RoleOwner.Grants(permission) {
			t.Errorf("owner does not grant %q", permission)
		}
	}
}

func TestUnknownRoleGrantsNothing(t *testing.T) {
	if _, err := ParseRole("editor"); err == nil {
		t.Error("ParseRole accepted an unknown role")
	}
	if Role("editor").Grants(PermissionContentRead) {
		t.Error("an unknown role granted a permission")
	}
}

func TestPermissionsAreNotAliasedToTheRoleTable(t *testing.T) {
	permissions := RoleOwner.Permissions()
	if len(permissions) == 0 {
		t.Fatal("owner has no permissions")
	}
	permissions[0] = "mutated"

	if RoleOwner.Permissions()[0] == "mutated" {
		t.Error("Permissions() returned a slice aliasing the role table")
	}
}

func TestInactiveUserCannotSignIn(t *testing.T) {
	user := User{IsActive: false, Role: RoleOwner}

	if err := user.CanSignIn(); !errors.Is(err, ErrAccountInactive) {
		t.Errorf("CanSignIn error = %v, want ErrAccountInactive", err)
	}
	if user.Grants(PermissionContentRead) {
		t.Error("an inactive user was granted a permission")
	}
}

func TestNewUserRequiresNameAndHash(t *testing.T) {
	email, _ := NewEmail("owner@example.com")

	if _, err := NewUser(uuid.New(), email, "hash", "   ", RoleOwner); err == nil {
		t.Error("NewUser accepted a blank display name")
	}
	if _, err := NewUser(uuid.New(), email, "", "Owner", RoleOwner); err == nil {
		t.Error("NewUser accepted an empty password hash")
	}
	if _, err := NewUser(uuid.New(), email, "hash", strings.Repeat("a", 200), RoleOwner); err == nil {
		t.Error("NewUser accepted an over-long display name")
	}
}

func TestSessionIdleExpiryNeverExceedsTheAbsoluteCap(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	lifetime := SessionLifetime{Idle: 48 * time.Hour, Absolute: 24 * time.Hour}

	session := NewSession(uuid.New(), uuid.New(), nil, nil, "", lifetime, now)

	if session.IdleExpiresAt.After(session.AbsoluteExpiresAt) {
		t.Error("the idle expiry was set beyond the absolute expiry")
	}
}

func TestSessionActivity(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	lifetime := SessionLifetime{Idle: time.Hour, Absolute: 24 * time.Hour}
	session := NewSession(uuid.New(), uuid.New(), nil, nil, "", lifetime, now)

	if !session.IsActive(now.Add(30 * time.Minute)) {
		t.Error("a fresh session was reported inactive")
	}
	if session.IsActive(now.Add(2 * time.Hour)) {
		t.Error("a session past its idle window was reported active")
	}

	revokedAt := now.Add(time.Minute)
	session.RevokedAt = &revokedAt
	if session.IsActive(now.Add(2 * time.Minute)) {
		t.Error("a revoked session was reported active")
	}
}

func TestSessionExtensionIsClampedAndThrottled(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	lifetime := SessionLifetime{Idle: time.Hour, Absolute: 90 * time.Minute}
	session := NewSession(uuid.New(), uuid.New(), nil, nil, "", lifetime, now)

	extended := session.NextIdleExpiry(lifetime, now.Add(time.Hour))
	if extended.After(session.AbsoluteExpiresAt) {
		t.Error("extending the idle window crossed the absolute expiry")
	}

	if session.ShouldExtend(lifetime, now.Add(time.Minute)) {
		t.Error("a session was extended one minute after its last use; writes are not throttled")
	}
	if !session.ShouldExtend(lifetime, now.Add(30*time.Minute)) {
		t.Error("a session was not extended after half its idle window elapsed")
	}
}

func TestValidationErrorsAggregate(t *testing.T) {
	var problems ValidationErrors
	if problems.OrNil() != nil {
		t.Error("an empty ValidationErrors did not collapse to nil")
	}

	problems = append(problems,
		ValidationError{Field: "password", Code: "too_short", Message: "too short"},
		ValidationError{Field: "password", Code: "not_varied", Message: "not varied"},
	)

	err := problems.OrNil()
	if err == nil {
		t.Fatal("a non-empty ValidationErrors collapsed to nil")
	}
	if !strings.Contains(err.Error(), "too short") || !strings.Contains(err.Error(), "not varied") {
		t.Errorf("aggregated error %q does not mention every problem", err.Error())
	}
}
