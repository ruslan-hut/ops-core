package responsibility

import "context"

// Holder is one current occupant of a 1C position — derived from the live
// org tree, never persisted (a stored copy goes stale on any 1C change).
type Holder struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// OrgInfo resolves 1C position references for the computed legacy view and
// the matrix's auto-assignment column — declared here (the consuming
// package) and satisfied by an adapter in main.go over
// orgstructure.Resolver + auth.Repo, same pattern as the rolemigration
// adapters.
type OrgInfo interface {
	// PositionName returns the display name of a position unit, "" if the
	// id is unknown to the tree.
	PositionName(id string) string
	// PositionHolders returns everyone whose primary post is this position,
	// empty when the post is vacant or the id unknown.
	PositionHolders(ctx context.Context, id string) []Holder
}

// MapService serves the legacy /responsibility-map contract from the live
// process catalog, falling back to the frozen process_map document while the
// catalog is empty. Consumers (the /responsibility screen, task-new
// cascades, tasks.MacroOwnerResolver) keep their URL and shape; the first
// catalog import flips them onto live data.
type MapService struct {
	catalog *CatalogRepo
	legacy  *Repo
	org     OrgInfo
}

func NewMapService(catalog *CatalogRepo, legacy *Repo, org OrgInfo) *MapService {
	return &MapService{catalog: catalog, legacy: legacy, org: org}
}

func (s *MapService) Get(ctx context.Context) (*Map, error) {
	nodes, err := s.catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return s.legacy.Get(ctx)
	}
	return computeMap(ctx, nodes, s.org), nil
}

// OwnerOf keeps the tasks.MacroOwnerResolver contract: the owner label of
// the named macro, "" when unknown. Errors are silent for the same reason
// as Repo.OwnerOf — a task write must not fail because the map is briefly
// unavailable.
func (s *MapService) OwnerOf(ctx context.Context, macro string) string {
	if macro == "" {
		return ""
	}
	m, err := s.Get(ctx)
	if err != nil || m == nil {
		return ""
	}
	if mc, ok := m.Macros[macro]; ok {
		return mc.Owner
	}
	return ""
}

// ownerLabel is the display rule used everywhere the computed view names an
// owner: the linked position's current name when resolvable, else the raw
// text the sheet carried.
func ownerLabel(ref PositionRef, org OrgInfo) string {
	if ref.UnitID != "" && org != nil {
		if name := org.PositionName(ref.UnitID); name != "" {
			return name
		}
	}
	return ref.Raw
}

// computeMap assembles the legacy Map shape from catalog nodes. Roles is
// the distinct owner labels in first-seen (sheet) order; Glossary carries a
// {name, title, email} record per linked owner whose position currently has
// a holder — replacing the hand-maintained seed glossary with live 1C data.
func computeMap(ctx context.Context, nodes []Node, org OrgInfo) *Map {
	children := make(map[string][]Node)
	for _, n := range nodes {
		children[n.ParentID] = append(children[n.ParentID], n)
		// A shared process renders under every macro it belongs to.
		for _, p := range n.ExtraParentIDs {
			if p != n.ParentID {
				children[p] = append(children[p], n)
			}
		}
	}

	m := &Map{Macros: make(map[string]Macro)}
	seenRole := make(map[string]bool)
	glossary := make(map[string]any)

	addRole := func(ref PositionRef) string {
		label := ownerLabel(ref, org)
		if label == "" || seenRole[label] {
			return label
		}
		seenRole[label] = true
		m.Roles = append(m.Roles, label)
		if ref.UnitID != "" && org != nil {
			if holders := org.PositionHolders(ctx, ref.UnitID); len(holders) > 0 {
				glossary[label] = map[string]any{"name": holders[0].Name, "title": label, "email": holders[0].Email}
			}
		}
		return label
	}

	for _, macroNode := range children[""] {
		if macroNode.Kind != KindMacro {
			continue
		}
		macro := Macro{Owner: addRole(macroNode.Owner)}
		for _, procNode := range children[macroNode.ID] {
			proc := Process{
				Name:     procNode.Name,
				Owner:    addRole(procNode.Owner),
				OwnerRaw: procNode.Owner.Raw,
			}
			for _, subNode := range children[procNode.ID] {
				proc.Subprocesses = append(proc.Subprocesses, subNode.Name)
			}
			macro.Processes = append(macro.Processes, proc)
		}
		m.Macros[macroNode.Name] = macro
	}
	if len(glossary) > 0 {
		m.Glossary = glossary
	}
	return m
}
