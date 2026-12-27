package vacations

// Sick leave (Phase H2.3) — short self-reported sick days.
//
// Per the company doc, a sick leave of up to 5 working days needs no
// doctor's note, because the company pays for it.
//
// So the MVP covers 1-5 day periods of self-report. Longer periods need
// a doctor's note + state-paid sick leave and are out of scope here —
// HR handles that path via payroll.
//
// Limits:
//
//	20 working days per calendar year (annual cap)
//	5 working days per calendar quarter (rolling quarter cap)
//
// Probation period (per doc, sick days are not paid during it) — not
// enforced in this MVP. Adding it requires a probation-end date that
// the user model doesn't track today; HR handles short-tenure
// exceptions out-of-band for now.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Annual + quarterly caps (working days). MaxSelfReportDays bounds a
// single record — over 5 days you need a doctor's note and that's not
// in this MVP.
const (
	SickAnnualLimit   = 20
	SickQuarterLimit  = 5
	MaxSelfReportDays = 5
)

// SickRecord is one row in `sick_records`. Append-only by design; the
// only mutation is delete (corrections by admin / the author within a
// short window).
type SickRecord struct {
	ID        string    `bson:"_id"        json:"id"`
	UserEmail string    `bson:"user_email" json:"userEmail"`
	UserName  string    `bson:"user_name"  json:"userName"`
	Date      time.Time `bson:"date"       json:"date"` // first day of the sick period (UTC midnight)
	Days      int       `bson:"days"       json:"days"` // 1..5; consecutive working days
	Notes     string    `bson:"notes,omitempty" json:"notes,omitempty"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}

// SickBalance is the monthly summary returned alongside /me. Mirrors
// the vacation Balance shape so the UI can render both with the same
// component layout.
type SickBalance struct {
	UsedThisYear     int `json:"usedThisYear"`
	UsedThisQuarter  int `json:"usedThisQuarter"`
	AnnualLimit      int `json:"annualLimit"`
	QuarterLimit     int `json:"quarterLimit"`
	RemainingYear    int `json:"remainingYear"`
	RemainingQuarter int `json:"remainingQuarter"`
}

// ── Repo ────────────────────────────────────────────────────────────────

// SickRepo persists SickRecord rows. Lives in the same package as
// vacations so /me can query both with one set of imports.
type SickRepo struct{ coll *mongo.Collection }

func NewSickRepo(db *mongo.Database) *SickRepo {
	return &SickRepo{coll: db.Collection("sick_records")}
}

func (r *SickRepo) Insert(ctx context.Context, rec SickRecord) error {
	_, err := r.coll.InsertOne(ctx, rec)
	return err
}

// Get returns a record by id; ErrNotFound when missing.
func (r *SickRepo) Get(ctx context.Context, id string) (SickRecord, error) {
	var rec SickRecord
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&rec)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rec, ErrNotFound
	}
	return rec, err
}

func (r *SickRepo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// ListByUser returns the user's records newest-first, capped at limit.
func (r *SickRepo) ListByUser(ctx context.Context, email string, limit int64) ([]SickRecord, error) {
	opts := options.Find().SetSort(bson.D{{Key: "date", Value: -1}})
	if limit > 0 {
		opts.SetLimit(limit)
	}
	cur, err := r.coll.Find(ctx, bson.M{"user_email": strings.ToLower(email)}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]SickRecord, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SumDaysInRange counts a user's sick days falling within [start, end].
// Used by the year + quarter balance computation.
func (r *SickRepo) SumDaysInRange(ctx context.Context, email string, start, end time.Time) (int, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"user_email": strings.ToLower(email),
		"date":       bson.M{"$gte": start, "$lt": end},
	})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	total := 0
	for cur.Next(ctx) {
		var rec struct {
			Days int `bson:"days"`
		}
		if err := cur.Decode(&rec); err != nil {
			return 0, err
		}
		total += rec.Days
	}
	return total, cur.Err()
}

// ComputeSickBalance bundles the year + quarter usage and remaining
// quotas. now is the reference "today" (UTC).
func ComputeSickBalance(ctx context.Context, repo *SickRepo, email string, now time.Time) (SickBalance, error) {
	b := SickBalance{
		AnnualLimit:  SickAnnualLimit,
		QuarterLimit: SickQuarterLimit,
	}
	if repo == nil {
		return b, nil
	}
	yearStart, yearEnd := calendarYearBounds(now)
	qStart, qEnd := calendarQuarterBounds(now)

	yearUsed, err := repo.SumDaysInRange(ctx, email, yearStart, yearEnd)
	if err != nil {
		return b, err
	}
	qUsed, err := repo.SumDaysInRange(ctx, email, qStart, qEnd)
	if err != nil {
		return b, err
	}
	b.UsedThisYear = yearUsed
	b.UsedThisQuarter = qUsed
	b.RemainingYear = max0(SickAnnualLimit - yearUsed)
	b.RemainingQuarter = max0(SickQuarterLimit - qUsed)
	return b, nil
}

// ── HTTP Handler ────────────────────────────────────────────────────────

type SickHandler struct {
	repo  *SickRepo
	users *auth.Repo
	bus   Broadcaster

	// userLocks serialises Create per user-email so the read-balance →
	// insert window can't be raced by two concurrent submissions from
	// the same person. Same pattern as the vacation Handler — see
	// CLAUDE.md §"Backend handler conventions" #1.
	userLocks sync.Map // map[string]*sync.Mutex
}

func NewSickHandler(repo *SickRepo, users *auth.Repo, bus Broadcaster) *SickHandler {
	return &SickHandler{repo: repo, users: users, bus: bus}
}

func (h *SickHandler) lockUser(email string) func() {
	key := strings.ToLower(email)
	v, _ := h.userLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

const (
	EventSickCreated = "sick.created"
	EventSickDeleted = "sick.deleted"
)

type sickCreateReq struct {
	Date  string `json:"date"` // YYYY-MM-DD; empty = today
	Days  int    `json:"days"` // 1..5; 0 = default 1
	Notes string `json:"notes"`
}

// Create handles POST /sick-records. Self-report only — the caller is
// always the patient. Validates against the year + quarter caps before
// inserting.
func (h *SickHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())

	var body sickCreateReq
	if !httpx.ReadJSON(w, r, &body) {
		return
	}

	now := time.Now().UTC()
	date := truncDayUTC(now)
	if body.Date != "" {
		parsed, err := parseDay(body.Date)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_date", err.Error(), nil)
			return
		}
		date = parsed
	}
	days := body.Days
	if days < 1 {
		days = 1
	}
	if days > MaxSelfReportDays {
		httpx.Error(w, http.StatusUnprocessableEntity, "needs_doctor_note",
			fmt.Sprintf("self-report covers up to %d days; longer periods need a doctor's note", MaxSelfReportDays),
			nil)
		return
	}

	// Serialise the count→insert window per user so two concurrent
	// requests can't both pass the cap check and overdraw.
	unlock := h.lockUser(claims.Email)
	defer unlock()

	// Quota check — count existing days in the current year + quarter,
	// add the new request, refuse if either cap is exceeded. This is
	// the same math /me uses to render the balance, kept in one place.
	balance, err := ComputeSickBalance(r.Context(), h.repo, claims.Email, now)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "balance failed", nil)
		return
	}
	if balance.UsedThisYear+days > SickAnnualLimit {
		httpx.Error(w, http.StatusUnprocessableEntity, "annual_cap",
			fmt.Sprintf("would exceed annual limit (%d/%d)", balance.UsedThisYear+days, SickAnnualLimit),
			map[string]any{"used": balance.UsedThisYear, "limit": SickAnnualLimit})
		return
	}
	if balance.UsedThisQuarter+days > SickQuarterLimit {
		httpx.Error(w, http.StatusUnprocessableEntity, "quarter_cap",
			fmt.Sprintf("would exceed quarterly limit (%d/%d)", balance.UsedThisQuarter+days, SickQuarterLimit),
			map[string]any{"used": balance.UsedThisQuarter, "limit": SickQuarterLimit})
		return
	}

	// Snapshot the user's display name so the list view doesn't have to
	// join.
	self, err := h.users.FindByEmail(r.Context(), claims.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "load self", nil)
		return
	}

	rec := SickRecord{
		ID:        "sick" + uuid.NewString(),
		UserEmail: strings.ToLower(self.Email),
		UserName:  self.Name,
		Date:      date,
		Days:      days,
		Notes:     strings.TrimSpace(body.Notes),
		CreatedAt: now,
	}
	if err := h.repo.Insert(r.Context(), rec); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	if h.bus != nil {
		h.bus.BroadcastTo(rec.UserEmail, EventSickCreated, rec)
	}
	httpx.JSON(w, http.StatusCreated, rec)
}

// List handles GET /sick-records. Returns only the caller's own records
// — admin/manager visibility is intentionally excluded for MVP because
// sick data is sensitive and the existing UI has no way to reflect
// access scope to the requestor.
func (h *SickHandler) List(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	out, err := h.repo.ListByUser(r.Context(), claims.Email, 50)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// Delete handles DELETE /sick-records/:id. Author-only. Useful for
// "I logged this on the wrong date" corrections.
func (h *SickHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	rec, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "record") {
		return
	}
	if !strings.EqualFold(rec.UserEmail, claims.Email) && !auth.IsSystemAdmin(claims) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only the author or an admin can delete", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	if h.bus != nil {
		h.bus.BroadcastTo(rec.UserEmail, EventSickDeleted, map[string]string{"id": id})
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── helpers ─────────────────────────────────────────────────────────────

// calendarYearBounds returns [Jan 1 of t.Year(), Jan 1 of next year).
// Used as the year-bucket for the 20-day cap.
func calendarYearBounds(t time.Time) (start, end time.Time) {
	start = time.Date(t.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	end = time.Date(t.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
	return
}

// calendarQuarterBounds returns the [start, end) of the calendar
// quarter containing t. Used for the 5-day per-quarter cap.
//
//	Q1: Jan-Mar  → [Jan 1,  Apr 1)
//	Q2: Apr-Jun  → [Apr 1,  Jul 1)
//	Q3: Jul-Sep  → [Jul 1,  Oct 1)
//	Q4: Oct-Dec  → [Oct 1,  Jan 1 of next year)
func calendarQuarterBounds(t time.Time) (start, end time.Time) {
	q := (int(t.Month())-1)/3 + 1
	startMonth := time.Month((q-1)*3 + 1)
	start = time.Date(t.Year(), startMonth, 1, 0, 0, 0, 0, time.UTC)
	endMonth := startMonth + 3
	endYear := t.Year()
	if endMonth > 12 {
		endYear++
		endMonth -= 12
	}
	end = time.Date(endYear, endMonth, 1, 0, 0, 0, 0, time.UTC)
	return
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}
