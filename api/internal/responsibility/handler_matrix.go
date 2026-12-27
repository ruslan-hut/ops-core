package responsibility

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// MatrixHandler owns CRUD over responsibility_rows. Reads are open to any
// authenticated user; writes are mounted behind RequireSystemAdminOrChief.
type MatrixHandler struct {
	repo    *MatrixRepo
	catalog *CatalogRepo
	org     OrgInfo
	bus     Broadcaster
}

func NewMatrixHandler(repo *MatrixRepo, catalog *CatalogRepo, org OrgInfo, bus Broadcaster) *MatrixHandler {
	return &MatrixHandler{repo: repo, catalog: catalog, org: org, bus: bus}
}

// enrichAuto fills AutoEmployees on rows with a linked position: the people
// currently holding any of the row's 1C posts (main and extra), each once,
// memoized per unit within the request (matrix rows repeat the same handful
// of positions). Derived every read so hiring and leaving in 1C show up
// without touching the matrix (G101).
func (h *MatrixHandler) enrichAuto(ctx context.Context, rows []Row) {
	if h.org == nil {
		return
	}
	memo := make(map[string][]Holder)
	for i := range rows {
		rows[i].AutoEmployees = HoldersOf(ctx, h.org, rows[i], memo)
	}
}

// HoldersOf is everyone holding one of the row's linked positions, each
// person once, in position order. memo (may be nil) caches holders per unit.
func HoldersOf(ctx context.Context, org OrgInfo, r Row, memo map[string][]Holder) []Holder {
	if org == nil {
		return nil
	}
	var out []Holder
	seen := map[string]bool{}
	for _, id := range r.PositionUnitIDs() {
		holders, ok := memo[id]
		if !ok {
			holders = org.PositionHolders(ctx, id)
			if memo != nil {
				memo[id] = holders
			}
		}
		for _, hd := range holders {
			k := strings.ToLower(hd.Email)
			if k == "" {
				k = hd.Name
			}
			if !seen[k] {
				seen[k] = true
				out = append(out, hd)
			}
		}
	}
	return out
}

func (h *MatrixHandler) broadcast() {
	if h.bus != nil {
		h.bus.Broadcast(EventChanged, map[string]string{"entity": "matrix"})
	}
}

func (h *MatrixHandler) List(w http.ResponseWriter, r *http.Request) {
	f := MatrixFilter{
		ProcessID: r.URL.Query().Get("processId"),
		Unlinked:  r.URL.Query().Get("unlinked") == "1",
	}
	rows, err := h.repo.List(r.Context(), f)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	h.enrichAuto(r.Context(), rows)
	// «Без власника»: a linked position nobody holds — read off the live
	// holders, so it is filtered here, not in the query.
	if r.URL.Query().Get("vacant") == "1" {
		kept := rows[:0]
		for _, row := range rows {
			if row.Vacant() {
				kept = append(kept, row)
			}
		}
		rows = kept
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": rows})
}

type rowCreateReq struct {
	ProcessID      string        `json:"processId"`
	ProcessName    string        `json:"processName"`
	SubprocessID   string        `json:"subprocessId"`
	SubprocessName string        `json:"subprocessName"`
	Task           string        `json:"task"`
	Position       PositionRef   `json:"position"`
	ExtraPositions []PositionRef `json:"extraPositions"`
	Tools          []string      `json:"tools"`
	Regulations    []string      `json:"regulations"`
	FlowchartURL   string        `json:"flowchartUrl"`
	Order          *int          `json:"order"`
}

// cleanPositions drops empty references and repeats of the main position or
// of each other — one role is named once on a row.
func cleanPositions(main PositionRef, in []PositionRef) []PositionRef {
	key := func(p PositionRef) string {
		if p.UnitID != "" {
			return "id:" + p.UnitID
		}
		return "raw:" + normName(p.Raw)
	}
	seen := map[string]bool{}
	if main.Raw != "" || main.UnitID != "" {
		seen[key(main)] = true
	}
	out := make([]PositionRef, 0, len(in))
	for _, p := range in {
		p.Raw = strings.TrimSpace(p.Raw)
		if p.Raw == "" && p.UnitID == "" {
			continue
		}
		if k := key(p); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// resolveNode maps a catalog id to its node. Unknown ids are a caller error
// on the manual paths (the dropdown only offers real nodes — unlike the 1C
// refs, this catalog lives in our own database, so there is no out-of-order
// arrival to tolerate).
func (h *MatrixHandler) resolveNode(r *http.Request, id, wantKind string) (Node, bool) {
	n, err := h.catalog.Get(r.Context(), id)
	if err != nil || n.Kind != wantKind {
		return Node{}, false
	}
	return n, true
}

// mergeLinks appends the links of b not already in a.
func mergeLinks(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, s := range b {
		if !containsStr(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func cleanLinks(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (h *MatrixHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req rowCreateReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	req.Task = strings.TrimSpace(req.Task)
	if req.Task == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "task_required", "task required", nil)
		return
	}
	row := Row{
		ID:             "RR" + uuid.NewString(),
		ProcessName:    strings.TrimSpace(req.ProcessName),
		SubprocessName: strings.TrimSpace(req.SubprocessName),
		Task:           req.Task,
		Position:       req.Position,
		ExtraPositions: cleanPositions(req.Position, req.ExtraPositions),
		Tools:          cleanLinks(req.Tools),
		Regulations:    cleanLinks(req.Regulations),
		FlowchartURL:   strings.TrimSpace(req.FlowchartURL),
		Source:         SourceManual,
	}
	if req.ProcessID != "" {
		n, ok := h.resolveNode(r, req.ProcessID, KindProcess)
		if !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "processId does not name a catalog process", nil)
			return
		}
		row.ProcessID = n.ID
		row.ProcessName = n.Name
	}
	if req.SubprocessID != "" {
		n, ok := h.resolveNode(r, req.SubprocessID, KindSubprocess)
		if !ok || !n.HasParent(row.ProcessID) {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "subprocessId does not name a subprocess of the given process", nil)
			return
		}
		row.SubprocessID = n.ID
		row.SubprocessName = n.Name
	}
	claims, _ := httpx.FromContext(r.Context())
	now := time.Now().UTC()
	row.CreatedAt = now
	row.UpdatedAt = now
	row.UpdatedBy = claims.Email
	if req.Order != nil {
		row.Order = *req.Order
	}
	if err := h.repo.Insert(r.Context(), row); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast()
	rows := []Row{row}
	h.enrichAuto(r.Context(), rows)
	httpx.JSON(w, http.StatusCreated, rows[0])
}

// batchProcessReq is one process entry of a batch create. Position, when
// set, overrides the request-level shared position for that record.
type batchProcessReq struct {
	ProcessID string       `json:"processId"`
	Position  *PositionRef `json:"position"`
}

type rowBatchCreateReq struct {
	SubprocessID   string            `json:"subprocessId"`
	Processes      []batchProcessReq `json:"processes"`
	Task           string            `json:"task"`
	Position       PositionRef       `json:"position"`
	ExtraPositions []PositionRef     `json:"extraPositions"`
	Tools          []string          `json:"tools"`
	Regulations    []string          `json:"regulations"`
	FlowchartURL   string            `json:"flowchartUrl"`
	Order          *int              `json:"order"`
}

// CreateBatch — POST /responsibility/matrix/batch. One subprocess performed
// in several processes becomes one row per process, sharing the task and the
// rest of the fields. This is a manual dropdown path: every id must name a
// real catalog node and every process must already carry the subprocess in
// the tree (attach it on the processes page first).
func (h *MatrixHandler) CreateBatch(w http.ResponseWriter, r *http.Request) {
	var req rowBatchCreateReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	req.Task = strings.TrimSpace(req.Task)
	if req.Task == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "task_required", "task required", nil)
		return
	}
	if len(req.Processes) == 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "process_required", "at least one process required", nil)
		return
	}
	sub, ok := h.resolveNode(r, req.SubprocessID, KindSubprocess)
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "subprocessId does not name a catalog subprocess", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	now := time.Now().UTC()
	rows := make([]Row, 0, len(req.Processes))
	seen := make(map[string]bool, len(req.Processes))
	for _, p := range req.Processes {
		n, ok := h.resolveNode(r, p.ProcessID, KindProcess)
		if !ok || !sub.HasParent(n.ID) {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "every processId must name a catalog process carrying the subprocess", nil)
			return
		}
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		pos := req.Position
		if p.Position != nil {
			pos = *p.Position
		}
		row := Row{
			ID:             "RR" + uuid.NewString(),
			ProcessID:      n.ID,
			ProcessName:    n.Name,
			SubprocessID:   sub.ID,
			SubprocessName: sub.Name,
			Task:           req.Task,
			Position:       pos,
			ExtraPositions: cleanPositions(pos, req.ExtraPositions),
			Tools:          cleanLinks(req.Tools),
			Regulations:    cleanLinks(req.Regulations),
			FlowchartURL:   strings.TrimSpace(req.FlowchartURL),
			Source:         SourceManual,
			CreatedAt:      now,
			UpdatedAt:      now,
			UpdatedBy:      claims.Email,
		}
		if req.Order != nil {
			row.Order = *req.Order
		}
		rows = append(rows, row)
	}
	if err := h.repo.BulkUpsert(r.Context(), rows); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcast()
	h.enrichAuto(r.Context(), rows)
	httpx.JSON(w, http.StatusCreated, map[string]any{"rows": rows})
}

type rowPatchReq struct {
	ProcessID      *string        `json:"processId"`
	SubprocessID   *string        `json:"subprocessId"`
	ProcessName    *string        `json:"processName"`
	SubprocessName *string        `json:"subprocessName"`
	Task           *string        `json:"task"`
	Position       *PositionRef   `json:"position"`
	ExtraPositions *[]PositionRef `json:"extraPositions"` // replaces the whole list
	Tools          *[]string      `json:"tools"`
	Regulations    *[]string      `json:"regulations"`
	FlowchartURL   *string        `json:"flowchartUrl"`
	Order          *int           `json:"order"`
}

// Patch is both the everyday editor and the "fix unlinked later" path:
// setting processId / position.unitId (main or extra) on a red row links it.
func (h *MatrixHandler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req rowPatchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	row, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, ErrRowNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "unknown row", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	set := bson.M{"updated_at": time.Now().UTC(), "updated_by": claims.Email}

	if req.ProcessID != nil {
		if *req.ProcessID == "" {
			row.ProcessID = ""
			set["process_id"] = ""
		} else {
			n, ok := h.resolveNode(r, *req.ProcessID, KindProcess)
			if !ok {
				httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "processId does not name a catalog process", nil)
				return
			}
			row.ProcessID, row.ProcessName = n.ID, n.Name
			set["process_id"] = n.ID
			set["process_name"] = n.Name
		}
		// Changing the process invalidates a linked subprocess unless the
		// caller re-sets it in the same request.
		if req.SubprocessID == nil && row.SubprocessID != "" {
			row.SubprocessID = ""
			set["subprocess_id"] = ""
		}
	}
	if req.SubprocessID != nil {
		if *req.SubprocessID == "" {
			row.SubprocessID = ""
			set["subprocess_id"] = ""
		} else {
			n, ok := h.resolveNode(r, *req.SubprocessID, KindSubprocess)
			if !ok || !n.HasParent(row.ProcessID) {
				httpx.Error(w, http.StatusUnprocessableEntity, "unknown_node", "subprocessId does not name a subprocess of the row's process", nil)
				return
			}
			row.SubprocessID, row.SubprocessName = n.ID, n.Name
			set["subprocess_id"] = n.ID
			set["subprocess_name"] = n.Name
		}
	}
	if req.ProcessName != nil && row.ProcessID == "" {
		row.ProcessName = strings.TrimSpace(*req.ProcessName)
		set["process_name"] = row.ProcessName
	}
	if req.SubprocessName != nil && row.SubprocessID == "" {
		row.SubprocessName = strings.TrimSpace(*req.SubprocessName)
		set["subprocess_name"] = row.SubprocessName
	}
	if req.Task != nil {
		task := strings.TrimSpace(*req.Task)
		if task == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "task_required", "task required", nil)
			return
		}
		row.Task = task
		set["task"] = task
	}
	if req.Position != nil {
		row.Position = *req.Position
		set["position"] = *req.Position
	}
	if req.ExtraPositions != nil || req.Position != nil {
		extra := row.ExtraPositions
		if req.ExtraPositions != nil {
			extra = *req.ExtraPositions
		}
		row.ExtraPositions = cleanPositions(row.Position, extra)
		set["extra_positions"] = row.ExtraPositions
	}
	if req.Tools != nil {
		row.Tools = cleanLinks(*req.Tools)
		set["tools"] = row.Tools
	}
	if req.Regulations != nil {
		row.Regulations = cleanLinks(*req.Regulations)
		set["regulations"] = row.Regulations
	}
	if req.FlowchartURL != nil {
		row.FlowchartURL = strings.TrimSpace(*req.FlowchartURL)
		set["flowchart_url"] = row.FlowchartURL
	}
	if req.Order != nil {
		row.Order = *req.Order
		set["order"] = *req.Order
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	row.UpdatedAt = set["updated_at"].(time.Time)
	row.UpdatedBy = claims.Email
	h.broadcast()
	rows := []Row{row}
	h.enrichAuto(r.Context(), rows)
	httpx.JSON(w, http.StatusOK, rows[0])
}

// relinkReq describes a fan-out fix: after one row's position was corrected
// via the dropdown, apply the same pick to every other row still carrying the
// previous value, as its main or an extra position. MatchID targets rows
// linked to the old id (the "role changed" case); an empty MatchID with a
// MatchRaw targets unlinked rows whose raw sheet text normalizes to the
// same name (the "30 red Маркетолог rows" case).
type relinkReq struct {
	Field     string `json:"field"`     // "position" — the matrix holds roles only (G101)
	MatchID   string `json:"matchId"`   // previous unit id; "" = unlinked rows
	MatchRaw  string `json:"matchRaw"`  // previous raw sheet text, norm-compared when matchId is empty
	NewID     string `json:"newId"`     // the picked unit id / email
	ExcludeID string `json:"excludeId"` // the row already fixed by the per-row patch
}

// relinkSets computes the per-row $set documents for a relink request. Raw
// sheet text is kept untouched — the fix sets only the resolved id, same as
// the per-row patch path. The extra positions are scanned too, so a role
// repeated as a second role of other tasks heals as well.
func relinkSets(rows []Row, req relinkReq, now time.Time, by string) map[string]bson.M {
	key := normName(req.MatchRaw)
	matchPos := func(ref PositionRef) bool {
		if req.MatchID != "" {
			return ref.UnitID == req.MatchID
		}
		return ref.UnitID == "" && ref.Raw != "" && normName(ref.Raw) == key
	}
	out := make(map[string]bson.M)
	for _, row := range rows {
		if row.ID == req.ExcludeID {
			continue
		}
		set := bson.M{}
		if matchPos(row.Position) && row.Position.UnitID != req.NewID {
			set["position.unit_id"] = req.NewID
		}
		for i, p := range row.ExtraPositions {
			if matchPos(p) && p.UnitID != req.NewID {
				set[fmt.Sprintf("extra_positions.%d.unit_id", i)] = req.NewID
			}
		}
		if len(set) == 0 {
			continue
		}
		set["updated_at"] = now
		set["updated_by"] = by
		out[row.ID] = set
	}
	return out
}

// Relink — POST /responsibility/matrix/relink. The "also fix the others"
// half of the editor's fan-out prompt. Like Patch, the new id is not
// validated against the org tree / user list — the dropdown only offers
// real entries, and the never-block philosophy applies to manual writes.
func (h *MatrixHandler) Relink(w http.ResponseWriter, r *http.Request) {
	var req relinkReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Field != "position" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_field", "field must be position", nil)
		return
	}
	if req.NewID == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "new_id_required", "newId required", nil)
		return
	}
	// An empty match would sweep every row whose field is empty — refuse.
	if req.MatchID == "" && normName(req.MatchRaw) == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "match_required", "matchId or matchRaw required", nil)
		return
	}
	rows, err := h.repo.List(r.Context(), MatrixFilter{})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	sets := relinkSets(rows, req, time.Now().UTC(), claims.Email)
	if len(sets) == 0 {
		httpx.JSON(w, http.StatusOK, map[string]any{"updated": 0})
		return
	}
	updated, err := h.repo.UpdateEach(r.Context(), sets)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.broadcast()
	httpx.JSON(w, http.StatusOK, map[string]any{"updated": updated})
}

func (h *MatrixHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if _, err := h.repo.Get(r.Context(), id); errors.Is(err, ErrRowNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "unknown row", nil)
		return
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcast()
	w.WriteHeader(http.StatusNoContent)
}
