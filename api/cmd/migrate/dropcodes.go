package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// dropProcessRoles retires the legacy process-role axis from stored data.
//
// One-shot and idempotent: the $unset filters match only documents that still
// carry the fields, so a second run is a no-op. Run it *after* deploying the
// build that no longer reads them — the code tolerates their absence, but not
// the reverse.
//
// `tasks.process_macro` is deliberately kept. It's the process *label* and
// still means something for reporting; only the owner-role codes derived from
// it go away.
func dropProcessRoles(ctx context.Context, db *mongo.Database, force bool) error {
	if err := preflight(ctx, db, force); err != nil {
		return err
	}

	type step struct {
		coll   string
		fields bson.M
		label  string
	}
	steps := []step{
		{
			coll:   "users",
			fields: bson.M{"process_roles": "", "org_role": ""},
			label:  "users.process_roles + users.org_role",
		},
		{
			coll:   "tasks",
			fields: bson.M{"owner_role": "", "owner_macro_role": ""},
			label:  "tasks.owner_role + tasks.owner_macro_role",
		},
		{
			coll:   "business_processes",
			fields: bson.M{"owner_role": ""},
			label:  "business_processes.owner_role",
		},
		{
			coll:   "templates",
			fields: bson.M{"owner_role": ""},
			label:  "templates.owner_role",
		},
		{
			coll:   "recurring",
			fields: bson.M{"owner_role": ""},
			label:  "recurring.owner_role",
		},
	}

	for _, s := range steps {
		or := make([]bson.M, 0, len(s.fields))
		for f := range s.fields {
			or = append(or, bson.M{f: bson.M{"$exists": true}})
		}
		res, err := db.Collection(s.coll).UpdateMany(ctx,
			bson.M{"$or": or},
			bson.M{"$unset": s.fields},
		)
		if err != nil {
			return fmt.Errorf("unset %s: %w", s.label, err)
		}
		slog.Info("dropped legacy field", "target", s.label, "docs", res.ModifiedCount)
	}

	// Playbook steps hold owner_role inside an array, so the unset is
	// positional across every element.
	res, err := db.Collection("playbooks").UpdateMany(ctx,
		bson.M{"steps.owner_role": bson.M{"$exists": true}},
		bson.M{"$unset": bson.M{"steps.$[].owner_role": ""}},
	)
	if err != nil {
		return fmt.Errorf("unset playbooks.steps.owner_role: %w", err)
	}
	slog.Info("dropped legacy field", "target", "playbooks.steps[].owner_role", "docs", res.ModifiedCount)

	slog.Warn("legacy process-role axis dropped — authority is now derived from the 1C org tree only")
	return nil
}

// ErrNotReady blocks the drop while the replacement isn't in place.
var ErrNotReady = errors.New("org tree not ready for the process-role drop")

// preflight refuses to drop the old axis until the new one can actually carry
// the load.
//
// This is the guard that matters most in the whole migration. Once the codes
// are gone, authority comes only from the org tree — so running this against a
// database with no units, or with role codes that were never mapped, silently
// strips every manager of their zone and leaves system admins as the only
// people who can approve anything. That failure is quiet, company-wide, and
// only visible when someone complains they can't see their team.
//
// Two conditions, both necessary:
//
//  1. `org_units` has active rows — 1C has actually pushed a structure.
//  2. `role_migration` is marked applied — every legacy code was reassigned to
//     a unit, so nothing that used to grant access has been left behind. The
//     screen that wrote this stamp has been removed; a database that never
//     ran it can only get through on -force.
//
// -force overrides, for a database that genuinely has no legacy data to
// migrate (a fresh install, or a test fixture).
func preflight(ctx context.Context, db *mongo.Database, force bool) error {
	units, err := db.Collection("org_units").CountDocuments(ctx, bson.M{"active": true})
	if err != nil {
		return fmt.Errorf("count org_units: %w", err)
	}

	var mig struct {
		AppliedAt any `bson:"applied_at"`
	}
	migErr := db.Collection("role_migration").FindOne(ctx, bson.M{"_id": "current"}).Decode(&mig)
	applied := migErr == nil && mig.AppliedAt != nil

	// How much legacy data is actually at stake — reported either way, since
	// "nothing to lose" is what makes -force reasonable.
	holders, err := db.Collection("users").CountDocuments(ctx,
		bson.M{"process_roles": bson.M{"$exists": true, "$ne": bson.A{}}})
	if err != nil {
		return fmt.Errorf("count role holders: %w", err)
	}

	slog.Info("drop-process-roles preflight",
		"active_units", units, "remap_applied", applied, "users_holding_codes", holders)

	if units > 0 && applied {
		return nil
	}
	if force {
		slog.Warn("drop-process-roles preflight failed but -force was passed — continuing",
			"active_units", units, "remap_applied", applied, "users_holding_codes", holders)
		return nil
	}

	return fmt.Errorf("%w: active org units = %d, role remap applied = %v, users still holding codes = %d.\n"+
		"  Push the org structure from 1C first. The /role-migration screen that\n"+
		"  set applied_at is gone, so on a database that never ran it the only way\n"+
		"  through is -force — check users_holding_codes above before passing it.\n"+
		"  Dropping now would leave the org tree unable to grant the access the codes currently grant,\n"+
		"  so every manager would lose their zone and only system admins could approve anything.\n"+
		"  Pass -force if this database genuinely has no legacy data to migrate.",
		ErrNotReady, units, applied, holders)
}
