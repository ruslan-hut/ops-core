// Package sections is the one place that decides who may open a restricted
// section of OpsCore — Review (IT), Marketing (influence), and the ones to come.
//
// A section is declared in code (Registry); who may open it is data an admin
// edits: org units (with everything beneath them) and individual people. The
// rule only ever grants: there is no deny list, and a system admin is not let
// in by the role — they manage the rules and enter a section only when a rule
// names them, as with payment requests. The exception is a section marked
// AdminsIn (the knowledge graph while it is being built and tested): admins
// enter it by role, the rule adds everyone else.
//
// A module may keep sources of its own on top (payment requests: the 1C role,
// the chief's post, the named approver). Such a section is listed with
// ManagedByModule and its rule here is not consulted yet.
package sections

// Section keys. A key is stable: rules, documents and the frontend refer to it.
const (
	Review          = "review"
	Influence       = "influence"
	PaymentRequests = "payment_requests"
	// KnowledgeGraph covers the /graph screens and their API, the bot-guide
	// on the web (/guide) and in Telegram. Editing the graph additionally
	// takes the graph_editor grant.
	KnowledgeGraph = "knowledge_graph"
	// OneCAudit is «Аудит 1С»: the 1C audit agent's reports, checks and
	// runs, and the owner's decisions on them. The agent's account enters
	// through the rule like everyone else.
	OneCAudit = "onec_audit"
	// Security is the information-security controls: for now the office
	// PCs' cleanup runs (package workstations). Admins by role, plus whom
	// the rule names — the auditor who checks the cleanup.
	Security = "security"
)

// Section is one entry of the registry.
type Section struct {
	Key string `json:"key"`
	// Path is the frontend route the section opens, without a leading slash.
	Path string `json:"path"`
	// ManagedByModule marks a section whose access the module still decides
	// itself; the admin screen shows it read-only.
	ManagedByModule bool `json:"managedByModule,omitempty"`
	// AdminsIn lets system admins in by role; the rule names everyone else.
	AdminsIn bool `json:"adminsIn,omitempty"`
}

// Registry lists every restricted section, in menu order.
var Registry = []Section{
	{Key: Review, Path: "review"},
	{Key: Influence, Path: "influence"},
	{Key: PaymentRequests, Path: "payment-requests", ManagedByModule: true},
	{Key: KnowledgeGraph, Path: "graph", AdminsIn: true},
	{Key: OneCAudit, Path: "onec-audit"},
	{Key: Security, Path: "security", AdminsIn: true},
}

// Lookup returns the registry entry for key.
func Lookup(key string) (Section, bool) {
	for _, s := range Registry {
		if s.Key == key {
			return s, true
		}
	}
	return Section{}, false
}

// Known reports whether key names a section of the registry.
func Known(key string) bool {
	_, ok := Lookup(key)
	return ok
}
