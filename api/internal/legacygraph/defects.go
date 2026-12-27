package legacygraph

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Defect classes, derived from real data-quality signals at build time.
// Nothing is persisted: the id is a deterministic hash of class + subject,
// so the same defect keeps the same id across rebuilds (spec М-10) with
// zero storage.
const (
	DefectUnlinkedPosition = "unlinked_position"
	DefectUnlinkedProcess  = "unlinked_process"
	DefectUnlinkedWorker   = "unlinked_worker"
	DefectTaskNoDocument   = "task_no_document"
	DefectZeroCoverage     = "zero_coverage"
	DefectDocNotRegistered = "doc_not_registered"
	DefectDuplicateTask    = "duplicate_task"
	DefectNodeNoOwner      = "node_no_owner"
)

// Defect is one registry row.
type Defect struct {
	ID          string `json:"id"` // "C-" + 8 hex of sha256(class|subject)
	Class       string `json:"class"`
	SubjectKey  string `json:"subjectKey"`
	SubjectName string `json:"subjectName"`
	Detail      string `json:"detail,omitempty"`
}

// defectID derives the stable identifier: deterministic, storage-free,
// never reused for a different subject.
func defectID(class, subjectKey string) string {
	sum := sha256.Sum256([]byte(class + "|" + subjectKey))
	return "C-" + hex.EncodeToString(sum[:4])
}

// buildDefects derives the registry and the per-node reverse index.
// touches lists every node key the defect should surface on — the envelope
// returns defects with every method, so the bot never has to remember to
// ask separately.
func buildDefects(idx *Index, in Input, mergeSeen map[string][]string) {
	byClass := map[string]int{}
	add := func(class, subjectKey, subjectName, detail string, touches ...string) {
		d := Defect{
			ID: defectID(class, subjectKey), Class: class,
			SubjectKey: subjectKey, SubjectName: subjectName, Detail: detail,
		}
		idx.Defects = append(idx.Defects, d)
		byClass[class]++
		seen := map[string]bool{subjectKey: true}
		idx.DefectsBy[subjectKey] = append(idx.DefectsBy[subjectKey], d.ID)
		for _, t := range touches {
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			idx.DefectsBy[t] = append(idx.DefectsBy[t], d.ID)
		}
	}

	for _, r := range in.Rows {
		entry := idx.Tasks[r.ID]
		if entry == nil {
			continue
		}
		touches := []string{r.ProcessID, r.SubprocessID, entry.PositionKey}
		if r.Position.Raw != "" && r.Position.UnitID == "" {
			add(DefectUnlinkedPosition, r.ID, r.Task, "position not linked to 1C: "+r.Position.Raw, touches...)
		}
		if (r.ProcessName != "" && r.ProcessID == "") || (r.SubprocessName != "" && r.SubprocessID == "") {
			add(DefectUnlinkedProcess, r.ID, r.Task, "process/subprocess not linked to catalog: "+r.ProcessName+" / "+r.SubprocessName, touches...)
		}
		workers := append([]responsibility.EmployeeRef{r.Employee}, r.ExtraEmployees...)
		for _, w := range workers {
			if w.Raw != "" && w.Email == "" {
				add(DefectUnlinkedWorker, r.ID, r.Task, "worker not linked to a user: "+w.Raw, touches...)
				break
			}
		}
		if !entry.HasDoc {
			add(DefectTaskNoDocument, r.ID, r.Task, "no document attached", touches...)
		}
	}

	// Zero coverage: one defect per subprocess, no matter how many parents
	// share it (extraParentIds put the same pair under each parent), with
	// every parent process and owner as touches. Process ids are sorted so
	// the registry order is deterministic across rebuilds of the same data.
	procIDs := make([]string, 0, len(idx.Coverage))
	for procID := range idx.Coverage {
		procIDs = append(procIDs, procID)
	}
	sort.Strings(procIDs)
	zeroTouch := map[string][]string{}
	zeroName := map[string]string{}
	var zeroOrder []string
	for _, procID := range procIDs {
		proc := idx.Processes[procID]
		for _, p := range idx.Coverage[procID] {
			if p.Tasks == 0 {
				if _, seen := zeroTouch[p.SubprocessID]; !seen {
					zeroOrder = append(zeroOrder, p.SubprocessID)
					zeroName[p.SubprocessID] = p.Name
				}
				zeroTouch[p.SubprocessID] = append(zeroTouch[p.SubprocessID], procID, ownerTouch(proc))
			}
		}
	}
	for _, subID := range zeroOrder {
		add(DefectZeroCoverage, subID, zeroName[subID], "subprocess has no matrix rows", zeroTouch[subID]...)
	}

	docKeys := make([]string, 0, len(idx.Documents))
	for key := range idx.Documents {
		docKeys = append(docKeys, key)
	}
	sort.Strings(docKeys)
	for _, key := range docKeys {
		d := idx.Documents[key]
		if strings.HasPrefix(key, keyLinkDoc) && d.TaskTotal > 0 {
			add(DefectDocNotRegistered, key, d.Title, "matrix link has no registered portal document")
		}
	}

	dupKeys := make([]string, 0)
	for mk, rowIDs := range mergeSeen {
		if len(rowIDs) > 1 {
			dupKeys = append(dupKeys, mk)
		}
	}
	sort.Strings(dupKeys)
	for _, mk := range dupKeys {
		rowIDs := mergeSeen[mk]
		sort.Strings(rowIDs)
		name := mk
		if entry := idx.Tasks[rowIDs[0]]; entry != nil {
			name = entry.Name
		}
		add(DefectDuplicateTask, keyDupSubject+mk, name, "rows share one identity: "+strings.Join(rowIDs, ", "), rowIDs...)
	}

	for _, n := range in.Nodes {
		if n.Kind == responsibility.KindProcess && n.Owner.Raw == "" && n.Owner.UnitID == "" {
			add(DefectNodeNoOwner, n.ID, n.Name, "process has no owner")
		}
	}

	idx.Global.DefectsTotal = len(idx.Defects)
	idx.Global.DefectsByClass = byClass
	idx.defectByID = make(map[string]*Defect, len(idx.Defects))
	for i := range idx.Defects {
		idx.defectByID[idx.Defects[i].ID] = &idx.Defects[i]
	}
}

func ownerTouch(proc *ProcNode) string {
	if proc == nil {
		return ""
	}
	return proc.OwnerKey
}
