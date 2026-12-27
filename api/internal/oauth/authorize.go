package oauth

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/svcaccess"
)

// authzParams is everything the client sent to /authorize, echoed through
// the login form as hidden fields so the POST carries the full request.
type authzParams struct {
	ResponseType string
	ClientID     string
	RedirectURI  string
	State        string
	Challenge    string
	Method       string
	Scope        string
	Resource     string
	Nonce        string
}

func readAuthzParams(get func(string) string) authzParams {
	return authzParams{
		ResponseType: get("response_type"),
		ClientID:     get("client_id"),
		RedirectURI:  get("redirect_uri"),
		State:        get("state"),
		Challenge:    get("code_challenge"),
		Method:       get("code_challenge_method"),
		Scope:        get("scope"),
		Resource:     get("resource"),
		Nonce:        get("nonce"),
	}
}

// validateAuthz checks the request against the registered client. A bad
// client_id or redirect_uri renders an error page and never redirects
// (RFC 6749 §4.1.2.1 — redirecting to an unvalidated URI is an open
// redirect); every later problem redirects back with an error code.
//
// A service client (svc non-nil) is looked up first: its redirect URIs are
// matched exactly and its request must ask for openid.
func (h *Handler) validateAuthz(w http.ResponseWriter, r *http.Request, p authzParams) (Client, *svcaccess.Service, bool) {
	svc, err := h.serviceClient(r, p.ClientID)
	if err != nil {
		h.renderFatal(w, "Сервіс тимчасово недоступний. Спробуйте пізніше.")
		return Client{}, nil, false
	}
	if svc != nil {
		if !svc.Active {
			h.renderFatal(w, "Вхід до цього сервісу вимкнено.")
			return Client{}, nil, false
		}
		if !svc.HasRedirect(p.RedirectURI) {
			h.renderFatal(w, "Адреса повернення не збігається із зареєстрованою для цього застосунку.")
			return Client{}, nil, false
		}
		if !h.checkCodeRequest(w, r, p) {
			return Client{}, nil, false
		}
		if !hasScope(p.Scope, "openid") {
			h.redirectError(w, r, p, "invalid_scope", "scope must include openid")
			return Client{}, nil, false
		}
		return Client{ID: svc.ID, Name: svc.Name, RedirectURIs: svc.RedirectURIs}, svc, true
	}
	if !h.cfg.MCP.Enabled {
		// Mounted for services only: an MCP client has nothing to connect to.
		h.renderFatal(w, "Невідомий застосунок (client_id не зареєстровано).")
		return Client{}, nil, false
	}
	client, err := h.clients.Get(r.Context(), p.ClientID)
	if err != nil {
		if errors.Is(err, ErrClientNotFound) {
			h.renderFatal(w, "Невідомий застосунок (client_id не зареєстровано).")
		} else {
			h.renderFatal(w, "Сервіс тимчасово недоступний. Спробуйте пізніше.")
		}
		return Client{}, nil, false
	}
	registered := false
	for _, u := range client.RedirectURIs {
		if u == p.RedirectURI {
			registered = true
			break
		}
	}
	if !registered || !validRedirectURI(p.RedirectURI, h.cfg.MCP.OAuthRedirectHosts) {
		h.renderFatal(w, "Адреса повернення не збігається із зареєстрованою для цього застосунку.")
		return Client{}, nil, false
	}
	if !h.checkCodeRequest(w, r, p) {
		return Client{}, nil, false
	}
	return client, nil, true
}

// checkCodeRequest holds every client to response_type=code with PKCE S256.
// For a public client the verifier is the only thing binding the token
// exchange to the party that started the flow; a service has a secret as
// well, and PKCE still keeps a code caught on its way back useless.
func (h *Handler) checkCodeRequest(w http.ResponseWriter, r *http.Request, p authzParams) bool {
	if p.ResponseType != "code" {
		h.redirectError(w, r, p, "unsupported_response_type", "only response_type=code is supported")
		return false
	}
	if p.Challenge == "" || p.Method != "S256" {
		h.redirectError(w, r, p, "invalid_request", "PKCE with code_challenge_method=S256 is required")
		return false
	}
	return true
}

// hasScope reports whether a space-separated scope list names want.
func hasScope(scope, want string) bool {
	for _, s := range strings.Fields(scope) {
		if s == want {
			return true
		}
	}
	return false
}

// AuthorizePage is GET /oauth/authorize: validate the request and show the
// OpsCore login form.
func (h *Handler) AuthorizePage(w http.ResponseWriter, r *http.Request) {
	p := readAuthzParams(r.URL.Query().Get)
	client, svc, ok := h.validateAuthz(w, r, p)
	if !ok {
		return
	}
	h.renderForm(w, client, svc != nil, p, "", "")
}

// AuthorizeSubmit is POST /oauth/authorize: verify the user's ordinary
// OpsCore credentials (same bcrypt check and lockout as /auth/login) and
// redirect back to the client with a single-use code.
func (h *Handler) AuthorizeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderFatal(w, "Некоректний запит.")
		return
	}
	p := readAuthzParams(r.PostForm.Get)
	client, svc, ok := h.validateAuthz(w, r, p)
	if !ok {
		return
	}
	isSvc := svc != nil

	email := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	password := r.PostForm.Get("password")
	if email == "" || password == "" {
		h.renderForm(w, client, isSvc, p, email, "Вкажіть email і пароль.")
		return
	}
	if locked, _ := h.lockout.Check(email); locked {
		h.renderForm(w, client, isSvc, p, email, "Забагато невдалих спроб. Спробуйте пізніше.")
		return
	}
	u, err := h.users.FindByEmail(r.Context(), email)
	if err != nil {
		h.lockout.RecordFail(email)
		// Same message for unknown email and wrong password — no account
		// enumeration through the OAuth form either.
		h.renderForm(w, client, isSvc, p, email, "Невірний email або пароль.")
		return
	}
	if err := auth.VerifyPassword(u.PinHash, password); err != nil {
		h.lockout.RecordFail(email)
		if isSvc {
			h.recordLogin(r, svc.ID, u, svcaccess.LoginBadPassword)
		}
		h.renderForm(w, client, isSvc, p, email, "Невірний email або пароль.")
		return
	}
	h.lockout.Reset(email)
	if isSvc {
		h.serviceLogin(w, r, p, svc, u)
		return
	}
	if !u.CanLogin() {
		h.renderForm(w, client, isSvc, p, email, "Обліковий запис деактивований. Зверніться до адміністратора.")
		return
	}
	if u.MustChangePassword {
		// Tokens minted now would carry the mcp claim and be blocked by
		// RequirePasswordChanged anyway — tell the person up front.
		h.renderForm(w, client, isSvc, p, email, "Спершу змініть тимчасовий пароль в OpsCore, потім поверніться сюди.")
		return
	}

	code := h.codes.issue(authCode{
		clientID:    p.ClientID,
		redirectURI: p.RedirectURI,
		challenge:   p.Challenge,
		userID:      u.ID,
	})
	if code == "" {
		h.renderFatal(w, "Сервіс тимчасово недоступний. Спробуйте пізніше.")
		return
	}
	h.redirectBack(w, r, p, url.Values{"code": {code}})
}

// redirectBack sends the browser to the client's redirect URI with the
// given params plus state, preserving any query the URI already carries.
func (h *Handler) redirectBack(w http.ResponseWriter, r *http.Request, p authzParams, params url.Values) {
	target, err := url.Parse(p.RedirectURI)
	if err != nil {
		h.renderFatal(w, "Некоректна адреса повернення.")
		return
	}
	q := target.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	if p.State != "" {
		q.Set("state", p.State)
	}
	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func (h *Handler) redirectError(w http.ResponseWriter, r *http.Request, p authzParams, code, desc string) {
	h.redirectBack(w, r, p, url.Values{"error": {code}, "error_description": {desc}})
}

// --- login page ---------------------------------------------------------

// accessText names what an MCP token can do on this server — the consent
// page must not advertise less than the token will be able to do.
func (h *Handler) accessText() string {
	switch {
	case h.cfg.MCP.WorkTasks && h.cfg.MCP.WorkTasksWrite:
		return "граф відповідальності, документи, а також перегляд, створення й зміна ваших задач з вашими правами"
	case h.cfg.MCP.WorkTasks:
		return "граф відповідальності, документи та перегляд ваших задач"
	default:
		return "граф відповідальності та документи, лише читання"
	}
}

type formData struct {
	Company    string // the company name under the logo; empty = a neutral tagline
	ClientName string
	// ReturnHost is where the access actually goes. The name above is whatever
	// the client registered itself as, anyone can call themselves "Claude"; the
	// host is the one thing here the client can't pretend about.
	ReturnHost string
	Access     string
	Email      string
	Error      string
	Fatal      bool
	// Service is a sign-in to one of the company's services, not an MCP
	// connection: the page says so and asks for no access.
	Service bool
	Hidden  map[string]string
}

func (h *Handler) renderForm(w http.ResponseWriter, client Client, service bool, p authzParams, email, errMsg string) {
	name := client.Name
	if name == "" {
		name = "Зовнішній застосунок"
	}
	data := formData{
		ClientName: name,
		ReturnHost: returnHost(p.RedirectURI),
		Access:     h.accessText(),
		Email:      email,
		Error:      errMsg,
		Service:    service,
		Hidden: map[string]string{
			"response_type":         p.ResponseType,
			"client_id":             p.ClientID,
			"redirect_uri":          p.RedirectURI,
			"state":                 p.State,
			"code_challenge":        p.Challenge,
			"code_challenge_method": p.Method,
			"scope":                 p.Scope,
			"resource":              p.Resource,
			"nonce":                 p.Nonce,
		},
	}
	h.writeLoginPage(w, http.StatusOK, data)
}

// returnHost names where a redirect URI leads, for a person to read. The URI has
// passed validRedirectURI by now, so it parses; on the loopback the "site" is the
// person's own computer.
func returnHost(redirectURI string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (h *Handler) renderFatal(w http.ResponseWriter, msg string) {
	h.writeLoginPage(w, http.StatusBadRequest, formData{Error: msg, Fatal: true})
}

func (h *Handler) writeLoginPage(w http.ResponseWriter, status int, data formData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// A password form must not sit in someone's frame. No form-action here: it
	// also binds the redirect after submit, which goes to the client's own site.
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	data.Company = h.cfg.CompanyName
	_ = loginTmpl.Execute(w, data)
}

// The logo and the tab icon are web/public/apple-touch-icon.png scaled down,
// carried in the binary and inlined so the page asks for nothing else.
var (
	//go:embed assets/logo.png
	logoPNG []byte
	//go:embed assets/favicon.png
	faviconPNG []byte
)

func pngDataURL(b []byte) func() template.URL {
	u := template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(b))
	return func() template.URL { return u }
}

// loginTmpl is a deliberately self-contained page: the OAuth flow must not
// depend on the Angular bundle, and html/template escaping covers every
// client-controlled value. It looks like the web login screen; the colours,
// radii and shadows are copies of the values in web/src/ui/tokens.css.
var loginTmpl = template.Must(template.New("login").Funcs(template.FuncMap{
	"logo":    pngDataURL(logoPNG),
	"favicon": pngDataURL(faviconPNG),
}).Parse(`<!doctype html>
<html lang="uk">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>OpsCore — вхід</title>
<link rel="icon" type="image/png" href="{{favicon}}">
<style>
:root {
  color-scheme: light dark;
  --surface-canvas: #FAFAF7; --surface-raised: #FFFFFF;
  --border-subtle: #E8E6E0; --border-strong: #CFCCC4;
  --text-primary: #1A1814; --text-secondary: #5C5852; --text-muted: #8A857C;
  --accent: #B8541F; --accent-hover: #A04818; --accent-soft: rgba(184,84,31,.10); --accent-fg: #FFFFFF;
  --error-bg: #F4D9D9; --error-fg: #9C2A2A; --error-border: #E5BCBC;
  --radius-md: 8px; --radius-lg: 14px;
  --shadow-2: 0 2px 4px rgba(26,24,20,.05), 0 4px 8px rgba(26,24,20,.08);
  --shadow-3: 0 8px 16px rgba(26,24,20,.10), 0 4px 8px rgba(26,24,20,.06);
}
@media (prefers-color-scheme: dark) {
  :root {
    --surface-canvas: #0E0F11; --surface-raised: #16181B;
    --border-subtle: #26292E; --border-strong: #3A3E44;
    --text-primary: #EDEAE3; --text-secondary: #A4A099; --text-muted: #6E6A63;
    --accent: #E8743A; --accent-hover: #F18A55; --accent-soft: rgba(232,116,58,.16); --accent-fg: #0E0F11;
    --error-bg: #3A1E1E; --error-fg: #E89A9A; --error-border: #5A2D2D;
    --shadow-2: inset 0 0 0 1px var(--border-strong), 0 4px 12px rgba(0,0,0,.45);
    --shadow-3: inset 0 0 0 1px var(--border-strong), 0 12px 24px rgba(0,0,0,.55);
  }
}
*, *::before, *::after { box-sizing: border-box; }
body { position: relative; margin: 0; min-height: 100vh; min-height: 100dvh;
  display: grid; grid-template-columns: minmax(0, 1fr); align-content: center; justify-items: center;
  gap: 2rem; padding: 2rem 1.25rem;
  font-family: Montserrat, Arial, sans-serif; line-height: 1.5;
  background: var(--surface-canvas); color: var(--text-primary); }
.bg, .grain { position: absolute; inset: 0; pointer-events: none; }
.bg { background:
    radial-gradient(680px 480px at 18% 28%, var(--accent-soft), transparent 70%),
    radial-gradient(420px 320px at 85% 80%, var(--accent-soft), transparent 70%); }
.grain { opacity: .04; mix-blend-mode: soft-light;
  background-image: url("data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' width='180' height='180'><filter id='n'><feTurbulence type='fractalNoise' baseFrequency='0.85' numOctaves='2' stitchTiles='stitch'/></filter><rect width='100%' height='100%' filter='url(%23n)'/></svg>"); }
header, main { position: relative; width: 100%; max-width: 380px; }
.brand { display: flex; align-items: center; gap: 1rem; }
.brand img { flex-shrink: 0; width: 64px; height: 64px; border-radius: var(--radius-lg);
  background: var(--surface-raised); border: 1px solid var(--border-subtle); box-shadow: var(--shadow-2); }
.wordmark { font-size: clamp(2rem, 5vw, 3rem); font-weight: 700; line-height: 1; letter-spacing: -.02em; }
.tagline { margin-top: .25rem; font-size: .6875rem; font-weight: 600; letter-spacing: .08em;
  text-transform: uppercase; color: var(--text-muted); }
main { display: flex; flex-direction: column; gap: 1.125rem; padding: 1.75rem; overflow-wrap: anywhere;
  background: var(--surface-raised); border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg); box-shadow: var(--shadow-3); }
@media (min-width: 880px) {
  body { grid-template-columns: 1.1fr 1fr; align-items: center; gap: 4rem; padding: 4rem; }
}
h1, p { margin: 0; }
h1 { font-size: 1.5rem; font-weight: 600; line-height: 1.2; letter-spacing: -.015em; }
.sub { font-size: .9375rem; color: var(--text-secondary); }
/* The return host is what gives an impostor away: it moves to a line of its
   own and breaks only when even a whole line can't hold it. */
.host { padding: .625rem .75rem; font-size: .875rem; border-radius: var(--radius-md); background: var(--accent-soft); }
.host strong { display: inline-block; max-width: 100%; }
form { display: flex; flex-direction: column; gap: 1.125rem; }
label { display: flex; flex-direction: column; gap: .375rem; font-size: .6875rem; font-weight: 600;
  letter-spacing: .08em; text-transform: uppercase; color: var(--text-muted); }
input { width: 100%; height: 44px; padding: 0 .875rem; font: inherit; font-size: 1rem; font-weight: 400;
  letter-spacing: normal; text-transform: none; color: var(--text-primary); background: var(--surface-canvas);
  border: 1px solid var(--border-strong); border-radius: var(--radius-md); outline: none; }
input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
button { width: 100%; min-height: 44px; padding: .5rem 1.125rem; font: inherit; font-size: .9375rem;
  font-weight: 500; color: var(--accent-fg); background: var(--accent); border: 1px solid var(--accent);
  border-radius: var(--radius-md); cursor: pointer; }
button:hover { background: var(--accent-hover); border-color: var(--accent-hover); }
button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.error { padding: .625rem .75rem; font-size: .8125rem; border-radius: var(--radius-md);
  background: var(--error-bg); color: var(--error-fg); border: 1px solid var(--error-border); }
.foot { font-size: .8125rem; color: var(--text-secondary); }
</style>
</head>
<body>
<div class="bg" aria-hidden="true"></div>
<div class="grain" aria-hidden="true"></div>
<header class="brand">
<img src="{{logo}}" alt="">
<div><div class="wordmark">OpsCore</div><div class="tagline">{{or .Company "Задачі та процеси"}}</div></div>
</header>
<main>
{{if .Fatal}}
<h1>Не вдалося увійти</h1>
<div class="error">{{.Error}}</div>
<p class="foot">Поверніться до застосунку, з якого ви прийшли, і спробуйте під'єднатися знову.</p>
{{else}}
<h1>Вхід в OpsCore</h1>
{{if .Service}}<p class="sub">Вхід до сервісу <strong>{{.ClientName}}</strong> з вашим обліковим записом OpsCore.</p>
<p class="host">Після входу ви повернетеся на: <strong>{{.ReturnHost}}</strong></p>
{{else}}<p class="sub">Застосунок називає себе <strong>{{.ClientName}}</strong> і запитує доступ до OpsCore (MCP) від вашого імені: {{.Access}}.</p>
<p class="host">Доступ отримає сайт: <strong>{{.ReturnHost}}</strong></p>
{{end}}{{if .Error}}<div class="error">{{.Error}}</div>{{end}}
<form method="post" action="authorize">
{{range $k, $v := .Hidden}}{{if $v}}<input type="hidden" name="{{$k}}" value="{{$v}}">
{{end}}{{end}}<label>Робочий email
<input type="email" name="email" value="{{.Email}}" required autofocus autocomplete="username"></label>
<label>Пароль
<input type="password" name="password" required autocomplete="current-password"></label>
<button type="submit">{{if .Service}}Увійти{{else}}Увійти та дозволити доступ{{end}}</button>
</form>
{{if .Service}}<p class="foot">Доступ до сервісу видає адміністратор OpsCore.</p>
{{else}}<p class="foot">Доступ надається з правами вашого облікового запису. Якщо ви не ініціювали це під'єднання або не знаєте цей сайт — просто закрийте сторінку.</p>
{{end}}{{end}}
</main>
</body>
</html>
`))
