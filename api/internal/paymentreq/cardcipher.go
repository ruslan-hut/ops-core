package paymentreq

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// cardCipherV1 prefixes stored values, so the scheme can change later without
// guessing what an existing value is.
const cardCipherV1 = "v1:"

// cardKeyLen is the AES-256 key size.
const cardKeyLen = 32

// ErrCardUnreadable means a stored card number cannot be decrypted: the key is
// missing or different, or the value was altered. 1C still holds the number, so
// a full upload after fixing the key restores it.
var ErrCardUnreadable = errors.New("card number cannot be decrypted")

// CardCipher encrypts card numbers before they reach MongoDB. The key lives in
// the service config, outside the database, so a database dump alone does not
// reveal them.
type CardCipher struct{ aead cipher.AEAD }

// NewCardCipher builds the cipher from a base64-encoded 32-byte key. An empty
// key returns nil without error: the service runs, and card numbers are not
// stored at all rather than stored in the clear.
func NewCardCipher(encodedKey string) (*CardCipher, error) {
	encodedKey = strings.TrimSpace(encodedKey)
	if encodedKey == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		return nil, errors.New("card key is not valid base64")
	}
	if len(key) != cardKeyLen {
		return nil, fmt.Errorf("card key must be %d bytes, got %d", cardKeyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &CardCipher{aead: aead}, nil
}

// encrypt seals a card number. The request ref is bound in as associated data,
// so a stored value cannot be copied onto another request.
func (c *CardCipher) encrypt(plain, ref string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plain), []byte(ref))
	return cardCipherV1 + base64.StdEncoding.EncodeToString(sealed), nil
}

// decrypt reverses encrypt. Errors never carry the value.
func (c *CardCipher) decrypt(stored, ref string) (string, error) {
	encoded, ok := strings.CutPrefix(stored, cardCipherV1)
	if !ok {
		return "", ErrCardUnreadable
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < c.aead.NonceSize() {
		return "", ErrCardUnreadable
	}
	nonce, body := sealed[:c.aead.NonceSize()], sealed[c.aead.NonceSize():]
	plain, err := c.aead.Open(nil, nonce, body, []byte(ref))
	if err != nil {
		return "", ErrCardUnreadable
	}
	return string(plain), nil
}
