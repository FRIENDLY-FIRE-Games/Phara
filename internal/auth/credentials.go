package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const maxPasswordBytes = 1024

var base32Secret = base32.StdEncoding.WithPadding(base32.NoPadding)

func address(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("invalid email address")
	}
	for _, char := range value {
		if char < 33 || char > 126 {
			return "", errors.New("invalid email address")
		}
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address != value || parsed.Name != "" ||
		strings.HasSuffix(strings.ToLower(value), "@service.phara.invalid") {
		return "", errors.New("invalid email address")
	}
	return strings.ToLower(value), nil
}

func newToken() (string, []byte) {
	value := make([]byte, 32)
	_, _ = rand.Read(value)
	raw := base64.RawURLEncoding.EncodeToString(value)
	return raw, hashToken(raw)
}

func hashToken(raw string) []byte {
	hash := sha256.Sum256([]byte(raw))
	return hash[:]
}

func validToken(raw string) bool { return len(raw) == base64.RawURLEncoding.EncodedLen(32) }

const defaultPasswordMinimum = 15
const lowestPasswordMinimum = 8
const highestPasswordMinimum = 256

func validPasswordMinimum(minimum int) bool {
	return minimum >= lowestPasswordMinimum && minimum <= highestPasswordMinimum
}

func newPassword(password string) ([]byte, error) {
	return newPasswordWithMinimum(password, defaultPasswordMinimum)
}

func newPasswordWithMinimum(password string, minimum int) ([]byte, error) {
	if !validPasswordMinimum(minimum) || len(password) > maxPasswordBytes || utf8.RuneCountInString(password) < minimum {
		return nil, errPasswordPolicy
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	return append(salt, argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)...), nil
}

func matchesPassword(stored []byte, password string) bool {
	if len(stored) != 48 || len(password) > maxPasswordBytes {
		return false
	}
	derived := argon2.IDKey([]byte(password), stored[:16], 2, 19*1024, 1, 32)
	return subtle.ConstantTimeCompare(derived, stored[16:]) == 1
}

func decodeKey(value string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, errors.New("PHARA_AUTH_KEY must contain 32 random bytes encoded in base64")
	}
	return key, nil
}

func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(counter[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 15
	value := binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

func matchTOTP(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	current := now.Unix() / 30
	for _, step := range []int64{current, current - 1, current + 1} {
		if step > last && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}
