package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	cacheKey   = "public:settings"
	cacheTTL   = 30 * time.Minute
	maxValue   = 4096
	maxSetting = 64
)

type Setting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type Repository interface {
	List(ctx context.Context) ([]Setting, error)
	Upsert(ctx context.Context, key string, value []byte, actor *uuid.UUID) error
	Delete(ctx context.Context, key string) error
}

type Cache interface {
	GetJSON(ctx context.Context, key string, target any) bool
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration)
	InvalidatePrefix(ctx context.Context, prefix string)
}

type Service struct {
	repository Repository
	cache      Cache
	log        *slog.Logger
}

func NewService(repository Repository, cache Cache, log *slog.Logger) *Service {
	return &Service{repository: repository, cache: cache, log: log}
}

var publicKeys = []string{
	"site.title",
	"site.description",
	"site.contact_email",
	"site.social_links",
	"site.footer",
	"seo.default_title",
	"seo.default_description",
	"seo.open_graph_image",
	"features.blog_enabled",
	"features.contact_enabled",
	"features.analytics_enabled",
	"locale.default",
}

var privateKeys = []string{
	"analytics.retention_days",
	"notifications.recipient",
}

func PublicKeys() []string { return slices.Clone(publicKeys) }

func isKnownKey(key string) bool {
	return slices.Contains(publicKeys, key) || slices.Contains(privateKeys, key)
}

func isPublicKey(key string) bool { return slices.Contains(publicKeys, key) }

func (s *Service) Public(ctx context.Context) (map[string]json.RawMessage, error) {
	var cached map[string]json.RawMessage
	if s.cache.GetJSON(ctx, cacheKey, &cached) {
		return cached, nil
	}

	settings, err := s.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}

	public := make(map[string]json.RawMessage, len(settings))
	for i := range settings {
		if isPublicKey(settings[i].Key) {
			public[settings[i].Key] = settings[i].Value
		}
	}

	s.cache.SetJSON(ctx, cacheKey, public, cacheTTL)
	return public, nil
}

func (s *Service) All(ctx context.Context) ([]Setting, error) {
	return s.repository.List(ctx)
}

func (s *Service) Replace(ctx context.Context, values map[string]json.RawMessage, actor *uuid.UUID) error {
	if len(values) > maxSetting {
		var problems kernel.ValidationErrors
		problems.Add("settings", "too_many", "too many settings in one request")
		return problems
	}

	var problems kernel.ValidationErrors

	for key, value := range values {
		if !isKnownKey(key) {
			problems.Add(key, "unknown_key", "that setting is not recognised")
			continue
		}
		if len(value) > maxValue {
			problems.Add(key, "too_large", "the value is too large")
			continue
		}
		if !json.Valid(value) {
			problems.Add(key, "invalid_json", "the value is not valid JSON")
			continue
		}
		if err := validateKnownValue(key, value); err != nil {
			problems = append(problems, *err)
		}
	}

	if err := problems.OrNil(); err != nil {
		return err
	}

	for key, value := range values {
		if err := s.repository.Upsert(ctx, key, value, actor); err != nil {
			return fmt.Errorf("store setting %q: %w", key, err)
		}
	}

	s.cache.InvalidatePrefix(ctx, cacheKey)
	return nil
}

func validateKnownValue(key string, value json.RawMessage) *kernel.ValidationError {
	switch key {
	case "site.contact_email", "notifications.recipient":
		var address string
		if err := json.Unmarshal(value, &address); err != nil {
			return &kernel.ValidationError{Field: key, Code: "not_a_string", Message: "the value must be a string"}
		}
		if address != "" && !strings.Contains(address, "@") {
			return &kernel.ValidationError{Field: key, Code: "invalid_email", Message: "the value must be an email address"}
		}
	case "site.social_links":
		var links map[string]string
		if err := json.Unmarshal(value, &links); err != nil {
			return &kernel.ValidationError{Field: key, Code: "not_an_object", Message: "the value must be an object of name to URL"}
		}
		for name, raw := range links {
			parsed, err := url.Parse(raw)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
				return &kernel.ValidationError{
					Field:   key + "." + name,
					Code:    "invalid_url",
					Message: "social links must be http or https URLs",
				}
			}
		}
	case "features.blog_enabled", "features.contact_enabled", "features.analytics_enabled":
		var flag bool
		if err := json.Unmarshal(value, &flag); err != nil {
			return &kernel.ValidationError{Field: key, Code: "not_a_boolean", Message: "the value must be true or false"}
		}
	case "analytics.retention_days":
		var days int
		if err := json.Unmarshal(value, &days); err != nil || days < 1 || days > 3650 {
			return &kernel.ValidationError{Field: key, Code: "out_of_range", Message: "retention must be between 1 and 3650 days"}
		}
	case "locale.default":
		var locale string
		if err := json.Unmarshal(value, &locale); err != nil {
			return &kernel.ValidationError{Field: key, Code: "not_a_string", Message: "the value must be a string"}
		}
		if _, err := kernel.ParseLocale(locale); err != nil {
			return &kernel.ValidationError{Field: key, Code: "unsupported_locale", Message: "the locale must be one of: en, fa"}
		}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, key string) error {
	if err := s.repository.Delete(ctx, key); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cacheKey)
	return nil
}
