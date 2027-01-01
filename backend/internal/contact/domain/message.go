package domain

import (
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	MaxNameLength    = 120
	MaxSubjectLength = 200
	MinBodyLength    = 20
	MaxBodyLength    = 5000
	MinFillSeconds   = 3
)

type Status string

const (
	StatusUnread   Status = "unread"
	StatusRead     Status = "read"
	StatusArchived Status = "archived"
	StatusSpam     Status = "spam"
)

var statuses = []Status{StatusUnread, StatusRead, StatusArchived, StatusSpam}

func ParseStatus(raw string) (Status, error) {
	candidate := Status(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(statuses, candidate) {
		return "", kernel.ValidationError{
			Field:   "status",
			Code:    "unsupported",
			Message: "the status must be one of: unread, read, archived, spam",
		}
	}
	return candidate, nil
}

func (s Status) String() string { return string(s) }

type NotificationStatus string

const (
	NotificationPending NotificationStatus = "pending"
	NotificationSent    NotificationStatus = "sent"
	NotificationFailed  NotificationStatus = "failed"
	NotificationSkipped NotificationStatus = "skipped"
)

func (s NotificationStatus) String() string { return string(s) }

type Message struct {
	ID                 uuid.UUID
	Name               string
	Email              string
	Subject            string
	Body               string
	Locale             kernel.Locale
	Status             Status
	IPHash             []byte
	UserAgent          string
	Referer            string
	NotificationStatus NotificationStatus
	Attempts           int
	LastError          *string
	NextAttemptAt      *time.Time
	CreatedAt          time.Time
	ReadAt             *time.Time
	ArchivedAt         *time.Time
}

type Submission struct {
	Name          string
	Email         string
	Subject       string
	Body          string
	Locale        kernel.Locale
	Honeypot      string
	SecondsOnForm int
}

func (s Submission) Validate() error {
	var problems kernel.ValidationErrors

	name := strings.TrimSpace(s.Name)
	switch {
	case name == "":
		problems.Add("name", "required", "a name is required")
	case utf8.RuneCountInString(name) > MaxNameLength:
		problems.Add("name", "too_long", "the name is too long")
	}

	address := strings.TrimSpace(s.Email)
	if address == "" {
		problems.Add("email", "required", "an email address is required")
	} else if parsed, err := mail.ParseAddress(address); err != nil || parsed.Address != address {
		problems.Add("email", "invalid_format", "the email address is not valid")
	}

	if utf8.RuneCountInString(s.Subject) > MaxSubjectLength {
		problems.Add("subject", "too_long", "the subject is too long")
	}

	body := strings.TrimSpace(s.Body)
	switch {
	case body == "":
		problems.Add("message", "required", "a message is required")
	case utf8.RuneCountInString(body) < MinBodyLength:
		problems.Add("message", "too_short", "the message is too short to be useful")
	case utf8.RuneCountInString(body) > MaxBodyLength:
		problems.Add("message", "too_long", "the message is too long")
	}

	return problems.OrNil()
}

func (s Submission) LooksAutomated() (automated bool, reason string) {
	if strings.TrimSpace(s.Honeypot) != "" {
		return true, "honeypot"
	}
	if s.SecondsOnForm > 0 && s.SecondsOnForm < MinFillSeconds {
		return true, "submitted_too_fast"
	}
	if linkCount(s.Body) > 5 {
		return true, "excessive_links"
	}
	return false, ""
}

func linkCount(body string) int {
	lowered := strings.ToLower(body)
	return strings.Count(lowered, "http://") + strings.Count(lowered, "https://")
}

func (s Submission) Normalised() Submission {
	s.Name = strings.TrimSpace(s.Name)
	s.Email = strings.ToLower(strings.TrimSpace(s.Email))
	s.Subject = strings.TrimSpace(s.Subject)
	s.Body = strings.TrimSpace(s.Body)
	return s
}

func BackoffFor(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 30 * time.Minute
	default:
		return 2 * time.Hour
	}
}
