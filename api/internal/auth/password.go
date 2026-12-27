package auth

import (
	"crypto/rand"
	"math/big"

	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLen is the minimum length enforced on every user-supplied password
// at the boundary handlers (create user, reset password). Seed data and
// auto-generated passwords are always longer than this.
const MinPasswordLen = 8

// passwordAlphabet excludes ambiguous glyphs (0/O, 1/l/I) so that an admin can
// read a generated password aloud or copy it from a screenshot without
// mis-typing.
const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// HashPassword returns a bcrypt hash of the password. Cost 12 is a sane default
// for interactive logins on commodity hardware.
func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), 12)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword returns nil if the password matches the stored bcrypt hash.
func VerifyPassword(hash, p string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p))
}

// GeneratePassword returns a CSPRNG-generated password of the given length
// using the unambiguous alphabet. Length is clamped to MinPasswordLen.
func GeneratePassword(length int) (string, error) {
	if length < MinPasswordLen {
		length = MinPasswordLen
	}
	out := make([]byte, length)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}
