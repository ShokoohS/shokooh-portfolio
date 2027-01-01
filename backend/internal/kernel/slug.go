package kernel

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxSlugLength  = 160
	zeroWidthJoin  = '‌'
	slugSeparator  = '-'
	arabicYeh      = 'ي'
	persianYeh     = 'ی'
	arabicKaf      = 'ك'
	persianKaf     = 'ک'
	arabicIndicOne = '٠'
	persianOne     = '۰'
)

type Slug struct {
	value string
}

func NewSlug(raw string) (Slug, error) {
	candidate := normaliseSlug(raw)

	if candidate == "" {
		return Slug{}, ValidationError{Field: "slug", Code: "required", Message: "a slug is required"}
	}
	if utf8.RuneCountInString(candidate) > MaxSlugLength {
		return Slug{}, ValidationError{Field: "slug", Code: "too_long", Message: "the slug is too long"}
	}

	if err := validateSlugShape(candidate); err != nil {
		return Slug{}, err
	}

	return Slug{value: candidate}, nil
}

func normaliseSlug(raw string) string {
	var builder strings.Builder
	builder.Grow(len(raw))

	for _, r := range strings.TrimSpace(raw) {
		switch r {
		case arabicYeh:
			builder.WriteRune(persianYeh)
		case arabicKaf:
			builder.WriteRune(persianKaf)
		default:
			builder.WriteRune(unicode.ToLower(foldDigit(r)))
		}
	}

	return strings.Trim(builder.String(), string(slugSeparator))
}

func foldDigit(r rune) rune {
	switch {
	case r >= arabicIndicOne && r <= arabicIndicOne+9:
		return '0' + (r - arabicIndicOne)
	case r >= persianOne && r <= persianOne+9:
		return '0' + (r - persianOne)
	default:
		return r
	}
}

func validateSlugShape(candidate string) error {
	invalid := ValidationError{
		Field: "slug",
		Code:  "invalid_format",
		Message: "the slug may contain letters, digits and single hyphens; " +
			"spaces, punctuation and URL separators are not allowed",
	}

	previousWasSeparator := false
	for index, r := range candidate {
		switch {
		case r == slugSeparator:
			if previousWasSeparator {
				return invalid
			}
			previousWasSeparator = true
		case r == zeroWidthJoin:
			if index == 0 || previousWasSeparator {
				return invalid
			}
			previousWasSeparator = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			previousWasSeparator = false
		default:
			return invalid
		}
	}

	return nil
}

func (s Slug) String() string { return s.value }

func (s Slug) IsZero() bool { return s.value == "" }
