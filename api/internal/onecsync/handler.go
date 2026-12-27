package onecsync

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/influence"
	"github.com/ruslan-hut/ops-core/api/internal/notices"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
)

// maxBodyBytes caps an ingest payload. Larger than httpx.MaxJSONBodyBytes
// because a full-tree backfill is a legitimate single request, and 1C's
// OData rows carry many columns we ignore.
const maxBodyBytes = 8 << 20 // 8 MiB

// staleAfter is when the health endpoint starts calling an entity stale.
// Incremental pushes can't tell us "nothing changed" apart from "the job
// died", so age is the only available signal.
const staleAfter = 7 * 24 * time.Hour

// maxPaymentRequestBatch bounds ЗаявкаНаОплату rows: one indexed write each, but
// a row is larger than a unit's and the first load is long.
const maxPaymentRequestBatch = 500

// Batch caps. Every POST accepts a list, but the two shapes have very
// different per-row costs, so they get different limits.
//
// maxRowBatch bounds units and assignments, which are one indexed upsert
// each. The number is about bounding memory and response size, not time.
//
// maxEmployeeBatch is much lower because provisioning a new account runs
// bcrypt at cost 12 — measured at ~230ms per hash on the deployment hardware.
// The server enforces a 30s request timeout (httpx.Router), so roughly 130
// new accounts is the hard ceiling before a request is killed mid-import.
// 100 keeps a margin for Mongo round-trips and leaves the failure mode as a
// clear 422 rather than a mysterious timeout with the work half done.
//
// Exceeding a cap is safe to recover from: split and re-send. Upserts are
// keyed on Ref_Key, so rows already applied are no-ops and nobody is
// re-mailed.
const (
	maxRowBatch      = 2000
	maxEmployeeBatch = 100
)

// Handler serves the 1C ingest surface. Every route sits behind
// RequireAPIKey (+ optional RequireCIDR) and outside JWTAuth — the caller
// is a machine, not a user.
type Handler struct {
	sync     *Syncer
	org      *orgstructure.Repo
	users    *auth.Repo
	resolver Resolver
	log      *LogRepo
	notices  *notices.Service
}

func NewHandler(s *Syncer, org *orgstructure.Repo, users *auth.Repo, resolver Resolver, log *LogRepo) *Handler {
	return &Handler{sync: s, org: org, users: users, resolver: resolver, log: log}
}

// ---------- upserts ----------

func (h *Handler) UpsertUnits(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireUnit](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxRowBatch) {
		return
	}
	h.run(w, r, "units", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertUnits(r.Context(), rows, dry)
	})
}

func (h *Handler) UpsertEmployees(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireEmployee](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxEmployeeBatch) {
		return
	}
	h.run(w, r, "employees", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertEmployees(r.Context(), rows, dry)
	})
}

func (h *Handler) UpsertAssignments(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireAssignment](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxRowBatch) {
		return
	}
	h.run(w, r, "assignments", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertAssignments(r.Context(), rows, dry)
	})
}

// UpsertPaymentRequests mirrors ЗаявкаНаОплату rows.
func (h *Handler) UpsertPaymentRequests(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wirePaymentRequest](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxPaymentRequestBatch) {
		return
	}
	h.run(w, r, "payment_requests", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertPaymentRequests(r.Context(), rows, dry)
	})
}

// SetPaymentRequestAccess replaces the list of employees holding the 1C role.
// The list is not a batch of rows but one whole value, so it has its own decoding
// and rejects anything doubtful before a word of it is applied.
func (h *Handler) SetPaymentRequestAccess(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	var list wireAccessList
	if err := json.Unmarshal(raw, &list); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "body is not a valid access list", nil)
		return
	}
	refs, err := list.normalise()
	switch {
	case errors.Is(err, errAccessListEmpty):
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_access_list",
			"employee list is empty; pass allowEmpty=true if that is intended", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_access_list", err.Error(), nil)
		return
	}
	h.run(w, r, "payment_request_access", "replace", len(refs), func(dry bool) (Result, error) {
		return h.sync.SetPaymentRequestAccess(r.Context(), refs, dry)
	})
}

// ---------- deletes ----------

// DeletePaymentRequest marks a request deleted in 1C: it leaves the default
// list but stays readable to the same people.
func (h *Handler) DeletePaymentRequest(w http.ResponseWriter, r *http.Request) {
	ref := httpx.PathParam(r, "ref")

	h.run(w, r, "payment_requests", "delete", 1, func(dry bool) (Result, error) {
		return h.sync.RetirePaymentRequest(r.Context(), ref, dry)
	})
}

func (h *Handler) DeleteUnit(w http.ResponseWriter, r *http.Request) {
	ref := httpx.PathParam(r, "ref")
	cascade := boolParam(r, "cascade")

	h.run(w, r, "units", "delete", 1, func(dry bool) (Result, error) {
		return h.sync.DeleteUnit(r.Context(), ref, cascade, dry)
	})
}

func (h *Handler) DeleteEmployee(w http.ResponseWriter, r *http.Request) {
	ref := httpx.PathParam(r, "ref")

	h.run(w, r, "employees", "delete", 1, func(dry bool) (Result, error) {
		return h.sync.DeleteEmployee(r.Context(), ref, dry)
	})
}

// DeleteAssignment takes its key from the query string because the identity
// is a pair, not a single ref.
func (h *Handler) DeleteAssignment(w http.ResponseWriter, r *http.Request) {
	employee := normRef(r.URL.Query().Get("employee"))
	position := normRef(r.URL.Query().Get("position"))
	if employee == "" || position == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_key",
			"employee and position query params are required", nil)
		return
	}

	h.run(w, r, "assignments", "delete", 1, func(dry bool) (Result, error) {
		res, found, err := h.sync.RetireAssignment(r.Context(), employee, position, dry)
		if err != nil {
			return res, err
		}
		if !found {
			return res, errAssignmentNotFound
		}
		return res, nil
	})
}

var errAssignmentNotFound = errors.New("assignment not found")

// ---------- reads ----------

// Units returns what OpsCore holds, so 1C (or an operator) can diff against
// the source. Incremental pushes can drift; this is how that gets found.
func (h *Handler) Units(w http.ResponseWriter, r *http.Request) {
	units, err := h.org.ListUnits(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	tree := h.resolver.Tree()
	type row struct {
		orgstructure.Unit
		Members  []string `json:"members,omitempty"`
		Children []string `json:"children,omitempty"`
		Head     string   `json:"resolvedHead,omitempty"`
	}
	out := make([]row, 0, len(units))
	for _, u := range units {
		out = append(out, row{
			Unit:     u,
			Members:  tree.MembersOf(u.ID),
			Children: tree.ChildrenOf(u.ID),
			Head:     tree.HeadOf(u.ID),
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"units": out, "roots": tree.Roots()})
}

func (h *Handler) Assignments(w http.ResponseWriter, r *http.Request) {
	rows, err := h.org.ListAssignments(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"assignments": rows})
}

// PaymentRequests returns the mirror in a narrow shape for reconciliation, under
// the resource name the 1C driver looks for: refs
// and statuses only, no amounts, people or payment details.
func (h *Handler) PaymentRequests(w http.ResponseWriter, r *http.Request) {
	rows, err := h.sync.paymentRequests.ListForSync(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"payment-requests": rows})
}

// Employees returns the 1C-linked users in a deliberately narrow shape —
// no phone, address or contract data. The caller is an integration that
// already has the authoritative copy; it needs to reconcile refs and
// account states, nothing more.
func (h *Handler) Employees(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	tree := h.resolver.Tree()
	type row struct {
		Ref   string `json:"ref"`
		Email string `json:"email,omitempty"`
		Name  string `json:"name"`
		State string `json:"accountState"`
		Unit  string `json:"unitId,omitempty"`
	}
	out := make([]row, 0)
	for _, u := range users {
		if u.OneCRef == "" {
			continue
		}
		state := u.AccountState
		if state == "" {
			state = auth.AccountActive
		}
		out = append(out, row{
			Ref: u.OneCRef, Email: u.Email, Name: u.Name,
			State: state, Unit: tree.UnitOf(u.OneCRef),
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"employees": out})
}

// Log returns recent ingest runs for the admin screen. Reachable from the
// admin surface (JWT + system admin) rather than the machine surface —
// nobody needs 1C reading its own audit trail.
func (h *Handler) Log(w http.ResponseWriter, r *http.Request) {
	runs, err := h.log.Recent(r.Context(), 50)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "log read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// Health reports counts, per-entity write age, and every broken reference.
//
// This is the whole story on data quality: writes accept what they're
// given, so this endpoint (and the matching orgtree.* log lines) is where
// problems become visible.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tree := h.resolver.Tree()

	assignments, err := h.org.ListAssignments(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	lastWrites, err := h.log.LastWrites(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "log read failed", nil)
		return
	}

	now := time.Now().UTC()
	type entityHealth struct {
		Count     int        `json:"count"`
		LastWrite *time.Time `json:"lastWrite,omitempty"`
		AgeHours  *float64   `json:"ageHours,omitempty"`
		Stale     bool       `json:"stale"`
	}
	build := func(entity string, count int) entityHealth {
		out := entityHealth{Count: count, Stale: true}
		if last, ok := lastWrites[entity]; ok && !last.IsZero() {
			t := last.UTC()
			age := now.Sub(t).Hours()
			out.LastWrite = &t
			out.AgeHours = &age
			out.Stale = now.Sub(t) > staleAfter
		}
		return out
	}

	linked := 0
	emailByRef := map[string]string{}
	// People 1C sent without a first name or a surname: their display name
	// can't be put in "Ім'я Прізвище" order until the fields are filled in 1C.
	type unnamedEmployee struct {
		Ref   string `json:"ref"`
		Email string `json:"email,omitempty"`
		Name  string `json:"name"`
	}
	unnamed := []unnamedEmployee{}
	if links, err := h.users.OneCLinks(ctx); err == nil {
		linked = len(links)
		for _, l := range links {
			emailByRef[l.Ref] = l.Email
			if l.NamePartsMissing {
				unnamed = append(unnamed, unnamedEmployee{Ref: l.Ref, Email: l.Email, Name: l.Name})
			}
		}
	}

	active := 0
	for _, u := range tree.Units() {
		if u.Active {
			active++
		}
	}

	problems := tree.Problems()
	byKind := map[string]int{}
	for _, p := range problems {
		byKind[string(p.Kind)]++
	}
	named := namedProblems(problems, tree, emailByRef)

	out := map[string]any{
		"treeBuiltAt":      builtAt(h.resolver),
		"units":            build("units", tree.Size()),
		"activeUnits":      active,
		"employees":        build("employees", linked),
		"assignments":      build("assignments", len(assignments)),
		"problems":         named,
		"problemsByKind":   byKind,
		"unnamedEmployees": unnamed,
	}
	// The influence module reports on its own data; a failure to read it must
	// not take the org-structure health report with it.
	if stats, err := h.sync.InfluenceStats(ctx); err == nil {
		out["influence"] = stats
	} else if !errors.Is(err, errInfluenceUnavailable) {
		slog.Warn("onecsync.influence_stats_failed", "err", err)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// namedProblem is a Problem with the two 1C keys paired to whatever they
// can be resolved to. The keys stay in the response — an operator fixing
// the push searches 1C by Ref_Key — but a GUID is not a label, so the
// screen has a name to show instead of rendering the key as the answer.
//
// A name is empty exactly when the ref is unresolvable, which for several
// kinds *is* the problem being reported (a unit we don't have, an employee
// with no user row). The client renders the key in that case.
type namedProblem struct {
	orgstructure.Problem
	RefName        string `json:"refName,omitempty"`
	RelatedRefName string `json:"relatedRefName,omitempty"`
}

// namedProblems resolves each problem's refs. A ref is either a unit id or
// an employee Ref_Key depending on the kind, so both lookups are tried and
// the first hit wins — the two id spaces don't overlap.
func namedProblems(problems []orgstructure.Problem, tree *orgstructure.Tree, emailByRef map[string]string) []namedProblem {
	out := make([]namedProblem, 0, len(problems))
	for _, p := range problems {
		out = append(out, namedProblem{
			Problem:        p,
			RefName:        refName(p.Ref, tree, emailByRef),
			RelatedRefName: refName(p.RelatedRef, tree, emailByRef),
		})
	}
	return out
}

func refName(ref string, tree *orgstructure.Tree, emailByRef map[string]string) string {
	if ref == "" {
		return ""
	}
	if u, ok := tree.Lookup(ref); ok {
		return u.Name
	}
	return emailByRef[ref]
}

func builtAt(r Resolver) any {
	type hasBuiltAt interface{ BuiltAt() time.Time }
	if b, ok := r.(hasBuiltAt); ok {
		if t := b.BuiltAt(); !t.IsZero() {
			return t
		}
	}
	return nil
}

// ---------- plumbing ----------

// run executes one ingest operation, maps errors onto status codes, and
// records the run for audit.
func (h *Handler) run(
	w http.ResponseWriter,
	r *http.Request,
	entity, op string,
	rows int,
	apply func(dryRun bool) (Result, error),
) {
	dry := boolParam(r, "dryRun")
	started := time.Now()

	res, err := apply(dry)

	run := Run{
		Entity: entity, Op: op, Rows: rows, DryRun: dry,
		SourceIP: httpx.ClientIP(r),
		DurMS:    time.Since(started).Milliseconds(),
		Created:  res.Created, Updated: res.Updated, Retired: res.Retired,
		Skipped: res.Skipped, Mailed: res.Mailed, Reasons: res.Reasons,
	}
	if err != nil {
		run.Error = err.Error()
	}
	// Audit failures must not fail the request: the write already landed,
	// and returning 500 would make 1C retry it.
	if logErr := h.log.Record(r.Context(), run); logErr != nil {
		slog.Warn("onecsync.audit_write_failed", "entity", entity, "op", op, "err", logErr)
	}

	if err != nil {
		h.applyError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) applyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnitNotEmpty):
		httpx.Error(w, http.StatusConflict, "unit_not_empty",
			"unit still has active children or members — pass ?cascade=1 to deactivate the subtree", nil)
	case errors.Is(err, orgstructure.ErrUnitNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "unit not found", nil)
	case errors.Is(err, auth.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "employee not found", nil)
	case errors.Is(err, influence.ErrAlreadyAccepted):
		httpx.Error(w, http.StatusConflict, "already_accepted",
			"the request was already accepted with another document", nil)
	case errors.Is(err, influence.ErrRequestCancelled):
		httpx.Error(w, http.StatusConflict, "request_cancelled",
			"the manager cancelled the request — mark the document and the ЗаявкаМИ for deletion", nil)
	case errors.Is(err, influence.ErrNotReady):
		httpx.Error(w, http.StatusConflict, "not_ready", "the request is not waiting to be taken", nil)
	case errors.Is(err, influence.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no such request", nil)
	case errors.Is(err, errProductNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "product not found", nil)
	case errors.Is(err, errInfluenceUnavailable):
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable",
			"the influence module is not configured on this server", nil)
	case errors.Is(err, errPaymentRequestNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "payment request not found", nil)
	case errors.Is(err, errAssignmentNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "assignment not found", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "sync failed", nil)
	}
}

func (h *Handler) readBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer r.Body.Close()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "body_too_large",
			"payload exceeds the size limit", nil)
		return nil, false
	}
	return raw, true
}

// checkBatch rejects an oversized list before any write happens, so the
// caller gets an actionable error instead of a timeout partway through.
func (h *Handler) checkBatch(w http.ResponseWriter, got, max int) bool {
	if got <= max {
		return true
	}
	httpx.Error(w, http.StatusUnprocessableEntity, "batch_too_large",
		"too many rows in one request — split the payload and re-send",
		map[string]any{"max": max, "got": got})
	return false
}

func (h *Handler) decodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrEmptyPayload) {
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_payload",
			"payload contains no rows", nil)
		return
	}
	httpx.Error(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
}

// boolParam treats a bare flag ("?dryRun") as true, since that's how an
// operator will type it by hand.
func boolParam(r *http.Request, name string) bool {
	if !r.URL.Query().Has(name) {
		return false
	}
	switch r.URL.Query().Get(name) {
	case "", "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
