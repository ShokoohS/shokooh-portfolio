package kernel

import (
	"strings"
	"unicode"
)

const (
	zeroWidthNonJoiner = '‌'
	zeroWidthJoiner    = '‍'
	tatweel            = 'ـ'
)

var letterFolds = map[rune]rune{
	'ي': 'ی',
	'ى': 'ی',
	'ك': 'ک',
	'ۀ': 'ه',
	'ة': 'ه',
	'أ': 'ا',
	'إ': 'ا',
	'آ': 'ا',
	'ٱ': 'ا',
	'ؤ': 'و',
	'ئ': 'ی',
}

func NormaliseForSearch(parts ...string) string {
	var builder strings.Builder
	for i, part := range parts {
		if i > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(part)
	}
	return normaliseSearchText(builder.String())
}

func normaliseSearchText(raw string) string {
	var builder strings.Builder
	builder.Grow(len(raw))

	lastWasSpace := true

	for _, r := range raw {
		switch {
		case r == zeroWidthNonJoiner || r == zeroWidthJoiner:
			continue
		case r == tatweel:
			continue
		case isArabicDiacritic(r):
			continue
		case unicode.IsSpace(r):
			if !lastWasSpace {
				builder.WriteByte(' ')
				lastWasSpace = true
			}
			continue
		}

		folded := foldSearchRune(r)
		if folded == 0 {
			if !lastWasSpace {
				builder.WriteByte(' ')
				lastWasSpace = true
			}
			continue
		}

		builder.WriteRune(folded)
		lastWasSpace = false
	}

	return strings.TrimSpace(builder.String())
}

func foldSearchRune(r rune) rune {
	if replacement, found := letterFolds[r]; found {
		return replacement
	}
	if digit := foldDigit(r); digit != r {
		return digit
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return unicode.ToLower(r)
	}
	return 0
}

func isArabicDiacritic(r rune) bool {
	return (r >= 'ً' && r <= 'ٟ') || r == 'ٰ' || (r >= 'ۖ' && r <= 'ۭ')
}
