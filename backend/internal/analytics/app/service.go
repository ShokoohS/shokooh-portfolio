package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	MaxPathLength   = 512
	DefaultTopPaths = 10
	MaxRangeDays    = 400
)

type Summary struct {
	From      time.Time      `json:"from"`
	To        time.Time      `json:"to"`
	Views     int64          `json:"views"`
	Visitors  int64          `json:"visitors"`
	TopPaths  []PathCount    `json:"top_paths"`
	ByDay     []DayCount     `json:"by_day"`
	Referrers []ReferrerStat `json:"referrers"`
}

type PathCount struct {
	Path     string `json:"path"`
	Locale   string `json:"locale"`
	Views    int64  `json:"views"`
	Visitors int64  `json:"visitors"`
}

type DayCount struct {
	Day      time.Time `json:"day"`
	Views    int64     `json:"views"`
	Visitors int64     `json:"visitors"`
}

type ReferrerStat struct {
	Category string `json:"category"`
	Views    int64  `json:"views"`
}

type Event struct {
	Path       string
	Locale     kernel.Locale
	EntityType *string
	EntitySlug *string
	Referrer   string
	UserAgent  string
	ClientIP   string
}

type Repository interface {
	Record(ctx context.Context, view PageView) error
	Summarise(ctx context.Context, from, to time.Time, topPaths int32) (Summary, error)
	RollUp(ctx context.Context, from, to time.Time) error
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

type PageView struct {
	Path             string
	Locale           string
	EntityType       *string
	EntitySlug       *string
	VisitorHash      []byte
	ReferrerHost     *string
	ReferrerCategory string
	DeviceClass      string
}

type Config struct {
	Enabled       bool
	Salt          []byte
	RetentionDays int
	PublicHost    string
}

type Service struct {
	repository Repository
	cfg        Config
	log        *slog.Logger
	now        func() time.Time
}

func NewService(repository Repository, cfg Config, log *slog.Logger) *Service {
	return &Service{repository: repository, cfg: cfg, log: log, now: time.Now}
}

func (s *Service) Enabled() bool { return s.cfg.Enabled }

func (s *Service) Record(ctx context.Context, event Event) error {
	if !s.cfg.Enabled {
		return nil
	}

	path := normalisePath(event.Path)
	if path == "" {
		return kernel.ValidationError{Field: "path", Code: "required", Message: "a path is required"}
	}

	device := classifyDevice(event.UserAgent)
	host, category := classifyReferrer(event.Referrer, s.cfg.PublicHost)

	view := PageView{
		Path:             path,
		Locale:           event.Locale.String(),
		EntityType:       event.EntityType,
		EntitySlug:       event.EntitySlug,
		VisitorHash:      s.visitorHash(event.ClientIP, event.UserAgent),
		ReferrerHost:     host,
		ReferrerCategory: category,
		DeviceClass:      device,
	}

	if err := s.repository.Record(ctx, view); err != nil {
		return fmt.Errorf("record page view: %w", err)
	}
	return nil
}

func (s *Service) visitorHash(clientIP, userAgent string) []byte {
	day := s.now().UTC().Format(time.DateOnly)

	daily := hmac.New(sha256.New, s.cfg.Salt)
	daily.Write([]byte(day))
	dailySalt := daily.Sum(nil)

	visitor := hmac.New(sha256.New, dailySalt)
	visitor.Write([]byte(clientIP))
	visitor.Write([]byte{0})
	visitor.Write([]byte(userAgent))

	return visitor.Sum(nil)[:16]
}

func (s *Service) Summarise(ctx context.Context, from, to time.Time, topPaths int) (Summary, error) {
	if to.Before(from) {
		return Summary{}, kernel.ValidationError{
			Field: "to", Code: "before_from", Message: "the end of the range must not precede its start",
		}
	}
	if to.Sub(from) > MaxRangeDays*24*time.Hour {
		return Summary{}, kernel.ValidationError{
			Field: "from", Code: "range_too_large", Message: "the range must be at most 400 days",
		}
	}
	if topPaths < 1 || topPaths > 100 {
		topPaths = DefaultTopPaths
	}

	summary, err := s.repository.Summarise(ctx, from, to, kernel.ToInt32(topPaths))
	if err != nil {
		return Summary{}, fmt.Errorf("summarise analytics: %w", err)
	}

	summary.From = from
	summary.To = to
	return summary, nil
}

func (s *Service) Maintain(ctx context.Context) error {
	if !s.cfg.Enabled {
		return nil
	}

	now := s.now().UTC()
	dayStart := now.Truncate(24 * time.Hour)

	if err := s.repository.RollUp(ctx, dayStart.Add(-24*time.Hour), dayStart); err != nil {
		return fmt.Errorf("roll up analytics: %w", err)
	}

	cutoff := now.AddDate(0, 0, -s.cfg.RetentionDays)
	removed, err := s.repository.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune analytics: %w", err)
	}

	if removed > 0 {
		s.log.Info("analytics retention applied",
			slog.Int64("rows_removed", removed),
			slog.Time("cutoff", cutoff))
	}
	return nil
}

func normalisePath(raw string) string {
	path := strings.TrimSpace(raw)
	if path == "" {
		return ""
	}
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > MaxPathLength {
		path = path[:MaxPathLength]
	}
	return path
}

func classifyDevice(userAgent string) string {
	lowered := strings.ToLower(userAgent)
	switch {
	case lowered == "":
		return "unknown"
	case containsAny(lowered, "bot", "crawler", "spider", "headless", "curl/", "wget/", "python-requests"):
		return "bot"
	case containsAny(lowered, "ipad", "tablet"):
		return "tablet"
	case containsAny(lowered, "mobi", "android", "iphone"):
		return "mobile"
	default:
		return "desktop"
	}
}

var searchHosts = []string{"google.", "bing.", "duckduckgo.", "yandex.", "baidu.", "ecosia.", "brave.com"}

var socialHosts = []string{"linkedin.", "twitter.", "x.com", "facebook.", "t.co", "reddit.", "news.ycombinator.com", "mastodon", "bsky."}

func classifyReferrer(referrer, publicHost string) (host *string, category string) {
	trimmed := strings.TrimSpace(referrer)
	if trimmed == "" {
		return nil, "direct"
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return nil, "other"
	}

	hostname := strings.ToLower(parsed.Hostname())

	switch {
	case publicHost != "" && strings.EqualFold(hostname, publicHost):
		return &hostname, "internal"
	case containsAny(hostname, searchHosts...):
		return &hostname, "search"
	case containsAny(hostname, socialHosts...):
		return &hostname, "social"
	default:
		return &hostname, "other"
	}
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}
