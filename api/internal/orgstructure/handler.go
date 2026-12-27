package orgstructure

import (
	"context"
	"net/http"
	"sort"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// PeopleLookup resolves 1C employee refs to display identity. Defined here
// as an interface so this package keeps its one-way dependency direction —
// `auth` must not be imported from the package that `auth` will soon
// consult for scope.
type PeopleLookup interface {
	// ByOneCRef returns display name and email keyed by 1C ref. Refs with
	// no user row are simply absent from the map.
	ByOneCRef(ctx context.Context, refs []string) (map[string]Person, error)
}

// Person is the display identity behind an employee ref.
type Person struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// Handler serves the read-only org tree. There is no write surface: 1C owns
// the structure, and the only way in is the integration endpoints.
type Handler struct {
	resolver *Resolver
	people   PeopleLookup
}

func NewHandler(resolver *Resolver, people PeopleLookup) *Handler {
	return &Handler{resolver: resolver, people: people}
}

// node is one unit in the response, pre-joined with everything a client
// needs to render a tree without a second request or an N+1 walk.
type node struct {
	ID       string   `json:"id"`
	ParentID string   `json:"parentId,omitempty"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Active   bool     `json:"active"`
	Depth    int      `json:"depth"`
	Children []string `json:"children,omitempty"`
	// IsChiefPosition marks this row as its department's chief post.
	// ResolvedHeadRef is the employee who actually has authority over the
	// unit — the holder of the nearest chief position walking up.
	IsChiefPosition bool `json:"isChiefPosition,omitempty"`
	// IsTeamLeadPosition marks a team lead's post (1C's `Тимлид`).
	IsTeamLeadPosition bool     `json:"isTeamLeadPosition,omitempty"`
	ResolvedHeadRef    string   `json:"resolvedHeadRef,omitempty"`
	Members            []string `json:"members,omitempty"`
}

// unitOption is a unit stripped of everyone in it — an id, a label, and where
// it sits. Deliberately separate from `node`: this shape carries no people, so
// it can be handed to any authenticated caller.
type unitOption struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Depth  int    `json:"depth"`
	Active bool   `json:"active"`
	Path   string `json:"path"`
}

// kindOf is the kind a client is shown: a department for a top-level unit or
// a підрозділ (a unit with units inside it), a position otherwise. The stored
// kind comes from the parent pointer alone and calls a підрозділ a position.
func kindOf(tree *Tree, id string) string {
	if tree.IsGroup(id) {
		return KindDepartment
	}
	return KindPosition
}

// Units returns the labels only — no members, no heads, no emails.
//
// Open to any authenticated user, unlike Tree. The distinction that makes that
// safe is precisely the omission: department and position *names* are already
// visible to everyone through the unit label on a task, whereas Tree answers
// "who reports to whom", which is staff-directory information. A business
// process owned by two departments needs the former to be nameable by the
// employee who wrote it, and nothing more.
func (h *Handler) Units(w http.ResponseWriter, r *http.Request) {
	tree := h.resolver.Tree()
	out := make([]unitOption, 0, tree.Size())

	var walk func(id string, depth int, prefix string)
	walk = func(id string, depth int, prefix string) {
		u, ok := tree.Lookup(id)
		if !ok {
			return
		}
		path := u.Name
		if prefix != "" {
			path = prefix + " / " + u.Name
		}
		out = append(out, unitOption{
			ID: id, Name: u.Name, Kind: kindOf(tree, id),
			Depth: depth, Active: u.Active, Path: path,
		})
		for _, child := range tree.ChildrenOf(id) {
			walk(child, depth+1, path)
		}
	}
	for _, root := range tree.Roots() {
		walk(root, 0, "")
	}

	httpx.JSON(w, http.StatusOK, map[string]any{"units": out})
}

// Tree returns the whole structure: units in render order, the people
// referenced by them, and any broken references.
//
// Problems are included deliberately. The ingest path accepts whatever 1C
// sends, so a client rendering this tree is the most likely place someone
// notices a department is missing its parent.
func (h *Handler) Tree(w http.ResponseWriter, r *http.Request) {
	tree := h.resolver.Tree()

	refs := map[string]bool{}
	nodes := make([]node, 0, tree.Size())

	// Walk from the roots so the response arrives in render order and the
	// client doesn't have to sort or nest anything itself.
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		u, ok := tree.Lookup(id)
		if !ok {
			return
		}
		members := tree.MembersOf(id)
		for _, ref := range members {
			refs[ref] = true
		}
		resolved := tree.HeadOf(id)
		if resolved != "" {
			refs[resolved] = true
		}
		children := tree.ChildrenOf(id)
		nodes = append(nodes, node{
			ID: id, ParentID: u.ParentID, Name: u.Name, Kind: kindOf(tree, id),
			Active: u.Active, Depth: depth, Children: children,
			IsChiefPosition: u.IsChiefPosition, IsTeamLeadPosition: u.IsTeamLeadPosition,
			ResolvedHeadRef: resolved, Members: members,
		})
		for _, child := range children {
			walk(child, depth+1)
		}
	}
	for _, root := range tree.Roots() {
		walk(root, 0)
	}

	people := map[string]Person{}
	if h.people != nil && len(refs) > 0 {
		list := make([]string, 0, len(refs))
		for ref := range refs {
			list = append(list, ref)
		}
		sort.Strings(list)
		resolved, err := h.people.ByOneCRef(r.Context(), list)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "people lookup failed", nil)
			return
		}
		people = resolved
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"units":    nodes,
		"roots":    tree.Roots(),
		"people":   people,
		"problems": tree.Problems(),
		"builtAt":  h.resolver.BuiltAt(),
	})
}
