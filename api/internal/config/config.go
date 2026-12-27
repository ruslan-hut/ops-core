// Package config loads OpsCore configuration from a YAML file (with optional
// env-var overrides) using cleanenv. Convention matches evsys-back / DarkBot:
// the binary takes a `-conf` flag, defaulting to `config.yml` in the cwd.
package config

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	Env       string `yaml:"env"        env:"OPSCORE_ENV"        env-default:"local"`
	TimeZone  string `yaml:"time_zone"  env:"OPSCORE_TZ"         env-default:"UTC"`
	PublicURL string `yaml:"public_url" env:"OPSCORE_PUBLIC_URL" env-default:"http://localhost:4200"`
	// ShortURL is the origin of the short-link domain (s.example.com), which
	// redirects to PublicURL keeping the path. Empty: the web app builds
	// short links on its own origin.
	ShortURL string `yaml:"short_url" env:"OPSCORE_SHORT_URL"`

	// CompanyName is shown under the OpsCore name on the sign-in pages, in
	// the app's sidebar and in outgoing mail. Empty: a neutral tagline.
	CompanyName string `yaml:"company_name" env:"OPSCORE_COMPANY_NAME"`

	// LogPath is the base name of the daily log file (api.log →
	// api-YYYY-MM-DD.log, dated in TimeZone); "stdout" disables the file.
	// The in-memory ring behind the admin Logs screen runs either way.
	LogPath          string `yaml:"log_path"           env:"OPSCORE_LOG_PATH"           env-default:"stdout"`
	LogRetentionDays int    `yaml:"log_retention_days" env:"OPSCORE_LOG_RETENTION_DAYS" env-default:"14"`
	LogBuffer        int    `yaml:"log_buffer"         env:"OPSCORE_LOG_BUFFER"         env-default:"5000"`

	Listen struct {
		BindIP      string `yaml:"bind_ip"      env:"OPSCORE_BIND_IP"      env-default:"0.0.0.0"`
		Port        string `yaml:"port"         env:"OPSCORE_PORT"         env-default:"8081"`
		CORSOrigins string `yaml:"cors_origins" env:"OPSCORE_CORS_ORIGINS" env-default:"http://localhost:4200"`
	} `yaml:"listen"`

	JWT struct {
		Secret     string        `yaml:"secret"      env:"OPSCORE_JWT_SECRET"`
		AccessTTL  time.Duration `yaml:"access_ttl"  env:"OPSCORE_JWT_ACCESS_TTL"  env-default:"15m"`
		RefreshTTL time.Duration `yaml:"refresh_ttl" env:"OPSCORE_JWT_REFRESH_TTL" env-default:"720h"`
	} `yaml:"jwt"`

	// OIDC — sign-in to the company's own services through OpsCore (OpenID
	// Connect, internal/oauth + internal/svcaccess). KeyFiles are PEM files of
	// P-256 keys, generated on the server and never in the repo: the first
	// signs the services' tokens (ES256), every one is published at
	// /api/v1/oauth/jwks — add the new key first and keep the old one listed
	// until its tokens expire, that is the rotation. No files: OIDC is off and
	// the OAuth server stays MCP-only. AccessTTL is the life of a service's
	// access token and id_token, which bounds how late a deactivation or a
	// revoked access reaches a running session.
	OIDC struct {
		KeyFiles   []string      `yaml:"key_files"   env:"OPSCORE_OIDC_KEY_FILES"   env-default:""`
		AccessTTL  time.Duration `yaml:"access_ttl"  env:"OPSCORE_OIDC_ACCESS_TTL"  env-default:"15m"`
		RefreshTTL time.Duration `yaml:"refresh_ttl" env:"OPSCORE_OIDC_REFRESH_TTL" env-default:"720h"`
	} `yaml:"oidc"`

	Mongo struct {
		URI      string `yaml:"uri"      env:"OPSCORE_MONGO_URI"      env-default:"mongodb://127.0.0.1:27017"`
		Database string `yaml:"database" env:"OPSCORE_MONGO_DB"       env-default:"opscore"`
	} `yaml:"mongo"`

	Seed struct {
		OnBoot bool `yaml:"on_boot" env:"OPSCORE_SEED_ON_BOOT" env-default:"true"`
		// AdminEmail is consulted by the bootstrap path: when SEED_ON_BOOT
		// is true AND the users collection is empty, the server creates a
		// single admin (system_role=admin, org_role=manager, no process
		// roles) with an auto-generated password logged once. Operator
		// captures the password from the first-boot logs, signs in, and
		// rotates it via the forced password-change flow. Empty value
		// skips the bootstrap with a warning — useful for non-prod
		// environments that aren't ready to commit to an admin email.
		AdminEmail string `yaml:"admin_email" env:"OPSCORE_ADMIN_EMAIL" env-default:""`
		AdminName  string `yaml:"admin_name"  env:"OPSCORE_ADMIN_NAME"  env-default:"OpsCore Admin"`
	} `yaml:"seed"`

	Telegram struct {
		BotToken string `yaml:"bot_token" env:"OPSCORE_TELEGRAM_BOT_TOKEN" env-default:""`
		// MentionPush — when true, every @-mention in a comment or
		// check-in is mirrored to Telegram for the mentioned user
		// (silently skipped when they have no chat linked or paused
		// TG). Default true per COO spec; flip off with
		// OPSCORE_TG_MENTION_PUSH=false without touching the inbox.
		MentionPush bool `yaml:"mention_push" env:"OPSCORE_TG_MENTION_PUSH" env-default:"true"`
		// QuietFrom/QuietTo — local-time hours bounding the
		// do-not-disturb window for event-driven pushes (@mentions).
		// Window may wrap midnight; equal values disable it. Night
		// mentions still land in the in-app inbox and show up in the
		// 08:30 morning digest, so nothing is lost — just deferred.
		QuietFrom int `yaml:"quiet_from" env:"OPSCORE_TG_QUIET_FROM" env-default:"21"`
		QuietTo   int `yaml:"quiet_to"   env:"OPSCORE_TG_QUIET_TO"   env-default:"8"`
	} `yaml:"telegram"`

	Mailer struct {
		Enabled     bool   `yaml:"enabled"      env:"OPSCORE_MAILER_ENABLED"   env-default:"false"`
		Provider    string `yaml:"provider"     env:"OPSCORE_MAILER_PROVIDER"  env-default:"brevo"`
		APIKey      string `yaml:"api_key"      env:"OPSCORE_BREVO_API_KEY"    env-default:""`
		SenderEmail string `yaml:"sender_email" env:"OPSCORE_MAIL_FROM"        env-default:""`
		SenderName  string `yaml:"sender_name"  env:"OPSCORE_MAIL_FROM_NAME"   env-default:"OpsCore"`
		ReplyTo     string `yaml:"reply_to"     env:"OPSCORE_MAIL_REPLY_TO"    env-default:""`
	} `yaml:"mailer"`

	// Sheets — Google Sheets bidirectional sync (Stage-1 integration
	// skeleton). When disabled, the package's Service methods log +
	// return ErrNotConfigured so callers degrade cleanly. Real
	// integration (service-account auth + range read/write) lives in
	// api/internal/sheets/.
	Sheets struct {
		Enabled       bool   `yaml:"enabled"        env:"OPSCORE_SHEETS_ENABLED"       env-default:"false"`
		SpreadsheetID string `yaml:"spreadsheet_id" env:"OPSCORE_SHEETS_SPREADSHEET_ID" env-default:""`
		// Path to a Google service-account JSON keyfile readable by
		// the API process. The file is loaded lazily on first sync;
		// the server doesn't open it at boot.
		CredentialsFile string `yaml:"credentials_file" env:"OPSCORE_SHEETS_CREDENTIALS" env-default:""`
		// SheetTitle is the worksheet (tab) the sync operates on.
		// Defaults to "Tasks". The Service updates the named range in
		// place rather than appending, so a stable title matters.
		SheetTitle string `yaml:"sheet_title" env:"OPSCORE_SHEETS_TITLE" env-default:"Tasks"`
	} `yaml:"sheets"`

	// OneC — 1C accounting CSV import (Stage-1 integration skeleton).
	// The package accepts uploaded CSV via the admin endpoint and
	// dispatches the parsed rows through Importer. Real schema +
	// validation lives in api/internal/onec/.
	PaymentRequests struct {
		// CardKey encrypts card numbers in the payment request mirror: base64
		// of 32 random bytes. It lives here rather than in app_settings so a
		// database dump alone cannot reveal the numbers. Empty means card
		// numbers are not stored at all. Generate: openssl rand -base64 32
		CardKey string `yaml:"card_key" env:"OPSCORE_PAYMENT_CARD_KEY" env-default:""`

		// OneC* reach 1C's HTTP service PaymentRequests, through which the
		// form writes a request for the employee (Basic auth of a service
		// user with the role ИнтеграцияOpsCore). The base is the service
		// root, e.g. https://1c.example.com/base/hs/payment-requests.
		// Empty base: the form is off, the mirror keeps working.
		OneCURL      string        `yaml:"onec_url" env:"OPSCORE_PAYMENT_ONEC_URL" env-default:""`
		OneCUser     string        `yaml:"onec_user" env:"OPSCORE_PAYMENT_ONEC_USER" env-default:""`
		OneCPassword string        `yaml:"onec_password" env:"OPSCORE_PAYMENT_ONEC_PASSWORD" env-default:""`
		OneCTimeout  time.Duration `yaml:"onec_timeout" env:"OPSCORE_PAYMENT_ONEC_TIMEOUT" env-default:"60s"`

		// Check switches on the automatic processing of accepted requests
		// (T22fd2e41): the invoice check when 1C moves a request to
		// ПринятоКОплате, the return to Доработка, the payment in the bank.
		// Needs the 1C address above; off leaves the mirror as it was.
		Check bool `yaml:"check" env:"OPSCORE_PAYMENT_CHECK" env-default:"false"`
		// CheckMode is what the check does with its result (T6e22eacf):
		// "observe" (the default) only records remarks on the request in
		// OpsCore — nothing goes back to 1C and nothing reaches the bank;
		// "act" returns a mismatch to Доработка and sends a match to the bank.
		CheckMode string `yaml:"check_mode" env:"OPSCORE_PAYMENT_CHECK_MODE" env-default:"observe"`
		// Bank* reach the bank gateway's payment endpoints (POST/GET
		// /api/v1/monobank/payments, Bearer API key). An empty URL keeps
		// checked requests waiting before the bank.
		BankURL     string        `yaml:"bank_url" env:"OPSCORE_PAYMENT_BANK_URL" env-default:""`
		BankKey     string        `yaml:"bank_key" env:"OPSCORE_PAYMENT_BANK_KEY" env-default:""`
		BankTimeout time.Duration `yaml:"bank_timeout" env:"OPSCORE_PAYMENT_BANK_TIMEOUT" env-default:"60s"`
		// BankPoll is how often a prepared payment's state is read while no
		// monobank webhook reaches the bank gateway.
		BankPoll time.Duration `yaml:"bank_poll" env:"OPSCORE_PAYMENT_BANK_POLL" env-default:"20m"`
	} `yaml:"payment_requests"`

	// OneCAudit is the «Аудит 1С» section. Its records hold references
	// only (Catalog.Контрагенты:UUID, User:UUID); the web shows the names
	// 1C has for them through onec-mcp's REST resolve endpoint, with
	// OpsCore's MCP key (scope mcp:resolve:refs; URL <onec-mcp>/refs/resolve). An empty URL leaves the UUIDs on screen
	// and the section working.
	OneCAudit struct {
		ResolverURL     string        `yaml:"resolver_url" env:"OPSCORE_ONEC_AUDIT_RESOLVER_URL" env-default:""`
		ResolverKey     string        `yaml:"resolver_key" env:"OPSCORE_ONEC_AUDIT_RESOLVER_KEY" env-default:""`
		ResolverTimeout time.Duration `yaml:"resolver_timeout" env:"OPSCORE_ONEC_AUDIT_RESOLVER_TIMEOUT" env-default:"15s"`
		// RunnerAllowCIDRs limits who may post to the run wrapper's machine
		// route (/integrations/onec-audit/runs), comma-separated like
		// onec.allow_cidrs; empty = no source limit, the key alone. The key
		// and the account the runs are written as live in app_settings.
		RunnerAllowCIDRs string `yaml:"runner_allow_cidrs" env:"OPSCORE_ONEC_AUDIT_RUNNER_ALLOW_CIDRS" env-default:""`
	} `yaml:"onec_audit"`

	Influence struct {
		// PersonalKey encrypts bloggers' delivery details (address, phone,
		// e-mail) in the Marketing section: base64 of 32 random bytes, kept
		// here rather than in app_settings so a database dump alone cannot
		// reveal them. Empty means the details are not stored at all, the
		// same bargain as the card key above.
		// Generate: openssl rand -base64 32
		PersonalKey string `yaml:"personal_key" env:"OPSCORE_INFLUENCE_PERSONAL_KEY" env-default:""`

		// Samples is the product team's own spreadsheet, read-only: the
		// «Є зразок для контенту» column that says a novelty can be shot
		// before it reaches the warehouse (Z13). Empty spreadsheet id or
		// credentials: the sync stays off and the module says so.
		Samples struct {
			SpreadsheetID string `yaml:"spreadsheet_id" env:"OPSCORE_INFLUENCE_SAMPLES_SHEET_ID" env-default:""`
			// SheetTitle is the tab (and optional range) to read, e.g.
			// "Товари" or "Товари!A:Z".
			SheetTitle string `yaml:"sheet_title" env:"OPSCORE_INFLUENCE_SAMPLES_SHEET_TITLE" env-default:""`
			// CredentialsFile is a Google service-account JSON the sheet is
			// shared with, read-only. Falls back to sheets.credentials_file.
			CredentialsFile string `yaml:"credentials_file" env:"OPSCORE_INFLUENCE_SAMPLES_CREDENTIALS" env-default:""`
			// Interval between scheduled reads. The team never named a
			// frequency, so the default is a day plus the screen's button.
			Interval time.Duration `yaml:"interval" env:"OPSCORE_INFLUENCE_SAMPLES_INTERVAL" env-default:"24h"`
		} `yaml:"samples"`

		// BrandPages are the brand's own Instagram pages, without the @: a
		// blogger from Ukraine is expected to tag Main, any other World. Ads
		// store the page itself, so changing one orphans the ads that
		// picked the old value.
		BrandPages struct {
			Main  string `yaml:"main" env:"OPSCORE_INFLUENCE_PAGE_MAIN" env-default:"brand"`
			World string `yaml:"world" env:"OPSCORE_INFLUENCE_PAGE_WORLD" env-default:"brand.world"`
		} `yaml:"brand_pages"`
	} `yaml:"influence"`

	OneC struct {
		Enabled bool `yaml:"enabled" env:"OPSCORE_ONEC_ENABLED" env-default:"false"`
		// Encoding hint for the uploaded CSV. 1C exports default to
		// windows-1251 in the UA market; "utf-8" is the cleanest mode
		// when the source is already converted.
		Encoding string `yaml:"encoding" env:"OPSCORE_ONEC_ENCODING" env-default:"utf-8"`
		// AllowCIDRs optionally restricts which source networks may call
		// the 1C push endpoints (/api/v1/integrations/onec/*), so a leaked
		// API key isn't sufficient on its own. Comma-separated CIDRs or
		// bare addresses, e.g. "203.0.113.7/32,10.0.0.0/8".
		//
		// Empty means any source. That default is deliberate: the 1C box
		// may not have a fixed egress IP, and a half-configured allowlist
		// that silently severs the integration is worse than none.
		//
		// Lives in config rather than app_settings (where the push API key
		// lives) precisely because it can lock the integration out — a typo
		// entered through the admin UI would leave no UI path back.
		//
		// Typed as a comma-separated string rather than a YAML list, like
		// listen.cors_origins: opscore.yml renders every value as a quoted
		// scalar, and `allow_cidrs: ""` cannot unmarshal into a []string.
		// Split with splitCSV at the call site.
		AllowCIDRs string `yaml:"allow_cidrs" env:"OPSCORE_ONEC_ALLOW_CIDRS" env-default:""`
	} `yaml:"onec"`

	// NotionImport — the shared workspace integration secret, now read only
	// by the document portal's page fetch (documents.FetchNotion); the task
	// importer it was named for is gone. Empty degrades explicitly with
	// notion_not_configured. The yaml/env names stay as they are: the key is
	// in /etc/conf/opscore.yml on prod and renaming it buys nothing.
	NotionImport struct {
		Token string `yaml:"token" env:"OPSCORE_NOTION_TOKEN" env-default:""`
	} `yaml:"notion_import"`

	// MCP — the Model Context Protocol endpoint (/api/v1/mcp) serving the
	// responsibility graph to the external "Мозок" agent. On by default —
	// the route needs no other config (callers authenticate with ordinary
	// per-user JWTs) and the index is a cheap in-memory build. Set
	// OPSCORE_MCP_ENABLED=false to keep the route unmounted and skip the
	// index entirely.
	//
	// WorkTasks adds list_work_tasks / get_work_task — live reads of the
	// tasks collection, scoped like GET /tasks. Off by default: the graph
	// tools deliberately never see task bodies (ARCHITECTURE.md, MCP index).
	//
	// WorkTasksWrite adds create/update/move/comment on top of WorkTasks
	// (ignored without it): writes replayed through the tasks handlers as
	// the caller. Off by default.
	//
	// Materials adds list_materials / get_material — portal documents read
	// as the caller through the documents handlers (a restricted section
	// included, exactly as in the UI). MaterialsWrite adds create / update /
	// link_material on top (ignored without it). Both off by default.
	//
	// The five tool-group switches below are the defaults: an admin switches
	// them at runtime on the MCP page (app_settings.mcp), read on every
	// request. Enabled stays here — it mounts the route at start.
	//
	// GraphWrite registers the knowledge-graph write tools (link/unlink,
	// classes, concepts, defects…), replayed through the /graph handlers as
	// the caller; the handlers still require the graph_editor grant.
	//
	// Graph.DriveFolderID / CredentialsFile let the import wizard pull
	// graph.json straight from the architect's Drive folder (shared
	// read-only with the service account). Optional — upload always works.
	// CredentialsFile falls back to Sheets.CredentialsFile.
	MCP struct {
		Enabled        bool `yaml:"enabled"          env:"OPSCORE_MCP_ENABLED"           env-default:"true"`
		WorkTasks      bool `yaml:"work_tasks"       env:"OPSCORE_MCP_WORK_TASKS"        env-default:"false"`
		WorkTasksWrite bool `yaml:"work_tasks_write" env:"OPSCORE_MCP_WORK_TASKS_WRITE"  env-default:"false"`
		Materials      bool `yaml:"materials"        env:"OPSCORE_MCP_MATERIALS"         env-default:"false"`
		MaterialsWrite bool `yaml:"materials_write"  env:"OPSCORE_MCP_MATERIALS_WRITE"   env-default:"false"`
		GraphWrite     bool `yaml:"graph_write"      env:"OPSCORE_MCP_GRAPH_WRITE"       env-default:"false"`
		// OAuthRedirectHosts are the hosts (and their subdomains) an MCP
		// client may name as its https redirect; loopback is always allowed
		// (Claude Code, local inspectors, the Hermes agents). Registration is
		// open, so the redirect host is what decides where a login's code goes.
		OAuthRedirectHosts []string `yaml:"oauth_redirect_hosts" env:"OPSCORE_MCP_OAUTH_REDIRECT_HOSTS" env-default:"claude.ai,claude.com,chatgpt.com"`
		Graph              struct {
			DriveFolderID   string `yaml:"drive_folder_id"  env:"OPSCORE_GRAPH_DRIVE_FOLDER_ID" env-default:""`
			CredentialsFile string `yaml:"credentials_file" env:"OPSCORE_GRAPH_CREDENTIALS"      env-default:""`
		} `yaml:"graph"`
	} `yaml:"mcp"`

	// Guide — the bot-guide «Мозок» behind the Telegram /guide command.
	// Only the Мозок instruction file is config (it ships with the build);
	// the on/off switch, the Anthropic key, the model and the loop limits
	// are runtime settings in app_settings, edited on the admin
	// Integrations screen. Needs mcp.enabled — it drives the same tools.
	Guide struct {
		PromptPath string `yaml:"prompt_path" env:"OPSCORE_GUIDE_PROMPT_PATH" env-default:""`
	} `yaml:"guide"`

	// Miro — REST token behind the document portal's board-preview fetch
	// (documents.FetchMiro). Same contract as NotionImport.Token: empty
	// means the feature degrades explicitly with miro_not_configured, the
	// API never crashes over it.
	Miro struct {
		Token string `yaml:"token" env:"OPSCORE_MIRO_TOKEN" env-default:""`
	} `yaml:"miro"`

	// TimeReport — the working hours the time report's automatic count
	// («В роботі (авто)») runs in, in TimeZone. Days are ISO weekdays,
	// 1 = Monday … 7 = Sunday. A value that doesn't parse falls back to
	// Monday–Friday 9:00–18:00 with a warning at start.
	TimeReport struct {
		WorkStart string `yaml:"work_start" env:"OPSCORE_WORK_START" env-default:"09:00"`
		WorkEnd   string `yaml:"work_end"   env:"OPSCORE_WORK_END"   env-default:"18:00"`
		WorkDays  []int  `yaml:"work_days"  env:"OPSCORE_WORK_DAYS"  env-default:"1,2,3,4,5"`
		// TimerCapHours — the longest span one stopwatch entry records; a
		// longer one is cut to it and marked truncated. The same working day
		// stops every clock started during it at WorkEnd.
		TimerCapHours int `yaml:"timer_cap_hours" env:"OPSCORE_TIMER_CAP_HOURS" env-default:"10"`
	} `yaml:"time_report"`

	// Workstations — the office PCs' cleanup reports (package workstations).
	// The key the script sends lives in app_settings, rotated from the admin
	// console; here only the check's schedule and threshold, and an optional
	// source allowlist like onec.allow_cidrs. Working days are
	// time_report.work_days.
	Workstations struct {
		SilentWorkdays int    `yaml:"silent_workdays" env:"OPSCORE_WS_SILENT_WORKDAYS" env-default:"2"`
		CheckAt        string `yaml:"check_at"        env:"OPSCORE_WS_CHECK_AT"        env-default:"09:00"`
		AllowCIDRs     string `yaml:"allow_cidrs"     env:"OPSCORE_WS_ALLOW_CIDRS"     env-default:""`
	} `yaml:"workstations"`
}

var (
	instance *Config
	once     sync.Once
)

// MustLoad reads the YAML config from path (env vars still win, per cleanenv rules)
// and returns a singleton. Fatal if the file is missing or JWT secret is weak.
func MustLoad(path string) *Config {
	once.Do(func() {
		instance = &Config{}
		if err := cleanenv.ReadConfig(path, instance); err != nil {
			desc, _ := cleanenv.GetDescription(instance, nil)
			log.Fatalf("config %q: %v\n%s", path, err, desc)
		}
		if len(instance.JWT.Secret) < 16 {
			log.Fatalf("config %q: jwt.secret must be set and ≥16 chars", path)
		}
	})
	return instance
}

// Get returns the loaded singleton (call MustLoad first).
func Get() *Config { return instance }

// Validate returns a helpful error describing any invalid fields. Called from
// tests; MustLoad itself logs and exits.
func (c *Config) Validate() error {
	if len(c.JWT.Secret) < 16 {
		return fmt.Errorf("jwt.secret must be ≥16 chars")
	}
	if c.Listen.Port == "" {
		return fmt.Errorf("listen.port must be set")
	}
	if c.Mongo.URI == "" {
		return fmt.Errorf("mongo.uri must be set")
	}
	return nil
}
