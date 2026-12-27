// migrate is the one-shot maintenance CLI for an OpsCore database. It carries
// the steps that must not live in the API server: a destructive schema drop
// and an HR spreadsheet patch, both run by hand against a backed-up database.
//
//	# HR-only patch
//	MONGO_URI=... go run ./cmd/migrate -import-hr=hr.json
//
//	# Drop the legacy process-role axis
//	MONGO_URI=... go run ./cmd/migrate -migrate-drop-process-roles
//
//	# Turn the free-text wiki shelves into wiki sections (dry run first)
//	MONGO_URI=... go run ./cmd/migrate -migrate-wiki-rubrics -owner admin@x -dry-run
//
//	# Count the matrix rows still naming a worker (the API clears them on boot)
//	MONGO_URI=... go run ./cmd/migrate -migrate-matrix-roles -dry-run
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
)

func main() {
	mongoURI := flag.String("mongo-uri", os.Getenv("MONGO_URI"), "MongoDB URI")
	mongoDB := flag.String("mongo-db", getenv("MONGO_DB", "opscore"), "MongoDB database name")
	importHR := flag.String("import-hr", "", "path to HR JSON (output of hr_xlsx_to_json.py); patches users.{birthDate,hireDate,position,phone}")
	dropCodes := flag.Bool("migrate-drop-process-roles", false,
		"one-shot: $unset the legacy process-role axis (users.process_roles/org_role, "+
			"tasks.owner_role/owner_macro_role, bp/templates/recurring/playbook owner_role). "+
			"Refuses to run until 1C has pushed org units AND the role remap is applied")
	force := flag.Bool("force", false, "override the -migrate-drop-process-roles preflight (use only on a database with no legacy data)")
	wikiRubrics := flag.Bool("migrate-wiki-rubrics", false,
		"one-shot: turn documents.rubric shelves into wiki_rubrics sections owned by -owner and file the documents; idempotent")
	owner := flag.String("owner", "", "system admin's email that owns the sections -migrate-wiki-rubrics makes")
	matrixRoles := flag.Bool("migrate-matrix-roles", false,
		"one-shot: $unset responsibility_rows.employee/extra_employees — the matrix holds roles only, the people come from 1C; idempotent")
	dryRun := flag.Bool("dry-run", false, "with -migrate-wiki-rubrics or -migrate-matrix-roles: report what would change, write nothing")
	flag.Parse()

	if *mongoURI == "" {
		slog.Error("mongo-uri required (set MONGO_URI env or -mongo-uri flag)")
		os.Exit(1)
	}
	if !*dropCodes && *importHR == "" && !*wikiRubrics && !*matrixRoles {
		slog.Error("nothing to do — set -import-hr, -migrate-drop-process-roles, -migrate-wiki-rubrics or -migrate-matrix-roles")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(*mongoURI))
	if err != nil {
		slog.Error("mongo connect", "err", err)
		os.Exit(1)
	}
	defer func() { _ = client.Disconnect(ctx) }()

	// Runs first and exits: dropping the legacy axis is a standalone,
	// destructive step that shouldn't be chained with anything.
	if *dropCodes {
		if err := dropProcessRoles(ctx, client.Database(*mongoDB), *force); err != nil {
			slog.Error("drop-process-roles", "err", err)
			os.Exit(1)
		}
		return
	}

	if *wikiRubrics {
		res, err := documents.MigrateRubrics(ctx, client.Database(*mongoDB), *owner, *dryRun)
		if err != nil {
			slog.Error("migrate-wiki-rubrics", "err", err)
			os.Exit(1)
		}
		slog.Info("wiki rubrics migrated", "dry_run", *dryRun,
			"created", res.Created, "reused", res.Reused, "documents", res.Documents)
		return
	}

	if *matrixRoles {
		n, err := mongox.MigrateMatrixWorkers(ctx, client.Database(*mongoDB), *dryRun)
		if err != nil {
			slog.Error("migrate-matrix-roles", "err", err)
			os.Exit(1)
		}
		slog.Info("matrix rows cleared of named workers", "dry_run", *dryRun, "rows", n)
		return
	}

	stats, err := importHRRecords(ctx, client.Database(*mongoDB), *importHR)
	if err != nil {
		slog.Error("import hr", "err", err)
		os.Exit(1)
	}
	slog.Info("HR import complete",
		"records_in_file", stats.total,
		"users_patched", stats.patched,
		"unmatched_emails", stats.unmatched,
	)
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
