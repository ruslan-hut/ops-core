package onecaudit

import (
	"regexp"
	"strings"
)

// Ref is a reference written into a record: a catalog item or document of
// 1C (Type "Catalog.Контрагенты") or an infobase user (Type "User"), by UUID.
// Its text form is Type:UUID — Catalog.Контрагенты:8f1c2d3e-…, User:8f1c….
// The web finds them by this pattern (shared/audit-refs.ts holds the same
// one) and shows a name in their place; the agent only ever sees the UUID.
type Ref struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// String is the reference's text form.
func (r Ref) String() string { return r.Type + ":" + r.ID }

// RefTypes are the kinds of metadata objects a reference may point at.
var RefTypes = []string{
	"Catalog", "Document", "ChartOfAccounts", "ChartOfCharacteristicTypes",
	"ChartOfCalculationTypes", "ExchangePlan", "BusinessProcess", "Task",
}

// UserRefType marks an infobase user.
const UserRefType = "User"

const uuidPattern = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`

var refExact = regexp.MustCompile(
	`^((?:(?:` + strings.Join(RefTypes, "|") + `)\.[\p{L}_][\p{L}\p{N}_]*)|` + UserRefType + `):(` + uuidPattern + `)$`)

// ParseRef reads one reference in its text form.
func ParseRef(s string) (Ref, bool) {
	m := refExact.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Ref{}, false
	}
	return Ref{Type: m[1], ID: strings.ToLower(m[2])}, true
}
