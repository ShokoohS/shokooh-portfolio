package kernel

import (
	"slices"
	"strings"
	"time"
)

type PublicationStatus string

const (
	StatusDraft     PublicationStatus = "draft"
	StatusPublished PublicationStatus = "published"
	StatusArchived  PublicationStatus = "archived"
)

var publicationStatuses = []PublicationStatus{StatusDraft, StatusPublished, StatusArchived}

func ParsePublicationStatus(raw string) (PublicationStatus, error) {
	candidate := PublicationStatus(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(publicationStatuses, candidate) {
		return "", ValidationError{
			Field:   "status",
			Code:    "unsupported",
			Message: "the status must be one of: draft, published, archived",
		}
	}
	return candidate, nil
}

func (s PublicationStatus) String() string { return string(s) }

func (s PublicationStatus) IsPublic() bool { return s == StatusPublished }

func PublishedAtFor(status PublicationStatus, existing *time.Time, now time.Time) *time.Time {
	if !status.IsPublic() {
		return existing
	}
	if existing != nil {
		return existing
	}
	stamped := now
	return &stamped
}

type DateRange struct {
	Start *time.Time
	End   *time.Time
}

func NewDateRange(start, end *time.Time) (DateRange, error) {
	if start != nil && end != nil && end.Before(*start) {
		return DateRange{}, ValidationError{
			Field:   "ended_on",
			Code:    "before_start",
			Message: "the end date must not precede the start date",
		}
	}
	return DateRange{Start: start, End: end}, nil
}

func (r DateRange) IsOngoing() bool { return r.Start != nil && r.End == nil }
