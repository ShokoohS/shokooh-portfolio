package domain

import (
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	MaxFilenameLength = 200
	MaxAltTextLength  = 300
	MaxCaptionLength  = 600
)

type Kind string

const (
	KindImage    Kind = "image"
	KindDocument Kind = "document"
	KindDiagram  Kind = "diagram"
)

var kinds = []Kind{KindImage, KindDocument, KindDiagram}

func ParseKind(raw string) (Kind, error) {
	candidate := Kind(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(kinds, candidate) {
		return "", kernel.ValidationError{
			Field:   "kind",
			Code:    "unsupported",
			Message: "the kind must be one of: image, document, diagram",
		}
	}
	return candidate, nil
}

func (k Kind) String() string { return string(k) }

func KindForMIME(mimeType string) Kind {
	if strings.HasPrefix(mimeType, "image/") {
		return KindImage
	}
	return KindDocument
}

type Translation struct {
	Locale  kernel.Locale
	AltText string
	Caption string
}

type Asset struct {
	ID               uuid.UUID
	Bucket           string
	StorageKey       string
	OriginalFilename string
	MIMEType         string
	SizeBytes        int64
	Width            *int
	Height           *int
	ChecksumSHA256   []byte
	Kind             Kind
	UploadedBy       *uuid.UUID
	Translations     []Translation
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (a Asset) Validate() error {
	var problems kernel.ValidationErrors

	if strings.TrimSpace(a.OriginalFilename) == "" {
		problems.Add("filename", "required", "a file name is required")
	}
	if utf8.RuneCountInString(a.OriginalFilename) > MaxFilenameLength {
		problems.Add("filename", "too_long", "the file name is too long")
	}
	if a.SizeBytes <= 0 {
		problems.Add("file", "empty", "the file is empty")
	}
	if len(a.ChecksumSHA256) != 32 {
		problems.Add("file", "checksum", "the file checksum is missing or malformed")
	}
	if (a.Width == nil) != (a.Height == nil) {
		problems.Add("dimensions", "incomplete", "width and height must be given together")
	}

	seen := make(map[kernel.Locale]struct{}, len(a.Translations))
	for _, translation := range a.Translations {
		if _, duplicate := seen[translation.Locale]; duplicate {
			problems.Add("translations."+translation.Locale.String(), "duplicate",
				"the same locale appears more than once")
		}
		seen[translation.Locale] = struct{}{}

		if utf8.RuneCountInString(translation.AltText) > MaxAltTextLength {
			problems.Add("translations."+translation.Locale.String()+".alt_text", "too_long",
				"the alternative text is too long")
		}
		if utf8.RuneCountInString(translation.Caption) > MaxCaptionLength {
			problems.Add("translations."+translation.Locale.String()+".caption", "too_long",
				"the caption is too long")
		}
	}

	return problems.OrNil()
}

func SafeFilename(raw string) string {
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	name = strings.TrimLeft(name, ".")

	var builder strings.Builder
	builder.Grow(len(name))

	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case strings.ContainsRune(`/\:*?"<>|`, r):
			builder.WriteRune('-')
		default:
			builder.WriteRune(r)
		}
	}

	cleaned := strings.TrimSpace(builder.String())
	if cleaned == "" {
		return "upload"
	}
	if utf8.RuneCountInString(cleaned) > MaxFilenameLength {
		runes := []rune(cleaned)
		cleaned = string(runes[:MaxFilenameLength])
	}
	return cleaned
}
