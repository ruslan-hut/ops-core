package oauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// Tokens for services are signed ES256 rather than with OpsCore's HS256
// secret: a service must be able to check a token without holding anything
// that could mint one. ES256 over RS256 because a P-256 key is generated in
// one openssl line, its tokens are a third the size, and every OIDC library a
// service would use verifies it.

// KeySet is the signing key for service tokens plus the keys still published
// for checking. The first key signs; the rest are kept in the JWKS so tokens
// they signed keep verifying until they expire — that is the rotation.
type KeySet struct {
	signer    *ecdsa.PrivateKey
	signerKID string
	public    []publicKey
}

type publicKey struct {
	kid string
	key *ecdsa.PublicKey
}

// LoadKeySet reads PEM files: the first must hold a P-256 private key (SEC1
// "EC PRIVATE KEY" or PKCS#8 "PRIVATE KEY"); the others may be private or
// public ("PUBLIC KEY") — a retired key only needs its public half. No files
// means no OIDC for services: nil, nil.
func LoadKeySet(paths []string) (*KeySet, error) {
	var files []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	ks := &KeySet{}
	for i, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("oidc key %s: %w", path, err)
		}
		priv, pub, err := parseECKey(raw)
		if err != nil {
			return nil, fmt.Errorf("oidc key %s: %w", path, err)
		}
		if i == 0 {
			if priv == nil {
				return nil, fmt.Errorf("oidc key %s: the first key signs and must be a private key", path)
			}
			ks.signer = priv
		}
		kid := thumbprint(pub)
		if i == 0 {
			ks.signerKID = kid
		}
		ks.public = append(ks.public, publicKey{kid: kid, key: pub})
	}
	return ks, nil
}

// NewKeySet builds a key set in memory, the first key signing (tests).
func NewKeySet(signer *ecdsa.PrivateKey, retired ...*ecdsa.PublicKey) *KeySet {
	ks := &KeySet{signer: signer, signerKID: thumbprint(&signer.PublicKey)}
	ks.public = append(ks.public, publicKey{kid: ks.signerKID, key: &signer.PublicKey})
	for _, p := range retired {
		ks.public = append(ks.public, publicKey{kid: thumbprint(p), key: p})
	}
	return ks
}

func parseECKey(raw []byte) (*ecdsa.PrivateKey, *ecdsa.PublicKey, error) {
	for {
		var block *pem.Block
		block, raw = pem.Decode(raw)
		if block == nil {
			return nil, nil, errors.New("no EC key in PEM")
		}
		switch block.Type {
		case "EC PRIVATE KEY":
			k, err := x509.ParseECPrivateKey(block.Bytes)
			if err != nil {
				return nil, nil, err
			}
			return checkCurve(k, &k.PublicKey)
		case "PRIVATE KEY":
			k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return nil, nil, err
			}
			ec, ok := k.(*ecdsa.PrivateKey)
			if !ok {
				return nil, nil, errors.New("not an EC key")
			}
			return checkCurve(ec, &ec.PublicKey)
		case "PUBLIC KEY":
			k, err := x509.ParsePKIXPublicKey(block.Bytes)
			if err != nil {
				return nil, nil, err
			}
			ec, ok := k.(*ecdsa.PublicKey)
			if !ok {
				return nil, nil, errors.New("not an EC key")
			}
			return checkCurve(nil, ec)
		}
		// "EC PARAMETERS" and the like, as openssl ecparam writes them: skip.
	}
}

func checkCurve(priv *ecdsa.PrivateKey, pub *ecdsa.PublicKey) (*ecdsa.PrivateKey, *ecdsa.PublicKey, error) {
	if pub.Curve != elliptic.P256() {
		return nil, nil, errors.New("the key must be on P-256 (ES256)")
	}
	return priv, pub, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func coords(pub *ecdsa.PublicKey) (x, y string) {
	// Uncompressed point: 0x04 || X || Y, 32 bytes each on P-256.
	raw, err := pub.Bytes()
	if err != nil || len(raw) != 65 {
		return "", ""
	}
	return b64(raw[1:33]), b64(raw[33:])
}

// thumbprint is the RFC 7638 JWK thumbprint — the kid, so a key names itself
// and no config has to.
func thumbprint(pub *ecdsa.PublicKey) string {
	x, y := coords(pub)
	sum := sha256.Sum256([]byte(`{"crv":"P-256","kty":"EC","x":"` + x + `","y":"` + y + `"}`))
	return b64(sum[:])
}

// sign signs claims with the current key, kid and typ in the header.
func (ks *KeySet) sign(claims jwt.Claims, typ string) (string, error) {
	t := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	t.Header["kid"] = ks.signerKID
	if typ != "" {
		t.Header["typ"] = typ
	}
	return t.SignedString(ks.signer)
}

// Keyfunc picks the published key a token's kid names — what a service does
// with the JWKS; the tests use it to check what was issued.
func (ks *KeySet) Keyfunc(t *jwt.Token) (any, error) {
	kid, _ := t.Header["kid"].(string)
	for _, p := range ks.public {
		if p.kid == kid {
			return p.key, nil
		}
	}
	return nil, errors.New("unknown kid")
}

type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

func (ks *KeySet) jwks() []jwk {
	out := make([]jwk, 0, len(ks.public))
	for _, p := range ks.public {
		x, y := coords(p.key)
		out = append(out, jwk{Kty: "EC", Crv: "P-256", X: x, Y: y, Kid: p.kid, Use: "sig", Alg: "ES256"})
	}
	return out
}

// JWKS is GET /oauth/jwks: the public keys services verify tokens with.
func (h *Handler) JWKS(w http.ResponseWriter, _ *http.Request) {
	keys := []jwk{}
	if h.keys != nil {
		keys = h.keys.jwks()
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}
