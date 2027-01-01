package kernel

import (
	"slices"
	"strings"
)

type Locale string

const (
	LocaleEnglish Locale = "en"
	LocalePersian Locale = "fa"
)

var supportedLocales = []Locale{LocaleEnglish, LocalePersian}

func SupportedLocales() []Locale { return slices.Clone(supportedLocales) }

func ParseLocale(raw string) (Locale, error) {
	candidate := Locale(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(supportedLocales, candidate) {
		return "", ValidationError{
			Field:   "locale",
			Code:    "unsupported",
			Message: "the locale must be one of: en, fa",
		}
	}
	return candidate, nil
}

func (l Locale) String() string { return string(l) }

func (l Locale) IsRightToLeft() bool { return l == LocalePersian }
