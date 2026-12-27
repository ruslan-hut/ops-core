package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/onecsync"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
)

// integrationDB needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run.
func integrationDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("oidc_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

// TestServiceLifecycleOnMongo runs the whole path on the real stores: an admin
// registers the service and grants access through the admin API, the person
// signs in, a role change shows at refresh, a revoked access and a 1C
// deactivation (onecsync) each end the session at the next refresh, and the
// service's sign-out lands in the revoked list.
func TestServiceLifecycleOnMongo(t *testing.T) {
	db := integrationDB(t)
	ctx := context.Background()
	users := auth.NewRepo(db)
	svcRepo := svcaccess.NewRepo(db)

	const ref = "0b1c2d3e-4f50-6172-8394-a5b6c7d8e9f0"
	for _, u := range []auth.User{
		{ID: "admin-1", Email: "admin@example.com", Name: "Admin", SystemRole: auth.SysAdmin, PinHash: testHash},
		{ID: "emp-1", Email: "emp@example.com", Name: "Olena", OneCRef: ref, PinHash: testHash, AccountState: auth.AccountActive},
		{ID: "emp-2", Email: "other@example.com", Name: "Taras", PinHash: testHash, AccountState: auth.AccountActive},
	} {
		if err := users.Insert(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	// The admin side, routed as in main.go, as a signed-in admin.
	admin := svcaccess.NewHandler(svcRepo, users, svcaccess.Setup{Ready: true})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(),
				&httpx.Claims{UserID: "admin-1", Email: "admin@example.com", Name: "Admin", SystemRole: auth.SysAdmin})))
		})
	})
	r.Post("/admin/services", admin.Create)
	r.Get("/admin/services/{id}", admin.Get)
	r.Patch("/admin/services/{id}", admin.Patch)
	r.Put("/admin/services/{id}/grants/{userId}", admin.PutGrant)
	r.Delete("/admin/services/{id}/grants/{userId}", admin.DeleteGrant)
	r.Get("/admin/service-log", admin.Log)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	rec := call("POST", "/admin/services", `{"id":"warehouse-app","name":"Warehouse App","redirectUris":["`+svcRedirect+`","http://localhost:5173/cb"],
		"roles":[{"code":"admin","nameEn":"Admin","nameUk":"Адміністратор"},{"code":"manager","nameEn":"Manager","nameUk":"Менеджер"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Secret == "" {
		t.Fatal("no secret on create")
	}
	if rec := call("POST", "/admin/services", `{"id":"warehouse-app","name":"x","redirectUris":["https://a.b/c"],"roles":[{"code":"a","nameEn":"A","nameUk":"A"}]}`); rec.Code != http.StatusConflict {
		t.Errorf("duplicate client_id: %d", rec.Code)
	}
	if rec := call("POST", "/admin/services", `{"id":"evil","name":"x","redirectUris":["http://evil.com/cb"],"roles":[{"code":"a","nameEn":"A","nameUk":"A"}]}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("plain http redirect: %d", rec.Code)
	}
	if rec := call("PUT", "/admin/services/warehouse-app/grants/emp-1", `{"role":"nope"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown role: %d", rec.Code)
	}
	if rec := call("PUT", "/admin/services/warehouse-app/grants/emp-1", `{"role":"manager"}`); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	// A held role can't be dropped from the list.
	if rec := call("PATCH", "/admin/services/warehouse-app", `{"roles":[{"code":"admin","nameEn":"Admin","nameUk":"Адміністратор"}]}`); rec.Code != http.StatusConflict {
		t.Errorf("dropping a held role: %d", rec.Code)
	}

	cfg := &config.Config{}
	cfg.PublicURL = "https://ops.example.com"
	cfg.MCP.Enabled = true
	cfg.JWT.Secret = "at-least-sixteen-chars-long-secret"
	cfg.JWT.AccessTTL = 15 * time.Minute
	cfg.JWT.RefreshTTL = 720 * time.Hour
	cfg.OIDC.AccessTTL = 15 * time.Minute
	cfg.OIDC.RefreshTTL = 720 * time.Hour
	keys := NewKeySet(newKey(t))
	h := NewHandler(cfg, users, nil, NewClientRepo(db), nil).WithServices(svcRepo, keys)
	f := &oidcFixture{h: h, keys: keys}

	login := func(email string) *url.URL { return f.svcLogin(t, svcAuthzQuery(), email) }
	exchange := func() svcTokens {
		loc := login("emp@example.com")
		rec := svcTokenReq(h, codeForm(loc.Query().Get("code")), "warehouse-app", created.Secret)
		if rec.Code != http.StatusOK {
			t.Fatalf("token: %d %s", rec.Code, rec.Body)
		}
		return decodeTokens(t, rec)
	}
	refresh := func(tok svcTokens) *httptest.ResponseRecorder {
		return svcTokenReq(h, refreshForm(tok.RefreshToken), "warehouse-app", created.Secret)
	}

	// No access → access_denied.
	if loc := login("other@example.com"); loc.Query().Get("error") != "access_denied" {
		t.Errorf("no grant: %s", loc)
	}

	tok := exchange()
	kf := fetchJWKS(t, h)
	id, _ := parseIDToken(t, kf, tok.IDToken)
	if id.Role != "manager" || id.OneCRef != ref || id.Nonce != svcNonce || id.Subject != "emp-1" {
		t.Errorf("id_token = %+v", id)
	}

	// Role change → the new role at refresh.
	if rec := call("PUT", "/admin/services/warehouse-app/grants/emp-1", `{"role":"admin"}`); rec.Code != http.StatusOK {
		t.Fatalf("role change: %d", rec.Code)
	}
	rec = refresh(tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	next := decodeTokens(t, rec)
	if id, _ := parseIDToken(t, kf, next.IDToken); id.Role != "admin" {
		t.Errorf("role after change = %q", id.Role)
	}
	if rec := refresh(tok); rec.Code != http.StatusBadRequest {
		t.Errorf("a spent refresh token renewed again: %d", rec.Code)
	}
	tok = next

	// Revoked access → invalid_grant.
	if rec := call("DELETE", "/admin/services/warehouse-app/grants/emp-1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := refresh(tok); rec.Code != http.StatusBadRequest || decodeTokens(t, rec).Error != "invalid_grant" {
		t.Errorf("refresh after revoke: %d %s", rec.Code, rec.Body)
	}

	// Granted again, then signed out by the service (RFC 7009).
	call("PUT", "/admin/services/warehouse-app/grants/emp-1", `{"role":"manager"}`)
	tok = exchange()
	req := httptest.NewRequest("POST", "/api/v1/oauth/revoke", strings.NewReader(url.Values{"token": {tok.RefreshToken}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("warehouse-app", created.Secret)
	rr := httptest.NewRecorder()
	h.Revoke(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("revoke endpoint: %d", rr.Code)
	}
	if rec := refresh(tok); rec.Code != http.StatusBadRequest {
		t.Errorf("refresh after sign-out: %d", rec.Code)
	}

	// Deactivation from 1C → invalid_grant at the next refresh.
	tok = exchange()
	syncer := onecsync.NewSyncer(orgstructure.NewRepo(db), users, nil, nil, nil, nil, "")
	if _, err := syncer.DeleteEmployee(ctx, ref, false); err != nil {
		t.Fatal(err)
	}
	if rec := refresh(tok); rec.Code != http.StatusBadRequest || decodeTokens(t, rec).Error != "invalid_grant" {
		t.Errorf("refresh after 1C deactivation: %d %s", rec.Code, rec.Body)
	}
	if loc := login("emp@example.com"); loc.Query().Get("error") != "access_denied" {
		t.Errorf("deactivated sign-in: %s", loc)
	}

	// The journal: grants, the change, the revocation and the sign-ins, no tokens.
	rec = call("GET", "/admin/service-log?client=warehouse-app", "")
	var log struct {
		Events []svcaccess.Event `json:"events"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &log)
	kinds := map[string]int{}
	results := map[string]int{}
	for _, e := range log.Events {
		kinds[e.Kind]++
		if e.Kind == svcaccess.EventLogin {
			results[e.Result]++
		}
	}
	if kinds[svcaccess.EventGrant] != 2 || kinds[svcaccess.EventRoleChange] != 1 || kinds[svcaccess.EventRevoke] != 1 {
		t.Errorf("journal kinds = %v", kinds)
	}
	if results[svcaccess.LoginOK] != 3 || results[svcaccess.LoginNoAccess] != 1 || results[svcaccess.LoginInactive] != 1 {
		t.Errorf("journal sign-ins = %v", results)
	}
	if strings.Contains(rec.Body.String(), tok.RefreshToken) || strings.Contains(rec.Body.String(), created.Secret) {
		t.Error("the journal holds a credential")
	}
}
