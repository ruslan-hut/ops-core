package wikigraph

import (
	"sort"
	"strconv"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// DefectiveRow reports whether a defect makes its matrix row a "defective
// row" (G47, Тестсьют v1.12 T-18): a row the guide cannot answer "who is
// responsible" for — an error in the owner column (key оунер, bound to a
// row) or a task with no position (key без_посади). Process-level owner
// defects, wrong links, empty sources and the rest are not defective rows.
// The second value is the row's sheet number, 0 when the row is unknown.
func (x *Index) DefectiveRow(d *graph.Defect) (int, bool) {
	var ref string
	switch d.Key {
	case "оунер":
		if len(d.Tasks) == 0 {
			return 0, false
		}
		ref = d.Tasks[0]
	case "без_посади":
		ref = d.Obj
		if len(d.Tasks) > 0 {
			ref = d.Tasks[0]
		}
	default:
		return 0, false
	}
	if t := x.Tasks[x.Resolve(ref)]; t != nil && t.Row > 0 {
		return t.Row, true
	}
	if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(d.Obj, "рядок"))); err == nil {
		return n, true
	}
	return 0, true
}

// DefectiveRows lists the sheet numbers of the defective rows that touch a
// node, ascending and without repeats; an unknown row number is left out.
func (x *Index) DefectiveRows(key string) []int {
	seen := map[int]bool{}
	var out []int
	for _, id := range x.DefectsBy[key] {
		d := x.Defects[id]
		if d == nil || d.Status == graph.DefectResolved {
			continue
		}
		if n, ok := x.DefectiveRow(d); ok && n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

func joinInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ", ")
}
