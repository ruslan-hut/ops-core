package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Client is one dynamically registered OAuth client. Public clients only —
// no secret is ever issued; possession of the client_id grants nothing
// without the PKCE-bound authorization flow.
type Client struct {
	ID           string    `bson:"_id"`
	Name         string    `bson:"name,omitempty"`
	RedirectURIs []string  `bson:"redirect_uris"`
	CreatedAt    time.Time `bson:"created_at"`
}

var ErrClientNotFound = errors.New("oauth client not found")

// ClientStore persists registered clients. Registration must survive
// restarts (claude.ai registers once and stores the client_id), hence
// Mongo rather than memory.
type ClientStore interface {
	Get(ctx context.Context, id string) (Client, error)
	Save(ctx context.Context, c Client) error
}

type ClientRepo struct{ col *mongo.Collection }

func NewClientRepo(db *mongo.Database) *ClientRepo {
	return &ClientRepo{col: db.Collection("oauth_clients")}
}

func (r *ClientRepo) Get(ctx context.Context, id string) (Client, error) {
	var c Client
	err := r.col.FindOne(ctx, bson.M{"_id": id}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Client{}, ErrClientNotFound
	}
	return c, err
}

func (r *ClientRepo) Save(ctx context.Context, c Client) error {
	_, err := r.col.InsertOne(ctx, c)
	return err
}

// List returns every registered client, newest first. Registration is open
// (RFC 7591), so the list only grows; the admin console shows it.
func (r *ClientRepo) List(ctx context.Context) ([]Client, error) {
	cur, err := r.col.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Client, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

const maxRedirectURIs = 10

type registerReq struct {
	RedirectURIs []string `json:"redirect_uris"`
	ClientName   string   `json:"client_name"`
}

// Register is RFC 7591 dynamic client registration. Open by design — the
// spec's model is that registration grants nothing by itself: a client_id
// without a user completing the PKCE login flow is inert. Redirect URIs
// are the security boundary and are validated strictly.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := dec.Decode(&req); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "request body is not valid JSON")
		return
	}
	if len(req.RedirectURIs) == 0 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris is required")
		return
	}
	if len(req.RedirectURIs) > maxRedirectURIs {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "too many redirect_uris")
		return
	}
	for _, u := range req.RedirectURIs {
		if !validRedirectURI(u, h.cfg.MCP.OAuthRedirectHosts) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect URIs must be https on an allowed host, or loopback: "+u)
			return
		}
	}

	c := Client{
		ID:           randomToken(16),
		Name:         req.ClientName,
		RedirectURIs: req.RedirectURIs,
		CreatedAt:    time.Now().UTC(),
	}
	if c.ID == "" {
		oauthError(w, http.StatusInternalServerError, "server_error", "id generation failed")
		return
	}
	if err := h.clients.Save(r.Context(), c); err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "registration store failed")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	})
}

// defaultRedirectHosts stand in when config names none (tests, an old yaml).
var defaultRedirectHosts = []string{"claude.ai", "claude.com", "chatgpt.com"}

// validRedirectURI admits https on an allowed host or its subdomain and
// http or https on loopback (local MCP clients); no fragments, no wildcards.
func validRedirectURI(raw string, hosts []string) bool {
	if len(hosts) == 0 {
		hosts = defaultRedirectHosts
	}
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	switch u.Scheme {
	case "http":
		return loopback
	case "https":
		if loopback {
			return true
		}
		for _, h := range hosts {
			h = strings.ToLower(strings.TrimSpace(h))
			if h != "" && (host == h || strings.HasSuffix(host, "."+h)) {
				return true
			}
		}
	}
	return false
}

// oauthError writes the RFC 6749 §5.2 error shape — top-level "error"
// string, not the httpx envelope, because OAuth clients parse this format.
func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":             code,
		"error_description": desc,
	})
}
