package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

var (
	ErrHashMalformed        = errors.New("security: password hash is malformed")
	ErrHashUnsupported      = errors.New("security: unsupported password hash algorithm")
	ErrHashVersionMismatch  = errors.New("security: unsupported argon2 version")
	errHashParameterInvalid = errors.New("security: argon2 parameters are invalid")
)

const (
	saltLength = 16
	keyLength  = 32
)

type Argon2Params struct {
	Time        uint32
	MemoryKiB   uint32
	Parallelism uint8
}

type PasswordHasher struct {
	params     Argon2Params
	dummyHash  string
	dummyError error
}

func NewPasswordHasher(params Argon2Params) (*PasswordHasher, error) {
	if params.Time == 0 || params.MemoryKiB < 8*1024 || params.Parallelism == 0 {
		return nil, fmt.Errorf("%w: time=%d memory=%dKiB parallelism=%d",
			errHashParameterInvalid, params.Time, params.MemoryKiB, params.Parallelism)
	}

	hasher := &PasswordHasher{params: params}
	hasher.dummyHash, hasher.dummyError = hasher.Hash("argon2id-timing-equalisation-placeholder")
	if hasher.dummyError != nil {
		return nil, hasher.dummyError
	}
	return hasher, nil
}

func (h *PasswordHasher) Hash(plain string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	key := argon2.IDKey([]byte(plain), salt, h.params.Time, h.params.MemoryKiB, h.params.Parallelism, keyLength)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		h.params.MemoryKiB,
		h.params.Time,
		h.params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

type VerifyResult struct {
	Matches     bool
	NeedsRehash bool
}

func (h *PasswordHasher) Verify(plain, encoded string) (VerifyResult, error) {
	params, salt, want, err := decodeHash(encoded)
	if err != nil {
		return VerifyResult{}, err
	}

	wantLength, err := safeKeyLength(len(want))
	if err != nil {
		return VerifyResult{}, err
	}

	got := argon2.IDKey([]byte(plain), salt, params.Time, params.MemoryKiB, params.Parallelism, wantLength)

	if subtle.ConstantTimeCompare(got, want) != 1 {
		return VerifyResult{}, nil
	}

	return VerifyResult{Matches: true, NeedsRehash: params != h.params}, nil
}

func (h *PasswordHasher) VerifyDummy() {
	_, _ = h.Verify("argon2id-timing-equalisation-placeholder", h.dummyHash)
}

func safeKeyLength(length int) (uint32, error) {
	const minKeyLength, maxKeyLength = 16, 64
	if length < minKeyLength || length > maxKeyLength {
		return 0, ErrHashMalformed
	}
	return uint32(length), nil
}

func decodeHash(encoded string) (params Argon2Params, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		return params, nil, nil, ErrHashMalformed
	}
	if parts[1] != "argon2id" {
		return params, nil, nil, ErrHashUnsupported
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return params, nil, nil, ErrHashMalformed
	}
	if version != argon2.Version {
		return params, nil, nil, ErrHashVersionMismatch
	}

	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d",
		&params.MemoryKiB, &params.Time, &params.Parallelism); err != nil {
		return params, nil, nil, ErrHashMalformed
	}

	salt, err = base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil {
		return params, nil, nil, ErrHashMalformed
	}

	key, err = base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(key) == 0 {
		return params, nil, nil, ErrHashMalformed
	}

	return params, salt, key, nil
}
