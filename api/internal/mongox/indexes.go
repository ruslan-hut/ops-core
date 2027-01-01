package mongox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/audit"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
)

// EnsureIndexes creates the indexes we rely on. Idempotent.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	type spec struct {
		coll            string
		keys            bson.D
		unique          bool
		name            string
		expireAfterSecs int32
		// partialFilter restricts the index to documents matching the
		// expression — set together with `unique` to enforce uniqueness
		// only on rows that carry the key (e.g. notion_url present).
		partialFilter bson.D
	}
	specs := []spec{
		// Email uniqueness is scoped to rows that actually have an
		// address. 1C frequently ships employees with a blank Емейл; those
		// land as no_login accounts with email "" so they still appear in
		// the org chart and headcount. A plain unique index would let the
		// first such row in and reject every one after it on DuplicateKey.
		//
		// Same $gt:"" reasoning as notion_url_unique below — the bson tag
		// has no omitempty, so absent addresses persist as "" rather than
		// being missing.
		//
		// Replaces the older unqualified `email_unique`, dropped by
		// migrateIndexes before this runs.
		{
			coll:          "users",
			keys:          bson.D{{Key: "email", Value: 1}},
			unique:        true,
			name:          "email_unique_present",
			partialFilter: bson.D{{Key: "email", Value: bson.D{{Key: "$gt", Value: ""}}}},
		},
		// The identity 1C knows a person by. Unique so a bug in the sync
		// path can't produce two OpsCore users for one employee; partial
		// because accounts created by hand never carry a ref.
		{
			coll:          "users",
			keys:          bson.D{{Key: "onec_ref", Value: 1}},
			unique:        true,
			name:          "onec_ref_unique",
			partialFilter: bson.D{{Key: "onec_ref", Value: bson.D{{Key: "$gt", Value: ""}}}},
		},
		// Telegram bot resolves the user behind every incoming message via
		// telegram_chat_id; UnlinkChat also queries it. Without this index
		// every Telegram event triggers a full users scan.
		{coll: "users", keys: bson.D{{Key: "telegram_chat_id", Value: 1}}, name: "telegram_chat_id"},
		{coll: "tasks", keys: bson.D{{Key: "status", Value: 1}}, name: "status"},
		{coll: "tasks", keys: bson.D{{Key: "deadline", Value: 1}}, name: "deadline"},
		{coll: "tasks", keys: bson.D{{Key: "owner_email", Value: 1}}, name: "owner_email"},
		{coll: "tasks", keys: bson.D{{Key: "created_by", Value: 1}}, name: "created_by"},
		{coll: "tasks", keys: bson.D{{Key: "recurring_id", Value: 1}}, name: "recurring_id"},
		// /bp/{id}/tasks and the tasks list ?linked_bp_id= filter both query
		// this field; without an index the BP detail screen scans the
		// full tasks collection.
		{coll: "tasks", keys: bson.D{{Key: "linked_bp_id", Value: 1}}, name: "linked_bp_id"},
		// /projects/{id} hydrates its detail response via
		// tasks.Repo.ListByProjectID; same indexed-lookup reasoning as
		// linked_bp_id. ClearProjectID (called on project delete) also
		// runs an UpdateMany matched on this field.
		{coll: "tasks", keys: bson.D{{Key: "linked_project_id", Value: 1}}, name: "linked_project_id"},
		// The review screen's "tasks of this report": an anchored prefix regex
		// on the refs (tasks.Query.WikiDoc).
		{coll: "tasks", keys: bson.D{{Key: "wiki_links", Value: 1}}, name: "wiki_links"},
		// GET /tasks/{id}/parts and the open-parts check on close both read
		// a task's children by parent_id; without an index every close of a
		// task scans the collection.
		{coll: "tasks", keys: bson.D{{Key: "parent_id", Value: 1}}, name: "parent_id"},
		// Tasks imported from Notion carry a stable `notion_url`
		// derived from the source row id. The importer is gone, but the
		// rows it wrote are still here and `POST /tasks` still accepts
		// the field, so the partial-unique index stays: two task
		// documents must never share one Notion source.
		//
		// Filter on $gt:"" rather than $exists:true: the model's bson
		// tag has no omitempty, so every non-Notion task persists
		// notion_url as "". $exists:true would pull the whole
		// collection into the index and every empty string would
		// collide on DuplicateKey. Scoping to non-empty values keeps
		// only real Notion source URLs under the constraint.
		{
			coll:          "tasks",
			keys:          bson.D{{Key: "notion_url", Value: 1}},
			unique:        true,
			name:          "notion_url_unique",
			partialFilter: bson.D{{Key: "notion_url", Value: bson.D{{Key: "$gt", Value: ""}}}},
		},
		// Project slugs are unique regardless of case: slug_key is the
		// lower-cased slug. Partial on non-empty, since projects created
		// before slugs existed have none.
		{
			coll:          "projects",
			keys:          bson.D{{Key: "slug_key", Value: 1}},
			unique:        true,
			name:          "slug_key_unique",
			partialFilter: bson.D{{Key: "slug_key", Value: bson.D{{Key: "$gt", Value: ""}}}},
		},
		// One relation of a type per ordered pair of projects; the second index
		// serves the delete of the project on the other side.
		{coll: "project_relations", keys: bson.D{{Key: "from", Value: 1}, {Key: "to", Value: 1}, {Key: "type", Value: 1}}, unique: true, name: "from_to_type_unique"},
		{coll: "project_relations", keys: bson.D{{Key: "to", Value: 1}}, name: "to"},
		{coll: "project_decisions", keys: bson.D{{Key: "project_ids", Value: 1}}, name: "project_ids"},
		{coll: "recurring", keys: bson.D{{Key: "active", Value: 1}, {Key: "last_created", Value: 1}}, name: "active_lastcreated"},
		{coll: "templates", keys: bson.D{{Key: "created_by", Value: 1}}, name: "created_by"},
		{coll: "business_processes", keys: bson.D{{Key: "status", Value: 1}}, name: "status"},
		// Drives the daily review-reminder cron + dashboard "needs review"
		// widget. Status filter is a separate cheap field; combined index
		// matches the {status, next_review_at} query the repo issues.
		{coll: "business_processes", keys: bson.D{{Key: "status", Value: 1}, {Key: "next_review_at", Value: 1}}, name: "status_nextreview"},
		{coll: "bp_reviews", keys: bson.D{{Key: "bp_id", Value: 1}, {Key: "reviewed_at", Value: -1}}, name: "bp_id_reviewed"},
		// Mongo TTL monitor purges expired reset tokens. expireAfterSeconds=0
		// means "delete as soon as expires_at is in the past".
		{coll: "password_reset_tokens", keys: bson.D{{Key: "expires_at", Value: 1}}, name: "expires_at_ttl", expireAfterSecs: 0},
		{coll: "password_reset_tokens", keys: bson.D{{Key: "user_id", Value: 1}}, name: "user_id"},
		// Refresh tokens signed out one by one, dropped once they'd have expired.
		{coll: "revoked_refresh_tokens", keys: bson.D{{Key: "expires_at", Value: 1}}, name: "revoked_expires_ttl", expireAfterSecs: 0},
		// Telegram chat-link verification codes: same TTL purge pattern as
		// password resets — one row per chat, expires_at carries the deadline.
		{coll: "tg_link_codes", keys: bson.D{{Key: "expires_at", Value: 1}}, name: "tg_link_expires_ttl", expireAfterSecs: 0},
		// Codes sent per account in the current day (tg.LinkCodeIssuesPerDay).
		{coll: "tg_link_issues", keys: bson.D{{Key: "expires_at", Value: 1}}, name: "tg_link_issues_ttl", expireAfterSecs: 0},
		// The administration journal (internal/audit): kept a year
		// (audit.Retention); pages read newest first by _id.
		{coll: "admin_audit", keys: bson.D{{Key: "at", Value: 1}}, name: "admin_audit_at_ttl", expireAfterSecs: int32(audit.Retention / time.Second)},
		// The read journal of closed documents (documents.Read): kept a year,
		// read newest first per document.
		{coll: "document_reads", keys: bson.D{{Key: "at", Value: 1}}, name: "document_reads_at_ttl", expireAfterSecs: int32(documents.ReadRetention / time.Second)},
		{coll: "document_reads", keys: bson.D{{Key: "doc_id", Value: 1}, {Key: "at", Value: -1}}, name: "document_reads_doc_at"},
		{coll: "tasks", keys: bson.D{{Key: "linked_run_id", Value: 1}}, name: "linked_run_id"},
		// Inline comments — looking up a task by one of its comment
		// ids is the cheap path the files / notifications packages
		// use to walk a comment back up to its parent task for
		// permission gating. Without this index that walk is a full
		// tasks scan.
		{coll: "tasks", keys: bson.D{{Key: "comments.id", Value: 1}}, name: "comments_id"},
		// Running stopwatches. Every "start a timer" call first asks
		// whether this person already has one open anywhere, which is a
		// lookup by author across the whole collection — a full scan
		// without this. Partial on the field's presence: at any moment
		// only the handful of tasks being worked on carry a timer, so the
		// index stays tiny however large the collection grows.
		{
			coll:          "tasks",
			keys:          bson.D{{Key: "time_timers.author", Value: 1}},
			partialFilter: bson.D{{Key: "time_timers.author", Value: bson.D{{Key: "$exists", Value: true}}}},
			name:          "time_timers_author",
		},
		// Files list-by-parent: every task-panel + comment-load
		// query goes through (scope, scope_ref). Compound covers
		// the filter + the upload-time sort.
		{coll: "files", keys: bson.D{{Key: "scope", Value: 1}, {Key: "scope_ref", Value: 1}, {Key: "uploaded_at", Value: 1}}, name: "scope_ref_uploaded"},
		// Batch fetch for the task panel: every attachment (task-
		// scope + comment-scope) for a given task in one query.
		// parent_task_id is denormalised on file upload via the
		// resolver — see files/handler.Upload + parent.go.
		{coll: "files", keys: bson.D{{Key: "parent_task_id", Value: 1}, {Key: "uploaded_at", Value: 1}}, name: "parent_task_uploaded"},
		{coll: "playbooks", keys: bson.D{{Key: "created_by", Value: 1}}, name: "created_by"},
		// Drives `GET /playbooks?archived=` (filter by archived, sort by
		// created_at desc). Compound covers both the filter and the sort.
		{coll: "playbooks", keys: bson.D{{Key: "archived", Value: 1}, {Key: "created_at", Value: -1}}, name: "archived_created"},
		// Drives `GET /runs?playbookId=` and `?status=` with the default
		// created_at desc / start_date desc sorts.
		{coll: "playbook_runs", keys: bson.D{{Key: "playbook_id", Value: 1}, {Key: "created_at", Value: -1}}, name: "playbook_id_created"},
		{coll: "playbook_runs", keys: bson.D{{Key: "status", Value: 1}, {Key: "start_date", Value: -1}}, name: "status_start_date"},
		// L4: BP-candidates dedupe + dashboard listing.
		{coll: "bp_candidates", keys: bson.D{{Key: "keywords_hash", Value: 1}, {Key: "created_at", Value: -1}}, name: "keywords_hash_created"},
		{coll: "bp_candidates", keys: bson.D{{Key: "dismissed_at", Value: 1}, {Key: "created_at", Value: -1}}, name: "dismissed_created"},
		// H2.2: vacation requests. List by user (history), by approver
		// (manager queue), and look up overlapping windows by date range.
		{coll: "vacation_requests", keys: bson.D{{Key: "user_email", Value: 1}, {Key: "created_at", Value: -1}}, name: "user_created"},
		{coll: "vacation_requests", keys: bson.D{{Key: "approver_email", Value: 1}, {Key: "status", Value: 1}, {Key: "created_at", Value: -1}}, name: "approver_status_created"},
		{coll: "vacation_requests", keys: bson.D{{Key: "start_date", Value: 1}, {Key: "end_date", Value: 1}}, name: "start_end"},
		// H2.3: sick records — list per user newest-first; range
		// counts (year + quarter) hit {user_email, date}.
		{coll: "sick_records", keys: bson.D{{Key: "user_email", Value: 1}, {Key: "date", Value: -1}}, name: "user_date"},
		// Cross-functional bonus records — list by recipient + month
		// (drives the /me "this month" breakdown), and by month alone
		// for company-wide rollups in future analytics.
		{coll: "bonus_records", keys: bson.D{{Key: "user_email", Value: 1}, {Key: "period", Value: 1}, {Key: "earned_at", Value: -1}}, name: "user_period_earned"},
		{coll: "bonus_records", keys: bson.D{{Key: "period", Value: 1}, {Key: "earned_at", Value: -1}}, name: "period_earned"},
		// O1: org structure pushed from 1C. The tree itself is derived in
		// memory (orgstructure.Build), so these indexes exist for the
		// write path and the delete guard, not for traversal:
		// ActiveChildren queries parent_id; is_chief_position finds a
		// department's chief post, whose holder is its head.
		{coll: "org_units", keys: bson.D{{Key: "parent_id", Value: 1}, {Key: "active", Value: 1}}, name: "parent_active"},
		{coll: "org_units", keys: bson.D{{Key: "is_chief_position", Value: 1}}, name: "is_chief_position"},
		{coll: "onec_assignments", keys: bson.D{{Key: "employee_ref", Value: 1}, {Key: "actual", Value: 1}}, name: "employee_actual"},
		{coll: "onec_assignments", keys: bson.D{{Key: "position_ref", Value: 1}}, name: "position_ref"},
		// Payment request mirror: a person's own requests, a department's, and
		// the ones they were named to approve — newest first.
		{coll: "payment_requests", keys: bson.D{{Key: "applicant_ref", Value: 1}, {Key: "date", Value: -1}}, name: "applicant_date"},
		{coll: "payment_requests", keys: bson.D{{Key: "unit_ref", Value: 1}, {Key: "date", Value: -1}}, name: "unit_date"},
		{coll: "payment_requests", keys: bson.D{{Key: "approver_ref", Value: 1}, {Key: "date", Value: -1}}, name: "approver_date"},
		// Whoever may see every request: the whole list, newest first or by period.
		{coll: "payment_requests", keys: bson.D{{Key: "active", Value: 1}, {Key: "date", Value: -1}}, name: "active_date"},
		// The duplicate check: requests standing on a document of that date.
		{coll: "payment_requests", keys: bson.D{{Key: "basis.date", Value: 1}}, name: "basis_date"},
		// Rows with status changes not delivered yet (paymentreq.StatusOutbox).
		{coll: "payment_requests", keys: bson.D{{Key: "status_outbox.id", Value: 1}}, name: "status_outbox",
			partialFilter: bson.D{{Key: "status_outbox.id", Value: bson.D{{Key: "$exists", Value: true}}}}},
		// Rows whose files are to be read again (paymentreq.FileScanner).
		{coll: "payment_requests", keys: bson.D{{Key: "files_due", Value: 1}}, name: "files_due",
			partialFilter: bson.D{{Key: "files_due", Value: bson.D{{Key: "$exists", Value: true}}}}},
		{coll: "payment_request_access_log", keys: bson.D{{Key: "user_id", Value: 1}, {Key: "at", Value: -1}}, name: "user_at"},
		// Influence module: the product list is sorted by name and narrowed
		// by market or the marketing flag; stock is read per product and
		// written per product-and-warehouse.
		{coll: "influence_products", keys: bson.D{{Key: "retired", Value: 1}, {Key: "name", Value: 1}}, name: "retired_name"},
		{coll: "influence_products", keys: bson.D{{Key: "marketing", Value: 1}, {Key: "name", Value: 1}}, name: "marketing_name"},
		{coll: "influence_products", keys: bson.D{{Key: "markets", Value: 1}}, name: "markets"},
		{coll: "influence_stock", keys: bson.D{{Key: "product_ref", Value: 1}, {Key: "warehouse", Value: 1}}, name: "product_warehouse"},
		// Bloggers: the list is sorted by handle and narrowed by country or
		// status; the promo code is how a sale from 1C finds its blogger, so
		// it is looked up on its own.
		{coll: "influence_bloggers", keys: bson.D{{Key: "handle", Value: 1}}, name: "handle"},
		{coll: "influence_bloggers", keys: bson.D{{Key: "promo_code", Value: 1}}, name: "promo_code"},
		{coll: "influence_bloggers", keys: bson.D{{Key: "country", Value: 1}, {Key: "handle", Value: 1}}, name: "country_handle"},
		// Parcels: a blogger's own history (the repeat check) and the queue
		// 1C polls, oldest first.
		{coll: "influence_requests", keys: bson.D{{Key: "blogger_id", Value: 1}, {Key: "created_at", Value: -1}}, name: "blogger_created"},
		{coll: "influence_requests", keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: 1}}, name: "status_created"},
		// Ads are read by month and country (the plan/fact screen) and by
		// blogger (their card's history).
		{coll: "influence_ads", keys: bson.D{{Key: "month", Value: 1}, {Key: "country", Value: 1}}, name: "month_country"},
		{coll: "influence_ads", keys: bson.D{{Key: "blogger_id", Value: 1}, {Key: "month", Value: -1}}, name: "blogger_month"},
		// A package is re-split as a whole; a month lists the ads moved out
		// of it as grey rows.
		{coll: "influence_ads", keys: bson.D{{Key: "package_id", Value: 1}}, name: "package"},
		{coll: "influence_ads", keys: bson.D{{Key: "moved_from", Value: 1}}, name: "moved_from"},
		// Promo sales are summed per code over a period.
		{coll: "influence_promo_sales", keys: bson.D{{Key: "promo", Value: 1}, {Key: "date", Value: 1}}, name: "promo_date"},
		// Ingest audit: newest-first listing for the admin screen, plus the
		// per-entity $max aggregation behind the staleness warning.
		{coll: "onec_sync_log", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		{coll: "onec_sync_log", keys: bson.D{{Key: "entity", Value: 1}, {Key: "at", Value: -1}}, name: "entity_at"},
		// AI usage log: newest-first listing and the 30-day window behind
		// the admin stats card.
		{coll: "ai_usage", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		// Process catalog: children lookups (delete guard, tree assembly)
		// and the merge-key scan on import (kind + normalized name walks
		// the kind partition instead of the whole collection).
		{coll: "process_catalog", keys: bson.D{{Key: "parent_id", Value: 1}}, name: "parent_id"},
		{coll: "process_catalog", keys: bson.D{{Key: "kind", Value: 1}, {Key: "name", Value: 1}}, name: "kind_name"},
		// Responsibility matrix: filter by owning process/subprocess — the
		// editor's process filter and the unlink pass on node delete.
		{coll: "responsibility_rows", keys: bson.D{{Key: "process_id", Value: 1}}, name: "process_id"},
		{coll: "responsibility_rows", keys: bson.D{{Key: "subprocess_id", Value: 1}}, name: "subprocess_id"},
		// Company documents: duplicate detection + the link-inventory join
		// look up by canonical source key. Non-unique — manual documents
		// carry no source at all; uniqueness among sourced docs is
		// app-enforced under the create handler's per-key mutex.
		{coll: "documents", keys: bson.D{{Key: "source.norm_key", Value: 1}}, name: "source_norm_key"},
		{coll: "documents", keys: bson.D{{Key: "project_ids", Value: 1}}, name: "project_ids"},
		// Wiki sections: a section's documents and subsections, counted before
		// it may be deleted.
		{coll: "documents", keys: bson.D{{Key: "rubric_id", Value: 1}}, name: "rubric_id"},
		// Language versions of one material (documents.Repo.ListVersions).
		{coll: "documents", keys: bson.D{{Key: "lang_group", Value: 1}}, name: "lang_group"},
		// Documents opened to named people: the list's arm for the caller.
		{coll: "documents", keys: bson.D{{Key: "readers", Value: 1}}, name: "readers"},
		{coll: "wiki_rubrics", keys: bson.D{{Key: "parent_id", Value: 1}}, name: "parent_id"},
		// Knowledge graph. Edges are addressed from either end (the
		// neighborhood query, the per-document and per-task slices) and
		// carry one natural identity: one edge per (type, from, to) — the
		// import upserts on it and the manual create relies on the
		// unique index to refuse a duplicate.
		{coll: "graph_edges", keys: bson.D{{Key: "r", Value: 1}, {Key: "from.key", Value: 1}, {Key: "to.key", Value: 1}}, unique: true, name: "identity_unique"},
		{coll: "graph_edges", keys: bson.D{{Key: "from.key", Value: 1}}, name: "from_key"},
		{coll: "graph_edges", keys: bson.D{{Key: "to.key", Value: 1}}, name: "to_key"},
		// Pipeline id → portal key is the _id; the reverse lookup (export,
		// envelope meta) walks by key.
		{coll: "graph_ids", keys: bson.D{{Key: "key", Value: 1}}, name: "key"},
		{coll: "graph_defects", keys: bson.D{{Key: "key", Value: 1}}, name: "key"},
		{coll: "graph_defects", keys: bson.D{{Key: "procs", Value: 1}}, name: "procs"},
		{coll: "graph_history", keys: bson.D{{Key: "key", Value: 1}, {Key: "at", Value: -1}}, name: "key_at"},
		{coll: "graph_history", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		// Rows of one task share the pipeline id; the index groups them.
		{coll: "responsibility_rows", keys: bson.D{{Key: "graph_task_id", Value: 1}}, name: "graph_task_id"},
		// Bot-guide request registry: newest first, per asker.
		{coll: "guide_requests", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		{coll: "guide_requests", keys: bson.D{{Key: "email", Value: 1}, {Key: "at", Value: -1}}, name: "email_at"},
		// Мозок instruction history, newest first.
		{coll: "guide_prompt_versions", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		// «Аудит 1С»: one object per metadata name; a report version and a
		// check number are unique within their object, which is what lets
		// two writers racing for the next one meet here.
		{coll: "onec_audit_objects", keys: bson.D{{Key: "key", Value: 1}}, unique: true, name: "key_unique"},
		{coll: "onec_audit_reports", keys: bson.D{{Key: "object_id", Value: 1}, {Key: "stage", Value: 1}, {Key: "version", Value: 1}}, unique: true, name: "object_stage_version_unique"},
		{coll: "onec_audit_checks", keys: bson.D{{Key: "object_id", Value: 1}, {Key: "n", Value: 1}}, unique: true, name: "object_n_unique"},
		{coll: "onec_audit_checks", keys: bson.D{{Key: "status", Value: 1}}, name: "status"},
		{coll: "onec_audit_runs", keys: bson.D{{Key: "at", Value: -1}}, name: "at_desc"},
		{coll: "onec_audit_runs", keys: bson.D{{Key: "object_id", Value: 1}, {Key: "at", Value: -1}}, name: "object_at"},
		// External notices: the admin trace reads the keys last seen; a key
		// quiet for 90 days is long past its dedup window and goes.
		{coll: "notice_events", keys: bson.D{{Key: "seen_at", Value: 1}}, name: "seen_at_ttl", expireAfterSecs: 90 * 24 * 3600},
		// Office PCs' events (cleanup runs now): a PC's history of one type
		// and its last event, and a type's window across PCs. A cleanup run
		// is unique per PC + run id through its _id.
		{coll: "workstation_events", keys: bson.D{{Key: "workstation", Value: 1}, {Key: "type", Value: 1}, {Key: "at", Value: -1}}, name: "workstation_type_at"},
		{coll: "workstation_events", keys: bson.D{{Key: "type", Value: 1}, {Key: "at", Value: -1}}, name: "type_at"},
		// Access to services (internal/svcaccess): a service's people and a
		// person's services; the journal kept a year, read by service or person.
		{coll: "service_grants", keys: bson.D{{Key: "client_id", Value: 1}, {Key: "granted_at", Value: 1}}, name: "client_granted"},
		{coll: "service_grants", keys: bson.D{{Key: "user_id", Value: 1}}, name: "user_id"},
		{coll: "service_access_log", keys: bson.D{{Key: "at", Value: 1}}, name: "at_ttl", expireAfterSecs: 365 * 24 * 3600},
		{coll: "service_access_log", keys: bson.D{{Key: "client_id", Value: 1}, {Key: "at", Value: -1}}, name: "client_at"},
		{coll: "service_access_log", keys: bson.D{{Key: "user_id", Value: 1}, {Key: "at", Value: -1}}, name: "user_at"},
	}

	if err := migrateIndexes(ctx, db); err != nil {
		return err
	}

	for _, s := range specs {
		opt := options.Index().SetName(s.name).SetUnique(s.unique)
		if strings.HasSuffix(s.name, "_ttl") || s.name == "expires_at_ttl" {
			opt.SetExpireAfterSeconds(s.expireAfterSecs)
		}
		if len(s.partialFilter) > 0 {
			opt.SetPartialFilterExpression(s.partialFilter)
		}
		model := mongo.IndexModel{
			Keys:    s.keys,
			Options: opt,
		}
		if _, err := db.Collection(s.coll).Indexes().CreateOne(ctx, model); err != nil {
			return fmt.Errorf("ensure index %s on %s: %w", s.name, s.coll, err)
		}
	}
	return nil
}

// retiredIndexes are indexes replaced by a differently-shaped one. They
// must be dropped before EnsureIndexes creates the replacement, because
// Mongo rejects CreateOne with IndexOptionsConflict when an index of the
// same name exists with different options — and because a stale unique
// index keeps enforcing a constraint the new one deliberately relaxes.
//
// Retiring by a new *name* rather than reusing the old one is what makes
// this safe to run repeatedly: the drop is a no-op once done.
var retiredIndexes = []struct{ coll, name string }{
	// org_units.head_ref indexed a field that never existed as designed:
	// 1C's `Руководитель` turned out to be a boolean flag on the position
	// row, not an employee reference. Replaced by is_chief_position.
	{"org_units", "head_ref"},
	// Superseded by email_unique_present, which scopes uniqueness to rows
	// that actually carry an address so 1C's email-less employees can be
	// stored. Leaving this in place would reject the second such row.
	{"users", "email_unique"},
}

func migrateIndexes(ctx context.Context, db *mongo.Database) error {
	for _, idx := range retiredIndexes {
		err := db.Collection(idx.coll).Indexes().DropOne(ctx, idx.name)
		if err == nil {
			slog.Info("mongox.index_retired", "coll", idx.coll, "name", idx.name)
			continue
		}
		if isMissing(err) {
			continue // already gone, or a fresh database
		}
		return fmt.Errorf("retire index %s on %s: %w", idx.name, idx.coll, err)
	}
	return nil
}

// isMissing reports whether err means "there was nothing to drop" —
// IndexNotFound (27) on an existing collection, or NamespaceNotFound (26)
// on a database that has never seen the collection.
func isMissing(err error) bool {
	var se mongo.ServerError
	if errors.As(err, &se) {
		return se.HasErrorCode(27) || se.HasErrorCode(26)
	}
	return false
}
