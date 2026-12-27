// Package seed owns the first-boot bootstrap that brings a fresh Mongo
// instance up to a usable state: a single admin account so an operator can
// sign in.
//
// The embedded process_map seed was removed with the process-catalog rework:
// the responsibility map is now imported from the company's real sheets via
// /responsibility/*/import, and the legacy `process_map` doc survives only
// as a read-only fallback on databases that already have it. A fresh
// database starts with an empty catalog and the /responsibility screen
// points admins at the import wizard.
//
// Seeding is idempotent — each step checks the collection for emptiness
// before writing, so leaving SEED_ON_BOOT=true is safe in production.
package seed

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// Options carries the bootstrap parameters that aren't already on the DB
// or in code constants. Today that's just the admin's email and display
// name; if it grows, keep it pass-by-value.
type Options struct {
	AdminEmail string
	AdminName  string
}

// Run performs every first-boot step the API needs: bootstrap a single
// admin user when the `users` collection is empty (no-op if any user
// already exists, which makes a deploy that forgets to flip
// SEED_ON_BOOT=false safe).
func Run(ctx context.Context, db *mongo.Database, opt Options) error {
	if err := bootstrapAdmin(ctx, db, opt); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	return nil
}

// bootstrapAdmin creates a single admin user when the users collection is
// empty. The password is auto-generated and surfaced once on stdout (the
// systemd journal in production); must_change_password is set so the
// operator is forced to rotate it on first login.
//
// When opt.AdminEmail is empty we log a warning and skip — the API still
// boots; the operator just can't sign in until an admin gets created
// some other way (e.g. setting OPSCORE_ADMIN_EMAIL and restarting).
func bootstrapAdmin(ctx context.Context, db *mongo.Database, opt Options) error {
	coll := db.Collection("users")
	n, err := coll.CountDocuments(ctx, bson.M{})
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Info("seed.admin: users already exist; skipping bootstrap", "count", n)
		return nil
	}
	email := strings.TrimSpace(strings.ToLower(opt.AdminEmail))
	if email == "" {
		slog.Warn("seed.admin: users collection is empty AND OPSCORE_ADMIN_EMAIL not set; " +
			"the API has no way to sign anyone in — set the env var and restart to bootstrap an admin")
		return nil
	}
	name := strings.TrimSpace(opt.AdminName)
	if name == "" {
		name = "OpsCore Admin"
	}

	pw, err := auth.GeneratePassword(12)
	if err != nil {
		return fmt.Errorf("generate password: %w", err)
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	u := auth.User{
		ID:                 uuid.NewString(),
		Email:              email,
		Name:               name,
		SystemRole:         auth.SysAdmin,
		PinHash:            hash,
		MustChangePassword: true,
		CreatedAt:          time.Now().UTC(),
	}
	if _, err := coll.InsertOne(ctx, u); err != nil {
		return fmt.Errorf("insert admin: %w", err)
	}

	// Single high-visibility line so the password doesn't get buried by
	// startup logs. WARN level surfaces it in journalctl filters.
	slog.Warn("seed.admin: bootstrap admin created — SAVE THIS PASSWORD, IT WILL NOT BE LOGGED AGAIN",
		"email", email, "password", pw,
		"note", "log in with this password; the server will force a password change on first authenticated request")
	return nil
}
