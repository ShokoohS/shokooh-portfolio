package security

import (
	"errors"
	"strings"
	"testing"
)

const testSecret = "a-csrf-secret-long-enough-for-hmac-use"

func TestCSRFSecretMustBeLongEnough(t *testing.T) {
	if _, err := NewCSRFTokens("short"); err == nil {
		t.Error("NewCSRFTokens accepted a secret shorter than 32 characters")
	}
}

func TestIssuedTokenVerifies(t *testing.T) {
	tokens, err := NewCSRFTokens(testSecret)
	if err != nil {
		t.Fatalf("NewCSRFTokens failed: %v", err)
	}

	token, err := tokens.Issue()
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if err := tokens.Verify(token); err != nil {
		t.Errorf("Verify rejected a freshly issued token: %v", err)
	}
}

func TestIssuedTokensAreUnique(t *testing.T) {
	tokens, _ := NewCSRFTokens(testSecret)

	seen := make(map[string]struct{}, 100)
	for range 100 {
		token, err := tokens.Issue()
		if err != nil {
			t.Fatalf("Issue failed: %v", err)
		}
		if _, duplicate := seen[token]; duplicate {
			t.Fatal("Issue produced a duplicate token")
		}
		seen[token] = struct{}{}
	}
}

func TestVerifyRejectsTamperedNonce(t *testing.T) {
	tokens, _ := NewCSRFTokens(testSecret)

	token, _ := tokens.Issue()
	nonce, signature, _ := strings.Cut(token, ".")

	tampered := nonce[:len(nonce)-1] + "X" + "." + signature
	if err := tokens.Verify(tampered); !errors.Is(err, ErrCSRFSignature) {
		t.Errorf("Verify error = %v, want ErrCSRFSignature for a tampered nonce", err)
	}
}

func TestVerifyRejectsForeignSignature(t *testing.T) {
	mine, _ := NewCSRFTokens(testSecret)
	theirs, _ := NewCSRFTokens("a-completely-different-secret-value-here")

	token, _ := theirs.Issue()
	if err := mine.Verify(token); !errors.Is(err, ErrCSRFSignature) {
		t.Errorf("Verify error = %v, want ErrCSRFSignature for a token signed with another secret", err)
	}
}

func TestVerifyRejectsMalformedTokens(t *testing.T) {
	tokens, _ := NewCSRFTokens(testSecret)

	for _, token := range []string{"", "no-separator", ".signature-only", "nonce-only."} {
		if err := tokens.Verify(token); !errors.Is(err, ErrCSRFMalformed) {
			t.Errorf("Verify(%q) error = %v, want ErrCSRFMalformed", token, err)
		}
	}
}
