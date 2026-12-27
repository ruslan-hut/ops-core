package graph

import (
	"encoding/json"
	"errors"
	"fmt"
)

// SupportedContract is the schema edition this code was written against.
// A file whose passport names another edition is refused at preview time —
// the schema may have moved, and importing it blind is exactly the failure
// the update procedure (§3) forbids.
const SupportedContract = "Контракт індексу графа v1.3"

// ErrNoPassport: the file carries no build passport (v/built/contract).
var ErrNoPassport = errors.New("graph: file has no build passport")

// ErrContract: the passport names a contract edition other than the one
// this code supports.
type ErrContract struct{ Got, Want string }

func (e ErrContract) Error() string {
	return fmt.Sprintf("graph: contract %q is not the supported %q", e.Got, e.Want)
}

// File is graph.json as the pipeline writes it (Contract v1.3). Field tags
// are the real JSON names. Document content fields (one, sum, tables,
// roles_raw) are deliberately absent from FRes: the portal never stores
// them, so closed data stays out of the graph by construction.
type File struct {
	Passport
	Legend  map[string]string `json:"legend"`
	Proc    []FProc           `json:"proc"`
	Sub     []FSub            `json:"sub"`
	Role    []FRole           `json:"role"`
	Emp     []FEmp            `json:"emp"`
	Res     []FRes            `json:"res"`
	NewRes  []FNewRes         `json:"new_res"`
	ProcReg []FProcReg        `json:"proc_reg"`
	Conc    []FConc           `json:"conc"`
	Defects []FDefect         `json:"defects"`
	Task    []FTask           `json:"task"`
	Edges   []FEdge           `json:"edges"`
	Stats   FStats            `json:"stats"`
	Dir     []FDir            `json:"dir"`
}

// FProc is a process node: id P###, name, the owner's role name as the
// sheet wrote it, and the build's counters.
type FProc struct {
	ID        string `json:"id"`
	N         string `json:"n"`
	OwnerRole string `json:"owner_role"`
	IdxTasks  int    `json:"idx_tasks"`
	IdxNoDoc  int    `json:"idx_nodoc"`
	IdxSub    int    `json:"idx_sub"`
	IdxPos    int    `json:"idx_pos"`
}

// FSub is a subprocess under one process: id SP###, the stable name id
// SN### (one per unique name), the name and its canonical spelling.
type FSub struct {
	ID    string `json:"id"`
	N     string `json:"n"`
	Proc  string `json:"proc"`
	Sid   string `json:"sid"`
	Canon string `json:"canon"`
}

// FRole is a position: id RL###, name, counters.
type FRole struct {
	ID         string `json:"id"`
	N          string `json:"n"`
	IdxTasks   int    `json:"idx_tasks"`
	IdxWithDoc int    `json:"idx_withdoc"`
	IdxNoDoc   int    `json:"idx_nodoc"`
}

// FEmp is a named employee: id EM###, full name, the role names they hold.
type FEmp struct {
	ID    string   `json:"id"`
	N     string   `json:"n"`
	Roles []string `json:"roles"`
}

// FRes is a document (matrix R### or catalog K###).
type FRes struct {
	ID         string   `json:"id"`
	T          string   `json:"t"`
	Alias      []string `json:"alias"`
	IdxTasks   int      `json:"idx_tasks"`
	IdxPos     int      `json:"idx_pos"`
	IdxSub     int      `json:"idx_sub"`
	IdxProc    int      `json:"idx_proc"`
	Prov       string   `json:"prov"`
	Addr       string   `json:"addr"`
	Src        string   `json:"src"`
	Enriched   bool     `json:"enriched"`
	Type       string   `json:"type"`
	DocStatus  string   `json:"doc_status"`
	Sens       string   `json:"sens"`
	Lang       string   `json:"lang"`
	Level      string   `json:"level,omitempty"`
	Aud        string   `json:"aud,omitempty"`
	Upd        string   `json:"upd"`
	Struct     *string  `json:"struct"`
	Nid        string   `json:"nid"`
	AddrSrc    string   `json:"addr_src"`
	InCatalog  *bool    `json:"in_catalog"`
	CatPos     int      `json:"cat_pos"`
	CatT       string   `json:"cat_t"`
	Dirs       []string `json:"dirs"`
	Sect       string   `json:"sect"`
	MergedFrom []string `json:"merged_from"`
	FoundIn    Flex     `json:"found_in"`
	St         string   `json:"st"`
	InMatrix   *bool    `json:"in_matrix"`
	SubPages   []string `json:"sub_pages"`
	Out        []FOut   `json:"out"`
}

// FOut is an outbound link of a document with its context.
type FOut struct {
	U   string `json:"u"`
	Ctx string `json:"ctx"`
}

// FNewRes is a document discovered through an inbound link (NR-##).
type FNewRes struct {
	ID       string `json:"id"`
	T        string `json:"t"`
	Prov     string `json:"prov"`
	Addr     string `json:"addr"`
	Type     string `json:"type"`
	St       string `json:"st"`
	FoundIn  Flex   `json:"found_in"`
	Src      string `json:"src"`
	InMatrix bool   `json:"in_matrix"`
}

// Flex is a field the pipeline writes as either one string or a list of
// strings (found_in is a document id for most entries and a list for
// merged ones). Decodes both; null → nil.
type Flex []string

func (f *Flex) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*f = nil
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = Flex{s}
		return nil
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	*f = Flex(list)
	return nil
}

// FProcReg records which document regulates a process as a whole.
type FProcReg struct {
	Proc  string `json:"proc"`
	N     string `json:"n"`
	Res   string `json:"res"`
	Where string `json:"where"`
	How   string `json:"how"`
}

// FConc is a concept: id C###, canonical name, kind, alias spellings, and
// the documents that define / assume it.
type FConc struct {
	ID    string   `json:"id"`
	N     string   `json:"n"`
	Kind  string   `json:"kind"`
	Alias []string `json:"alias"`
	DefBy []string `json:"def_by"`
	AsmBy []string `json:"asm_by"`
	Layer string   `json:"layer,omitempty"`
}

// FDefect is one registry row (Contract §4.8).
type FDefect struct {
	ID   string   `json:"id"`
	Ref  string   `json:"ref"`
	Key  string   `json:"key"`
	Cls  string   `json:"cls"`
	Obj  string   `json:"obj"`
	T    string   `json:"t"`
	Eff  string   `json:"eff"`
	Src  string   `json:"src"`
	Proc []string `json:"proc"`
}

// FTask is one sheet task: id T####, sheet row, text, position name,
// employee name, subprocess name, document pairs [docId, origin], process
// names it belongs to.
type FTask struct {
	ID    string      `json:"id"`
	Row   int         `json:"row"`
	T     string      `json:"t"`
	Pos   string      `json:"pos"`
	Emp   string      `json:"emp"`
	Sub   string      `json:"sub"`
	Docs  [][2]string `json:"docs"`
	Procs []string    `json:"procs"`
}

// FEdge is one edge: r type, a → b, s source, c confidence, plus the
// optional class/origin/why of reg edges, the confirmation record of req
// edges and the context of links.
type FEdge struct {
	R      string  `json:"r"`
	A      string  `json:"a"`
	B      string  `json:"b"`
	S      string  `json:"s"`
	C      float64 `json:"c"`
	K      string  `json:"k,omitempty"`
	O      string  `json:"o,omitempty"`
	Why    string  `json:"why,omitempty"`
	Status string  `json:"status,omitempty"`
	By     string  `json:"by,omitempty"`
	On     string  `json:"on,omitempty"`
	E      string  `json:"e,omitempty"`
	Cand   string  `json:"cand,omitempty"`
	Ctx    string  `json:"ctx,omitempty"`
}

// FDir is a training direction with its material (unique pages) and
// position (register rows) counts.
type FDir struct {
	ID  string `json:"id"`
	N   string `json:"n"`
	Mat int    `json:"mat"`
	Pos int    `json:"pos"`
}

// FStats is the stats block: flat integers plus two nested maps. Decoded
// loosely so a new counter in a later build does not break the import.
type FStats map[string]json.RawMessage

// Int returns the integer counter under key, or (0, false).
func (s FStats) Int(key string) (int, bool) {
	raw, ok := s[key]
	if !ok {
		return 0, false
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false
	}
	return n, true
}

// Map returns a nested counter map under key (defects_by_key, link_origin).
func (s FStats) Map(key string) map[string]int {
	raw, ok := s[key]
	if !ok {
		return nil
	}
	var m map[string]int
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

// Decode parses graph.json and validates the passport. It never parses
// document content fields (they are not in FRes) and refuses a file whose
// contract edition differs from SupportedContract.
func Decode(data []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("graph: parse: %w", err)
	}
	if f.V == "" || f.Built == "" || f.Contract == "" {
		return nil, ErrNoPassport
	}
	if f.Contract != SupportedContract {
		return nil, ErrContract{Got: f.Contract, Want: SupportedContract}
	}
	return &f, nil
}
