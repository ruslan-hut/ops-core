package responsibility

import (
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves the legacy read contract. Since the catalog rework it
// reads through MapService — live catalog when populated, frozen
// process_map doc otherwise.
type Handler struct{ maps *MapService }

func NewHandler(maps *MapService) *Handler { return &Handler{maps: maps} }

// GetMap returns the full responsibility map (macros, roles, glossary,
// situations, grey-zones).
func (h *Handler) GetMap(w http.ResponseWriter, r *http.Request) {
	m, err := h.maps.Get(r.Context())
	if err == ErrNotSeeded {
		httpx.Error(w, http.StatusNotFound, "not_found", "responsibility map not seeded", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	httpx.JSON(w, http.StatusOK, m)
}

// GetMacro returns one macro plus the situations and grey-zones that mention
// any of its processes — so a single page render doesn't have to fetch the
// whole map.
func (h *Handler) GetMacro(w http.ResponseWriter, r *http.Request) {
	name := httpx.PathParam(r, "macro")
	m, err := h.maps.Get(r.Context())
	if err == ErrNotSeeded {
		httpx.Error(w, http.StatusNotFound, "not_found", "responsibility map not seeded", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	macro, ok := m.Macros[name]
	if !ok {
		httpx.Error(w, http.StatusNotFound, "not_found", "unknown macro", nil)
		return
	}
	procNames := make(map[string]struct{}, len(macro.Processes))
	for _, p := range macro.Processes {
		procNames[p.Name] = struct{}{}
	}
	var sits []Situation
	for _, s := range m.Situations {
		if _, hit := procNames[s.Process]; hit {
			sits = append(sits, s)
		}
	}
	// Grey-zones in the source data don't carry a process pointer, so we
	// best-effort match by substring on title/description. Cheap and the
	// field is omitempty when nothing matches.
	var gz []GreyZone
	for _, z := range m.GreyZones {
		for n := range procNames {
			if strings.Contains(z.Title, n) || strings.Contains(z.Description, n) {
				gz = append(gz, z)
				break
			}
		}
	}
	httpx.JSON(w, http.StatusOK, MacroDetail{
		Name:       name,
		Owner:      macro.Owner,
		Processes:  macro.Processes,
		Situations: sits,
		GreyZones:  gz,
	})
}
