// hr.go: HR JSON patch for the migrate CLI (-import-hr). Lifted out of the
// deleted notionimport package, which bundled it with the Notion cutover it
// never had anything to do with.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// ── HR import (Phase H1) ─────────────────────────────────────────────────────

type hrRecord struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	Position   string `json:"position"`
	Department string `json:"department"`
	HireDate   string `json:"hireDate"`
	BirthDate  string `json:"birthDate"`
	Phone      string `json:"phone"`
	Telegram   string `json:"telegram"`
	City       string `json:"city"`
	WorkFormat string `json:"workFormat"`
}

type hrImportStats struct {
	total     int
	patched   int
	unmatched int
}

// importHRRecords reads a JSON array (output of hr_xlsx_to_json.py) and
// patches matching OpsCore users. Match is by email, case-insensitive.
//
// Idempotent: re-running with the same file is a no-op when nothing
// changed. Records that don't match any existing user are logged at
// WARN with the raw email so the operator can decide whether to create
// the user (run -import-users first) or fix the email in the source
// spreadsheet.
//
// Fields the script writes:
//   - birth_date  (parsed from YYYY-MM-DD)
//   - hire_date   (parsed from YYYY-MM-DD)
//   - position    (string, after trim)
//   - department  (string, after trim — Stage-1 dept filter on kanban)
//   - phone       (string, after trim)
//
// telegram, city, workFormat are present in the JSON but not yet
// stored on the user document — they're available for future
// extensions without re-parsing the spreadsheet.
func importHRRecords(ctx context.Context, db *mongo.Database, path string) (hrImportStats, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return hrImportStats{}, fmt.Errorf("read %s: %w", path, err)
	}
	var records []hrRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return hrImportStats{}, fmt.Errorf("parse hr JSON: %w", err)
	}

	users := db.Collection("users")
	stats := hrImportStats{total: len(records)}

	for _, rec := range records {
		emailLower := strings.ToLower(strings.TrimSpace(rec.Email))
		if emailLower == "" {
			continue
		}

		set := bson.M{}
		if rec.Position != "" {
			set["position"] = strings.TrimSpace(rec.Position)
		}
		if rec.Department != "" {
			set["department"] = strings.TrimSpace(rec.Department)
		}
		if rec.Phone != "" {
			set["phone"] = strings.TrimSpace(rec.Phone)
		}
		if rec.HireDate != "" {
			t, err := time.Parse("2006-01-02", rec.HireDate)
			if err == nil {
				set["hire_date"] = t
			} else {
				slog.Warn("HR record hireDate not in YYYY-MM-DD — field skipped", "email", emailLower, "value", rec.HireDate)
			}
		}
		if rec.BirthDate != "" {
			t, err := time.Parse("2006-01-02", rec.BirthDate)
			if err == nil {
				set["birth_date"] = t
			} else {
				slog.Warn("HR record birthDate not in YYYY-MM-DD — field skipped", "email", emailLower, "value", rec.BirthDate)
			}
		}
		if len(set) == 0 {
			continue
		}

		res, err := users.UpdateOne(ctx,
			bson.M{"email": bson.M{"$regex": "^" + escapeRegex(emailLower) + "$", "$options": "i"}},
			bson.M{"$set": set},
		)
		if err != nil {
			return stats, fmt.Errorf("patch user %q: %w", emailLower, err)
		}
		if res.MatchedCount == 0 {
			stats.unmatched++
			slog.Warn("HR record email not in users — skipping", "email", emailLower, "name", rec.Name)
			continue
		}
		stats.patched++
	}
	return stats, nil
}

// assignRolesFromGlossary lived here until Phase O4. It read the
// responsibility-map glossary and promoted the named people to org-role
// manager with the matching process-role codes.
//
// Both of those fields are gone: org position comes from the 1C tree now, and
// nothing in OpsCore may set it. The glossary is still useful as documentation
// of who owns which process, but it no longer grants anything.
func escapeRegex(s string) string {
	r := strings.NewReplacer(
		`.`, `\.`,
		`+`, `\+`,
		`*`, `\*`,
		`?`, `\?`,
		`(`, `\(`,
		`)`, `\)`,
		`[`, `\[`,
		`]`, `\]`,
		`{`, `\{`,
		`}`, `\}`,
		`^`, `\^`,
		`$`, `\$`,
		`|`, `\|`,
		`\`, `\\`,
	)
	return r.Replace(s)
}
