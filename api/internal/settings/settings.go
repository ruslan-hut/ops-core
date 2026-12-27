// Package settings owns runtime-adjustable configuration — the handful of
// values an admin must be able to change without a redeploy.
//
// Everything here could have lived in config.yml. It doesn't, because each
// value needs to change while the system is running: the welcome-mail
// switch is used to rehearse a 1C import without emailing real people, the
// 1C API key needs rotating without a deploy pipeline run, and the
// bot-guide (switch, Anthropic key, model, limits) is run by an admin from
// the Integrations screen rather than by CI secrets.
//
// Stored as a single document (`app_settings`, _id "current") and cached in
// an atomic.Pointer so the per-request read on the ingest hot path is a
// pointer load rather than a database round-trip.
package settings

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
)

// docID is the single-document key, mirroring the process_map convention.
const docID = "current"

// APIKeyLen is the length of a generated 1C key. Comfortably above
// httpx.MinAPIKeyLen, and generated rather than operator-chosen because
// this key is the entire perimeter on a public write endpoint.
const APIKeyLen = 32

// ReloadInterval covers drift from writes this process didn't make.
const ReloadInterval = 5 * time.Minute

// Settings is the persisted document.
type Settings struct {
	ID string `bson:"_id"`

	// OneCAPIKey is the shared secret 1C sends as X-API-Key. Empty means
	// the integration is closed — there is deliberately no separate
	// "enabled" flag, so there's one source of truth rather than two that
	// can disagree.
	OneCAPIKey       string    `bson:"onec_api_key"`
	OneCKeyRotatedAt time.Time `bson:"onec_key_rotated_at,omitempty"`
	OneCKeyRotatedBy string    `bson:"onec_key_rotated_by,omitempty"`

	// WorkstationAPIKey is the shared secret the cleanup script on the
	// office PCs sends as X-API-Key with its run reports (package
	// workstations). A key of its own: it sits in a config file a PC's user
	// can read, so it must open nothing but that one write. TRANSITIONAL: one
	// key shared by every PC until the API registers each PC with its own.
	WorkstationAPIKey       string    `bson:"workstation_api_key,omitempty"`
	WorkstationKeyRotatedAt time.Time `bson:"workstation_key_rotated_at,omitempty"`
	WorkstationKeyRotatedBy string    `bson:"workstation_key_rotated_by,omitempty"`

	// OneCAuditRunnerAPIKey is the shared secret the server-side wrapper of
	// the 1C audit agent sends as X-API-Key when it logs a run (package
	// onecaudit). It opens nothing but that one write. The run is written as
	// OneCAuditRunnerEmail, which must name an active agent's account.
	OneCAuditRunnerAPIKey       string    `bson:"onec_audit_runner_api_key,omitempty"`
	OneCAuditRunnerKeyRotatedAt time.Time `bson:"onec_audit_runner_key_rotated_at,omitempty"`
	OneCAuditRunnerKeyRotatedBy string    `bson:"onec_audit_runner_key_rotated_by,omitempty"`
	OneCAuditRunnerEmail        string    `bson:"onec_audit_runner_email,omitempty"`

	// OneCWelcomeMail controls whether provisioning a new account emails
	// its credentials. Defaults to false so a first import can be
	// rehearsed against real data without mailing anyone.
	OneCWelcomeMail bool `bson:"onec_welcome_mail"`

	// AI assistant (package ai). The Anthropic key is write-only from the
	// admin screen, like the 1C key: no endpoint returns it. AIEnabled is
	// the admin's switch; the module is live only with a key set as well.
	AIEnabled      bool   `bson:"ai_enabled"`
	AIAPIKey       string `bson:"ai_api_key,omitempty"`
	AIDefaultModel string `bson:"ai_default_model,omitempty"`
	// AIHourlyLimit caps AI requests per person per rolling hour; 0 = the
	// ai package's default.
	AIHourlyLimit int       `bson:"ai_hourly_limit,omitempty"`
	AIKeySetAt    time.Time `bson:"ai_key_set_at,omitempty"`
	AIKeySetBy    string    `bson:"ai_key_set_by,omitempty"`
	// Guide is the bot-guide «Мозок» runtime: on/off, model, loop limits
	// and the instruction override. Zero limits mean "engine default"; the
	// Anthropic key is the AI module's.
	Guide Guide `bson:"guide"`

	// Telegram — the bot's behaviour an admin changes at runtime.
	Telegram Telegram `bson:"telegram"`

	// MCP — the opt-in tool groups an admin switches at runtime.
	MCP MCP `bson:"mcp"`

	// Mail — outgoing mail an admin sets up at runtime.
	Mail Mail `bson:"mail"`

	UpdatedAt time.Time `bson:"updated_at,omitempty"`
	UpdatedBy string    `bson:"updated_by,omitempty"`
}

// Telegram overrides the bot's behaviour settings from the server
// configuration (telegram.* in yaml). A nil field follows the configuration;
// the token stays there, since the bot connects with it at start.
type Telegram struct {
	// MentionPush copies every @-mention into the person's Telegram.
	MentionPush *bool `bson:"mention_push,omitempty"`
	// QuietFrom / QuietTo bound the local-time do-not-disturb window for
	// event-driven pushes; equal hours switch it off.
	QuietFrom *int `bson:"quiet_from,omitempty"`
	QuietTo   *int `bson:"quiet_to,omitempty"`
}

// Custom reports whether any setting departs from the configuration.
func (t Telegram) Custom() bool {
	return t.MentionPush != nil || t.QuietFrom != nil || t.QuietTo != nil
}

// Resolve returns the settings in force: each override, else the configured
// default.
func (t Telegram) Resolve(mentionPush bool, quietFrom, quietTo int) (bool, int, int) {
	if t.MentionPush != nil {
		mentionPush = *t.MentionPush
	}
	if t.QuietFrom != nil {
		quietFrom = *t.QuietFrom
	}
	if t.QuietTo != nil {
		quietTo = *t.QuietTo
	}
	return mentionPush, quietFrom, quietTo
}

// MCPGroups are the MCP endpoint's opt-in tool groups.
type MCPGroups struct {
	WorkTasks      bool
	WorkTasksWrite bool
	Materials      bool
	MaterialsWrite bool
	GraphWrite     bool
}

// MCP overrides the tool groups from the server configuration (mcp.* in
// yaml); a nil field follows it. The endpoint's own switch stays there: it
// mounts the route, OAuth and the graph index at start.
type MCP struct {
	WorkTasks      *bool `bson:"work_tasks,omitempty"`
	WorkTasksWrite *bool `bson:"work_tasks_write,omitempty"`
	Materials      *bool `bson:"materials,omitempty"`
	MaterialsWrite *bool `bson:"materials_write,omitempty"`
	GraphWrite     *bool `bson:"graph_write,omitempty"`
}

// Custom reports whether any group departs from the configuration.
func (m MCP) Custom() bool {
	return m.WorkTasks != nil || m.WorkTasksWrite != nil || m.Materials != nil || m.MaterialsWrite != nil || m.GraphWrite != nil
}

// Resolve returns the groups in force: each override, else the default.
func (m MCP) Resolve(d MCPGroups) MCPGroups {
	pick := func(o *bool, def bool) bool {
		if o != nil {
			return *o
		}
		return def
	}
	return MCPGroups{
		WorkTasks:      pick(m.WorkTasks, d.WorkTasks),
		WorkTasksWrite: pick(m.WorkTasksWrite, d.WorkTasksWrite),
		Materials:      pick(m.Materials, d.Materials),
		MaterialsWrite: pick(m.MaterialsWrite, d.MaterialsWrite),
		GraphWrite:     pick(m.GraphWrite, d.GraphWrite),
	}
}

// Mail overrides outgoing mail from the server configuration (mailer.* in
// yaml); a nil field or an empty key follows it. The key is write-only: no
// read path returns it.
type Mail struct {
	Enabled     *bool     `bson:"enabled,omitempty"`
	SenderEmail *string   `bson:"sender_email,omitempty"`
	SenderName  *string   `bson:"sender_name,omitempty"`
	ReplyTo     *string   `bson:"reply_to,omitempty"`
	APIKey      string    `bson:"api_key,omitempty"`
	KeySetAt    time.Time `bson:"key_set_at,omitempty"`
	KeySetBy    string    `bson:"key_set_by,omitempty"`
}

// Custom reports whether anything departs from the configuration.
func (m Mail) Custom() bool {
	return m.Enabled != nil || m.SenderEmail != nil || m.SenderName != nil || m.ReplyTo != nil || m.APIKey != ""
}

// Resolve lays the overrides over the configured mailer settings.
func (m Mail) Resolve(d mailer.Config) mailer.Config {
	if m.Enabled != nil {
		d.Enabled = *m.Enabled
	}
	if m.SenderEmail != nil {
		d.SenderEmail = *m.SenderEmail
	}
	if m.SenderName != nil {
		d.SenderName = *m.SenderName
	}
	if m.ReplyTo != nil {
		d.ReplyTo = *m.ReplyTo
	}
	if m.APIKey != "" {
		d.APIKey = m.APIKey
	}
	return d
}

// Guide is the bot-guide block of the settings document. It holds no key:
// the guide uses the AI module's (AIAPIKey), so there is one Anthropic key
// for the whole system. Model empty = the AI module's default.
type Guide struct {
	Enabled       bool   `bson:"enabled"`
	Model         string `bson:"model,omitempty"`
	MaxTurns      int    `bson:"max_turns,omitempty"`
	MaxIterations int    `bson:"max_iterations,omitempty"`
	TimeoutSec    int    `bson:"timeout_sec,omitempty"`

	// Prompt overrides the shipped Мозок instruction file; empty = file.
	Prompt      string    `bson:"prompt,omitempty"`
	PromptSetAt time.Time `bson:"prompt_set_at,omitempty"`
	PromptSetBy string    `bson:"prompt_set_by,omitempty"`
}

// GuidePatch carries the guide fields an admin changed; nil = untouched.
// The key has its own setter so it never rides along with a toggle.
type GuidePatch struct {
	Enabled       *bool
	Model         *string
	MaxTurns      *int
	MaxIterations *int
	TimeoutSec    *int
}

// Store reads and caches the settings document.
type Store struct {
	coll     *mongo.Collection
	versions *mongo.Collection // guide_prompt_versions
	cur      atomic.Pointer[Settings]
	// write serialises read-modify-write cycles within this process.
	write sync.Mutex
}

func NewStore(db *mongo.Database) *Store {
	s := &Store{coll: db.Collection("app_settings"), versions: db.Collection("guide_prompt_versions")}
	// Publish a closed-by-default value so Current() is safe before the
	// first Load, and so a Load failure at boot can't leave the ingest
	// endpoints open.
	s.cur.Store(&Settings{ID: docID})
	return s
}

// Load reads the document, creating a closed default if it doesn't exist,
// and publishes it to the cache.
func (s *Store) Load(ctx context.Context) error {
	var doc Settings
	err := s.coll.FindOne(ctx, bson.M{"_id": docID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		doc = Settings{ID: docID, OneCWelcomeMail: false, UpdatedAt: time.Now().UTC()}
		if _, insErr := s.coll.InsertOne(ctx, doc); insErr != nil {
			// A concurrent boot may have won the race; re-read rather
			// than failing.
			if reErr := s.coll.FindOne(ctx, bson.M{"_id": docID}).Decode(&doc); reErr != nil {
				return insErr
			}
		}
		s.cur.Store(&doc)
		return nil
	}
	if err != nil {
		return err
	}
	s.cur.Store(&doc)
	return nil
}

// Run reloads periodically until ctx is cancelled.
func (s *Store) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = ReloadInterval
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Load(ctx); err != nil {
				slog.Error("settings.reload_failed", "err", err)
			}
		}
	}
}

// Current returns the cached settings. Never nil.
func (s *Store) Current() Settings { return *s.cur.Load() }

// OneCAPIKey is the getter handed to httpx.RequireAPIKey. Passing the
// function rather than the value is what makes rotation take effect on the
// next request instead of the next restart.
func (s *Store) OneCAPIKey() string { return s.cur.Load().OneCAPIKey }

// WorkstationAPIKey is the getter handed to httpx.RequireAPIKey on the
// workstation reports route.
func (s *Store) WorkstationAPIKey() string { return s.cur.Load().WorkstationAPIKey }

// OneCAuditRunnerAPIKey is the getter handed to httpx.RequireAPIKey on the
// 1C audit run wrapper's route.
func (s *Store) OneCAuditRunnerAPIKey() string { return s.cur.Load().OneCAuditRunnerAPIKey }

// OneCAuditRunnerEmail is the account the run wrapper writes as; "" = unset.
func (s *Store) OneCAuditRunnerEmail() string { return s.cur.Load().OneCAuditRunnerEmail }

// SetOneCAuditRunnerEmail stores the run wrapper's account ("" unsets it).
func (s *Store) SetOneCAuditRunnerEmail(ctx context.Context, email, actor string) error {
	return s.update(ctx, actor, bson.M{"onec_audit_runner_email": email})
}

// WelcomeMailEnabled reports whether provisioning should email credentials.
func (s *Store) WelcomeMailEnabled() bool { return s.cur.Load().OneCWelcomeMail }

// SetWelcomeMail flips the welcome-mail switch.
func (s *Store) SetWelcomeMail(ctx context.Context, on bool, actor string) error {
	return s.update(ctx, actor, bson.M{"onec_welcome_mail": on})
}

// GuideSettings returns the cached bot-guide block. The engine reads it on
// every question, so a change in the UI applies to the next message.
func (s *Store) GuideSettings() Guide { return s.cur.Load().Guide }

// MailSettings returns outgoing mail's runtime overrides.
func (s *Store) MailSettings() Mail { return s.cur.Load().Mail }

// SetMail replaces the mail overrides except the key, which only SetMailKey
// writes; reset drops the key too.
func (s *Store) SetMail(ctx context.Context, m Mail, reset bool, actor string) error {
	fields := bson.M{
		"mail.enabled":      m.Enabled,
		"mail.sender_email": m.SenderEmail,
		"mail.sender_name":  m.SenderName,
		"mail.reply_to":     m.ReplyTo,
	}
	if reset {
		fields["mail.api_key"] = ""
		fields["mail.key_set_at"] = time.Time{}
		fields["mail.key_set_by"] = ""
	}
	return s.update(ctx, actor, fields)
}

// SetMailKey stores the Brevo key override; "" returns to the configured key.
func (s *Store) SetMailKey(ctx context.Context, key, actor string) error {
	fields := bson.M{"mail.api_key": key, "mail.key_set_at": time.Time{}, "mail.key_set_by": ""}
	if key != "" {
		fields["mail.key_set_at"] = time.Now().UTC()
		fields["mail.key_set_by"] = actor
	}
	return s.update(ctx, actor, fields)
}

// MCPSettings returns the tool groups' runtime overrides.
func (s *Store) MCPSettings() MCP { return s.cur.Load().MCP }

// SetMCP replaces the tool groups' overrides; the zero value returns every
// group to the configuration.
func (s *Store) SetMCP(ctx context.Context, m MCP, actor string) error {
	return s.update(ctx, actor, bson.M{"mcp": m})
}

// TelegramSettings returns the bot's runtime overrides.
func (s *Store) TelegramSettings() Telegram { return s.cur.Load().Telegram }

// SetTelegram replaces the bot's overrides; the zero value returns every
// setting to the configuration.
func (s *Store) SetTelegram(ctx context.Context, t Telegram, actor string) error {
	return s.update(ctx, actor, bson.M{"telegram": t})
}

// SetGuide applies a guide patch.
func (s *Store) SetGuide(ctx context.Context, p GuidePatch, actor string) error {
	fields := bson.M{}
	if p.Enabled != nil {
		fields["guide.enabled"] = *p.Enabled
	}
	if p.Model != nil {
		fields["guide.model"] = *p.Model
	}
	if p.MaxTurns != nil {
		fields["guide.max_turns"] = *p.MaxTurns
	}
	if p.MaxIterations != nil {
		fields["guide.max_iterations"] = *p.MaxIterations
	}
	if p.TimeoutSec != nil {
		fields["guide.timeout_sec"] = *p.TimeoutSec
	}
	if len(fields) == 0 {
		return nil
	}
	return s.update(ctx, actor, fields)
}

// SetGuidePrompt stores the instruction override ("" reverts to the
// shipped file) and records the change in the version history. The
// setting is written first: a history entry must never describe a change
// that did not happen. A failed history write is returned as
// ErrHistoryNotRecorded with the setting already applied.
func (s *Store) SetGuidePrompt(ctx context.Context, text, note, restoredFrom, actor string) error {
	now := time.Now().UTC()
	if err := s.update(ctx, actor, bson.M{
		"guide.prompt":        text,
		"guide.prompt_set_at": now,
		"guide.prompt_set_by": actor,
	}); err != nil {
		return err
	}
	v := PromptVersion{At: now, By: actor, Action: PromptSaved, Text: text, Note: note, RestoredFrom: restoredFrom}
	if text == "" {
		v.Action = PromptReverted
	}
	if err := s.appendPromptVersion(ctx, v); err != nil {
		slog.Error("settings.prompt_history_failed", "actor", actor, "err", err)
		return ErrHistoryNotRecorded
	}
	return nil
}

// ErrHistoryNotRecorded — the prompt change applied, its history entry did
// not persist.
var ErrHistoryNotRecorded = errors.New("settings: prompt saved, history entry not recorded")

// RotateOneCKey generates a fresh key, stores it, and returns the plaintext
// exactly once — the same show-once contract as an admin-issued password.
// No read path ever returns it again.
//
// Rotation invalidates the previous key immediately; there is no overlap
// window, so 1C must be updated in the same sitting.
func (s *Store) RotateOneCKey(ctx context.Context, actor string) (string, error) {
	key, err := auth.GeneratePassword(APIKeyLen)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	if err := s.update(ctx, actor, bson.M{
		"onec_api_key":        key,
		"onec_key_rotated_at": now,
		"onec_key_rotated_by": actor,
	}); err != nil {
		return "", err
	}
	slog.Warn("settings.onec_key_rotated", "actor", actor)
	return key, nil
}

// RotateWorkstationKey is RotateOneCKey for the workstation reports key.
func (s *Store) RotateWorkstationKey(ctx context.Context, actor string) (string, error) {
	key, err := auth.GeneratePassword(APIKeyLen)
	if err != nil {
		return "", err
	}
	if err := s.update(ctx, actor, bson.M{
		"workstation_api_key":        key,
		"workstation_key_rotated_at": time.Now().UTC(),
		"workstation_key_rotated_by": actor,
	}); err != nil {
		return "", err
	}
	slog.Warn("settings.workstation_key_rotated", "actor", actor)
	return key, nil
}

// RotateOneCAuditRunnerKey is RotateOneCKey for the 1C audit run wrapper's key.
func (s *Store) RotateOneCAuditRunnerKey(ctx context.Context, actor string) (string, error) {
	key, err := auth.GeneratePassword(APIKeyLen)
	if err != nil {
		return "", err
	}
	if err := s.update(ctx, actor, bson.M{
		"onec_audit_runner_api_key":        key,
		"onec_audit_runner_key_rotated_at": time.Now().UTC(),
		"onec_audit_runner_key_rotated_by": actor,
	}); err != nil {
		return "", err
	}
	slog.Warn("settings.onec_audit_runner_key_rotated", "actor", actor)
	return key, nil
}

// SetAIKey stores (or, when empty, clears) the Anthropic API key.
func (s *Store) SetAIKey(ctx context.Context, key, actor string) error {
	if err := s.update(ctx, actor, bson.M{
		"ai_api_key":    key,
		"ai_key_set_at": time.Now().UTC(),
		"ai_key_set_by": actor,
	}); err != nil {
		return err
	}
	slog.Warn("settings.ai_key_changed", "actor", actor, "cleared", key == "")
	return nil
}

// SetAIOptions updates the AI switch, default model and/or hourly limit;
// nil leaves a field as it is.
func (s *Store) SetAIOptions(ctx context.Context, enabled *bool, defaultModel *string, hourlyLimit *int, actor string) error {
	fields := bson.M{}
	if enabled != nil {
		fields["ai_enabled"] = *enabled
	}
	if defaultModel != nil {
		fields["ai_default_model"] = *defaultModel
	}
	if hourlyLimit != nil {
		fields["ai_hourly_limit"] = *hourlyLimit
	}
	if len(fields) == 0 {
		return nil
	}
	return s.update(ctx, actor, fields)
}

// update applies a $set and refreshes the cache from the written document,
// so the in-memory value can never claim a change that didn't persist.
func (s *Store) update(ctx context.Context, actor string, fields bson.M) error {
	s.write.Lock()
	defer s.write.Unlock()

	fields["updated_at"] = time.Now().UTC()
	fields["updated_by"] = actor

	var doc Settings
	err := s.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": docID},
		bson.M{"$set": fields, "$setOnInsert": bson.M{"_id": docID}},
		options.FindOneAndUpdate().
			SetUpsert(true).
			SetReturnDocument(options.After),
	).Decode(&doc)
	if err != nil {
		return err
	}
	s.cur.Store(&doc)
	return nil
}
