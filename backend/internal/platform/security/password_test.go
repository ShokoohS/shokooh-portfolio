package security

import (
	"errors"
	"strings"
	"testing"
)

func testParams() Argon2Params {
	return Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Parallelism: 1}
}

func newTestHasher(t *testing.T) *PasswordHasher {
	t.Helper()
	hasher, err := NewPasswordHasher(testParams())
	if err != nil {
		t.Fatalf("NewPasswordHasher failed: %v", err)
	}
	return hasher
}

func TestHashProducesPHCFormat(t *testing.T) {
	hasher := newTestHasher(t)

	encoded, err := hasher.Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=8192,t=1,p=1$") {
		t.Errorf("hash = %q, want an argon2id PHC string carrying the configured parameters", encoded)
	}
	if strings.Contains(encoded, "correct horse") {
		t.Error("the encoded hash contains the plaintext password")
	}
}

func TestHashIsSaltedPerCall(t *testing.T) {
	hasher := newTestHasher(t)

	first, err := hasher.Hash("same password")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}
	second, err := hasher.Hash("same password")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	if first == second {
		t.Error("hashing the same password twice produced identical output; the salt is not random")
	}
}

func TestVerifyAcceptsTheCorrectPassword(t *testing.T) {
	hasher := newTestHasher(t)

	encoded, err := hasher.Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	result, err := hasher.Verify("correct horse battery staple", encoded)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !result.Matches {
		t.Error("Verify rejected the correct password")
	}
	if result.NeedsRehash {
		t.Error("NeedsRehash is true for a hash produced with the current parameters")
	}
}

func TestVerifyRejectsTheWrongPassword(t *testing.T) {
	hasher := newTestHasher(t)

	encoded, err := hasher.Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	result, err := hasher.Verify("incorrect horse battery staple", encoded)
	if err != nil {
		t.Fatalf("Verify returned an error for a wrong password: %v", err)
	}
	if result.Matches {
		t.Error("Verify accepted an incorrect password")
	}
}

func TestVerifyFlagsHashesUsingOutdatedParameters(t *testing.T) {
	weak, err := NewPasswordHasher(Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Parallelism: 1})
	if err != nil {
		t.Fatalf("NewPasswordHasher failed: %v", err)
	}
	encoded, err := weak.Hash("a password worth upgrading")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	strong, err := NewPasswordHasher(Argon2Params{Time: 2, MemoryKiB: 16 * 1024, Parallelism: 1})
	if err != nil {
		t.Fatalf("NewPasswordHasher failed: %v", err)
	}

	result, err := strong.Verify("a password worth upgrading", encoded)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !result.Matches {
		t.Fatal("Verify rejected a valid password hashed with older parameters")
	}
	if !result.NeedsRehash {
		t.Error("NeedsRehash is false for a hash produced with weaker parameters")
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	hasher := newTestHasher(t)

	cases := map[string]struct {
		encoded string
		want    error
	}{
		"empty":             {"", ErrHashMalformed},
		"not phc":           {"plaintext", ErrHashMalformed},
		"wrong algorithm":   {"$bcrypt$v=19$m=8192,t=1,p=1$c2FsdA$aGFzaA", ErrHashUnsupported},
		"bad version":       {"$argon2id$v=16$m=8192,t=1,p=1$c2FsdA$aGFzaA", ErrHashVersionMismatch},
		"missing section":   {"$argon2id$v=19$m=8192,t=1,p=1$c2FsdA", ErrHashMalformed},
		"bad base64 salt":   {"$argon2id$v=19$m=8192,t=1,p=1$!!!!$aGFzaA", ErrHashMalformed},
		"unparsable params": {"$argon2id$v=19$memory$c2FsdA$aGFzaA", ErrHashMalformed},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := hasher.Verify("anything", tc.encoded)
			if !errors.Is(err, tc.want) {
				t.Errorf("Verify error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyRejectsImplausibleKeyLengths(t *testing.T) {
	hasher := newTestHasher(t)

	_, err := hasher.Verify("anything", "$argon2id$v=19$m=8192,t=1,p=1$c2FsdHNhbHRzYWx0$YQ")
	if !errors.Is(err, ErrHashMalformed) {
		t.Errorf("Verify error = %v, want ErrHashMalformed for a one-byte key", err)
	}
}

func TestNewPasswordHasherRejectsUnsafeParameters(t *testing.T) {
	cases := map[string]Argon2Params{
		"no iterations":  {Time: 0, MemoryKiB: 64 * 1024, Parallelism: 1},
		"too little ram": {Time: 3, MemoryKiB: 1024, Parallelism: 1},
		"no parallelism": {Time: 3, MemoryKiB: 64 * 1024, Parallelism: 0},
	}

	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewPasswordHasher(params); err == nil {
				t.Error("NewPasswordHasher accepted unsafe parameters")
			}
		})
	}
}

func TestVerifyDummyDoesNotPanic(t *testing.T) {
	newTestHasher(t).VerifyDummy()
}
