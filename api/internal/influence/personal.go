package influence

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Delivery details are sealed before they reach MongoDB, on the same bargain
// as the card numbers in paymentreq: the key lives in the service config,
// outside the database, so a database dump alone reveals no addresses. With
// no key the details are not stored at all rather than stored in the clear.
//
// paymentreq.CardCipher is the same scheme written for card numbers; the two
// are kept apart on purpose — different keys, so one leaking doesn't open the
// other — and that is why this is not simply a call into that package.

// personalV1 prefixes stored values, so the scheme can change later without
// guessing what an existing value is.
const personalV1 = "v1:"

// personalKeyLen is the AES-256 key size.
const personalKeyLen = 32

// ErrPersonalUnreadable means a stored value cannot be decrypted: the key is
// missing or different, or the value was altered.
var ErrPersonalUnreadable = errors.New("delivery details cannot be decrypted")

// PersonalCipher seals a blogger's delivery details.
type PersonalCipher struct{ aead cipher.AEAD }

// NewPersonalCipher builds the cipher from a base64-encoded 32-byte key. An
// empty key returns nil without error: the service runs and the details are
// not stored.
func NewPersonalCipher(encodedKey string) (*PersonalCipher, error) {
	encodedKey = strings.TrimSpace(encodedKey)
	if encodedKey == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		return nil, errors.New("influence personal key is not valid base64")
	}
	if len(key) != personalKeyLen {
		return nil, fmt.Errorf("influence personal key must be %d bytes, got %d", personalKeyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &PersonalCipher{aead: aead}, nil
}

// Seal encrypts plain. The blogger's id is bound in as associated data, so a
// stored value cannot be moved onto another blogger's card.
func (c *PersonalCipher) Seal(plain, id string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plain), []byte(id))
	return personalV1 + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open reverses Seal. Errors never carry the value.
func (c *PersonalCipher) Open(stored, id string) (string, error) {
	encoded, ok := strings.CutPrefix(stored, personalV1)
	if !ok {
		return "", ErrPersonalUnreadable
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < c.aead.NonceSize() {
		return "", ErrPersonalUnreadable
	}
	nonce, body := sealed[:c.aead.NonceSize()], sealed[c.aead.NonceSize():]
	plain, err := c.aead.Open(nil, nonce, body, []byte(id))
	if err != nil {
		return "", ErrPersonalUnreadable
	}
	return string(plain), nil
}
