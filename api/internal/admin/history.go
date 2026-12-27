package admin

import (
	"context"
	"net/http"
	"sort"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/audit"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

// historyLimit is how much of each journal one person's history reads.
const historyLimit = 100

// Routes of the administration journal that change a person's access. PATCH
// /users/{id} also carries HR fields: only its access keys become rows.
const (
	routeUserPatch     = "/users/{id}"
	routeWikiEditor    = "/users/{id}/wiki-editor"
	routePaymentAccess = "/users/{id}/payment-request-access"
)

// accessRoutes is what ForSubject reads. A section switch on the panel
// (/admin/sections/{key}/people/{id}) is left out on purpose: the section's
// own journal records it, together with whole-rule edits that named the
// person, and reading both would list it twice.
var accessRoutes = []string{routeUserPatch, routeWikiEditor, routePaymentAccess}

// Column keys of history rows that are not matrix columns.
const (
	HistPaymentGrant   = "payment_requests"
	HistPaymentViewAll = "payment_view_all"
	HistExtraUnits     = "extra_units"
)

// HistoryRow is one change of one person's access: what changed, switched on
// or off (On nil for a list such as extra units, where Units says what it
// became), by whom and when.
type HistoryRow struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	What   string    `json:"what"`
	On     *bool     `json:"on,omitempty"`
	Role   string    `json:"role,omitempty"`
	Units  []string  `json:"units,omitempty"`
	Source string    `json:"source"` // audit | section
}

// AuditSubjects reads the administration journal for one person.
type AuditSubjects interface {
	ForSubject(ctx context.Context, subject string, routes []string, limit int64) ([]audit.Entry, error)
}

// SectionChanges reads the section journal for one person.
type SectionChanges interface {
	ChangesForUser(ctx context.Context, userID string, limit int64) ([]sections.Change, error)
}

// HistoryHandler serves GET /admin/access/{id}/history.
type HistoryHandler struct {
	audit    AuditSubjects
	sections SectionChanges
}

// NewHistoryHandler wires one person's access history.
func NewHistoryHandler(a AuditSubjects, s SectionChanges) *HistoryHandler {
	return &HistoryHandler{audit: a, sections: s}
}

// History is GET /admin/access/{id}/history: every recorded change of the
// person's grants, role, extra units and section rules, newest first. What
// 1C changes (posts, the payment role) is not ours to journal and is absent.
func (h *HistoryHandler) History(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	entries, err := h.audit.ForSubject(r.Context(), id, accessRoutes, historyLimit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "journal read failed", nil)
		return
	}
	changes, err := h.sections.ChangesForUser(r.Context(), id, historyLimit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "section journal read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": history(id, entries, changes)})
}

// history merges both journals into rows, newest first.
func history(userID string, entries []audit.Entry, changes []sections.Change) []HistoryRow {
	out := []HistoryRow{}
	for _, e := range entries {
		out = append(out, auditRows(e)...)
	}
	for _, c := range changes {
		if row, ok := sectionRow(userID, c); ok {
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// auditRows turns one journaled request into its access rows. A body the
// journal could not keep, or a PATCH of HR fields only, gives none.
func auditRows(e audit.Entry) []HistoryRow {
	body := asMap(e.Body)
	if body == nil {
		return nil
	}
	base := HistoryRow{At: e.At, Actor: e.Actor, Source: "audit"}
	var out []HistoryRow
	flag := func(what, key string) {
		if v, ok := body[key].(bool); ok {
			row := base
			row.What, row.On = what, &v
			out = append(out, row)
		}
	}
	switch e.Route {
	case routeUserPatch:
		if role, ok := body["systemRole"].(string); ok {
			row := base
			row.What, row.Role = ColAdmin, role
			out = append(out, row)
		}
		if units, ok := asStrings(body["extraUnits"]); ok {
			row := base
			row.What, row.Units = HistExtraUnits, units
			out = append(out, row)
		}
		flag(ColGraphEditor, "graphEditor")
		flag(ColMatrixEditor, "matrixEditor")
	case routeWikiEditor:
		flag(ColWikiEditor, "granted")
	case routePaymentAccess:
		flag(HistPaymentGrant, "granted")
		flag(HistPaymentViewAll, "viewAll")
	}
	return out
}

// sectionRow is the person's side of a section change.
func sectionRow(userID string, c sections.Change) (HistoryRow, bool) {
	var on bool
	switch {
	case contains(c.AddedUsers, userID):
		on = true
	case contains(c.RemovedUsers, userID):
		on = false
	default:
		return HistoryRow{}, false
	}
	return HistoryRow{At: c.At, Actor: c.Actor, What: c.Section, On: &on, Source: "section"}, true
}

// asMap reads a journaled body: a map as decoded from Mongo, or as kept in a
// test.
func asMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case bson.M:
		return m
	}
	return nil
}

// asStrings reads a list of strings from a decoded body; an empty list is a
// valid answer (every extra unit taken away).
func asStrings(v any) ([]string, bool) {
	if a, isA := v.(bson.A); isA {
		v = []any(a)
	}
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			return s, true
		}
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
