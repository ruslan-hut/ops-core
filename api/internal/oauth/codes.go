package oauth

import (
	"sync"
	"time"
)

// codeTTL bounds the window between the login redirect and the token
// exchange. Clients exchange immediately; two minutes is generous.
const codeTTL = 2 * time.Minute

// authCode is the state carried from /authorize to /token: which client,
// which user, and the PKCE challenge the verifier must answer.
type authCode struct {
	clientID    string
	redirectURI string
	challenge   string // S256 code_challenge, base64url unpadded
	userID      string
	// service is a code for a service client (OpenID Connect); nonce goes
	// into its id_token.
	service bool
	nonce   string
	expires time.Time
}

// codeStore keeps pending authorization codes in memory. Single-process
// API (same reasoning as the vacations userLocks) — codes are short-lived
// and losing them on restart only means the user logs in again.
type codeStore struct {
	mu    sync.Mutex
	codes map[string]authCode
}

func newCodeStore() *codeStore {
	return &codeStore{codes: map[string]authCode{}}
}

// issue mints a single-use code. Expired entries are swept opportunistically
// so an abandoned flow can't grow the map unbounded.
func (s *codeStore) issue(c authCode) string {
	code := randomToken(32)
	if code == "" {
		return ""
	}
	c.expires = time.Now().Add(codeTTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.codes {
		if time.Now().After(v.expires) {
			delete(s.codes, k)
		}
	}
	s.codes[code] = c
	return code
}

// consume removes and returns the code — single-use by construction.
func (s *codeStore) consume(code string) (authCode, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[code]
	if !ok {
		return authCode{}, false
	}
	delete(s.codes, code)
	if time.Now().After(c.expires) {
		return authCode{}, false
	}
	return c, true
}
