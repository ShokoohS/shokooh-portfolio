package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrCSRFMalformed = errors.New("security: csrf token is malformed")
	ErrCSRFSignature = errors.New("security: csrf token signature does not match")
)

const csrfNonceBytes = 24

type CSRFTokens struct {
	secret []byte
}

func NewCSRFTokens(secret string) (*CSRFTokens, error) {
	if len(secret) < 32 {
		return nil, errors.New("security: csrf secret must be at least 32 characters")
	}
	return &CSRFTokens{secret: []byte(secret)}, nil
}

func (c *CSRFTokens) Issue() (string, error) {
	nonce := make([]byte, csrfNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate csrf nonce: %w", err)
	}

	encoded := base64.RawURLEncoding.EncodeToString(nonce)
	return encoded + "." + c.sign(encoded), nil
}

func (c *CSRFTokens) Verify(token string) error {
	nonce, signature, found := strings.Cut(token, ".")
	if !found || nonce == "" || signature == "" {
		return ErrCSRFMalformed
	}

	if !hmac.Equal([]byte(signature), []byte(c.sign(nonce))) {
		return ErrCSRFSignature
	}
	return nil
}

func (c *CSRFTokens) sign(payload string) string {
	mac := hmac.New(sha256.New, c.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
