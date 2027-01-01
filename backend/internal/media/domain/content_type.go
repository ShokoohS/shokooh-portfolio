package domain

import (
	"bytes"
	"slices"
	"strings"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const SniffLength = 512

type signature struct {
	mimeType  string
	extension string
	prefix    []byte
	offset    int
	marker    []byte
}

var signatures = []signature{
	{mimeType: "image/png", extension: ".png", prefix: []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}},
	{mimeType: "image/jpeg", extension: ".jpg", prefix: []byte{0xFF, 0xD8, 0xFF}},
	{mimeType: "image/gif", extension: ".gif", prefix: []byte("GIF89a")},
	{mimeType: "image/gif", extension: ".gif", prefix: []byte("GIF87a")},
	{mimeType: "image/webp", extension: ".webp", prefix: []byte("RIFF"), offset: 8, marker: []byte("WEBP")},
	{mimeType: "image/avif", extension: ".avif", offset: 4, marker: []byte("ftypavif")},
	{mimeType: "application/pdf", extension: ".pdf", prefix: []byte("%PDF-")},
}

func DetectContentType(head []byte) (mimeType, extension string, ok bool) {
	for _, candidate := range signatures {
		if len(candidate.prefix) > 0 && !bytes.HasPrefix(head, candidate.prefix) {
			continue
		}
		if len(candidate.marker) > 0 {
			end := candidate.offset + len(candidate.marker)
			if len(head) < end || !bytes.Equal(head[candidate.offset:end], candidate.marker) {
				continue
			}
		}
		return candidate.mimeType, candidate.extension, true
	}
	return "", "", false
}

func VerifyContentType(head []byte, declared string, allowed []string) (mimeType, extension string, err error) {
	detected, extension, ok := DetectContentType(head)
	if !ok {
		return "", "", kernel.ValidationError{
			Field:   "file",
			Code:    "unrecognised_type",
			Message: "the file content does not match any supported format",
		}
	}

	if !slices.Contains(allowed, detected) {
		return "", "", kernel.ValidationError{
			Field:   "file",
			Code:    "type_not_allowed",
			Message: "files of type " + detected + " are not accepted",
		}
	}

	declaredType := normaliseMIME(declared)
	if declaredType != "" && declaredType != detected {
		return "", "", kernel.ValidationError{
			Field:   "file",
			Code:    "type_mismatch",
			Message: "the declared content type does not match the file content",
		}
	}

	return detected, extension, nil
}

func normaliseMIME(raw string) string {
	value := strings.TrimSpace(strings.ToLower(raw))
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = strings.TrimSpace(value[:index])
	}
	if value == "application/octet-stream" {
		return ""
	}
	return value
}
