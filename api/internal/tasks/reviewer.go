package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// reviewerField is the wire shape of `reviewer` on create and patch, where
// "absent" and "null" mean different things: on create absent takes the
// default (DefaultReviewer) and null asks for no review; on patch absent
// keeps the current reviewer and null clears it. A plain *Person can't tell
// the two apart, hence the raw message.
type reviewerField json.RawMessage

func (f *reviewerField) UnmarshalJSON(b []byte) error {
	*f = append((*f)[:0], b...)
	return nil
}

// sent reports whether the request carried the field at all.
func (f reviewerField) sent() bool { return len(f) > 0 }

// person decodes a sent field: nil for null or a blank email.
func (f reviewerField) person() (*Person, bool) {
	if bytes.Equal(bytes.TrimSpace(f), []byte("null")) {
		return nil, true
	}
	var p Person
	if err := json.Unmarshal(f, &p); err != nil {
		return nil, false
	}
	p.Email = strings.TrimSpace(p.Email)
	if p.Email == "" {
		return nil, true
	}
	return &p, true
}

// ReviewerOrg is what DefaultReviewer asks the org structure about the author
// and the people doing the task. A nil answer knows nobody.
type ReviewerOrg struct {
	// Oversees answers "does the author manage this person's work".
	Oversees func(email string) bool
	// LeadOf names the team lead over this person (orgstructure.Tree.TeamLeadOf),
	// "" for none.
	LeadOf func(email string) string
}

// DefaultReviewer is who signs a new task off when nobody chose.
//
// The author, when someone doing it is on their team — they head that person's
// unit, or they are a team lead and the person is anywhere in their department
// (a team lead hands work across the department and accepts it back).
// Otherwise the team lead over the first doer who has one that isn't doing it
// too — whoever asked for it, the work is answered for upwards (Tab29e940).
// The team lead is the doer's, never the project's: a project spans departments.
//
// Anyone else's task has no reviewer and is closed by whoever does it: a task
// one makes for oneself, an ops task, one the system created on no one's
// behalf, an agent's (its ReviewerOrg comes without LeadOf), and work in a unit
// with no team lead. Choosing a reviewer stays open to the author on create
// and to whoever may change it after.
func DefaultReviewer(authorEmail, authorName string, tags []string, responsible []Person, org ReviewerOrg) *Person {
	if authorEmail == "" || authorEmail == "system" || IsOps(tags) || isAmong(authorEmail, responsible) {
		return nil
	}
	if org.Oversees != nil {
		for _, p := range responsible {
			if org.Oversees(p.Email) {
				return &Person{Email: authorEmail, Name: authorName}
			}
		}
	}
	if org.LeadOf != nil {
		for _, p := range responsible {
			lead := strings.TrimSpace(org.LeadOf(p.Email))
			if lead == "" || isAmong(lead, responsible) {
				continue
			}
			if strings.EqualFold(lead, authorEmail) {
				return &Person{Email: authorEmail, Name: authorName}
			}
			return &Person{Email: lead}
		}
	}
	return nil
}

// Within narrows the team lead to whom the task can show: none on a task closed
// on its own, only the circle's on a closed project's (they could not open it
// otherwise). The author's own sign-off is not narrowed: they wrote it.
func (o ReviewerOrg) Within(restricted, projectClosed bool, circle []string) ReviewerOrg {
	if o.LeadOf == nil || (!restricted && !projectClosed) {
		return o
	}
	if restricted {
		o.LeadOf = nil
		return o
	}
	leadOf := o.LeadOf
	o.LeadOf = func(email string) string {
		lead := leadOf(email)
		if !slices.ContainsFunc(circle, func(e string) bool { return strings.EqualFold(e, lead) }) {
			return ""
		}
		return lead
	}
	return o
}

// ClaimsReviewerOrg is DefaultReviewer's org for the caller of a request: whom
// they oversee from their token (claimsOverseer) and the team leads from the
// tree. An agent's account gets no team lead: its tasks carry on as its own.
func ClaimsReviewerOrg(c *httpx.Claims, org UnitLookup) ReviewerOrg {
	o := ReviewerOrg{Oversees: claimsOverseer(c, org)}
	if !auth.IsAgent(c) {
		o.LeadOf = teamLeadOf(org)
	}
	return o
}

// RecordReviewerOrg is DefaultReviewer's org for an author who isn't making the
// request (the recurring worker, a hand-off): both answers from the tree.
func RecordReviewerOrg(org UnitLookup, author string) ReviewerOrg {
	return ReviewerOrg{Oversees: recordOverseer(org, author), LeadOf: teamLeadOf(org)}
}

// claimsOverseer is whether the person is on the caller's team (auth.InTeam)
// or in a unit whose work the caller manages (auth.ManagesUnit). A nil lookup
// places nobody, so the caller oversees nobody.
func claimsOverseer(c *httpx.Claims, org UnitLookup) func(email string) bool {
	return func(email string) bool {
		if org == nil {
			return false
		}
		unit := org.UnitOfEmail(email)
		return auth.InTeam(c, unit) || auth.ManagesUnit(c, unit)
	}
}

// WorkOverseer is the optional half of an org lookup that answers the same
// question from stored rows, for paths with no token (the recurring worker).
type WorkOverseer interface {
	ManagesWorkOf(managerEmail, doerEmail string) bool
}

// recordOverseer is the author's oversees from the tree; nil when the lookup
// can't tell, which oversees nobody.
func recordOverseer(org UnitLookup, author string) func(email string) bool {
	wo, ok := org.(WorkOverseer)
	if !ok {
		return nil
	}
	return func(email string) bool { return wo.ManagesWorkOf(author, email) }
}

// LeadLookup is the optional half of an org lookup that knows who leads a
// person's work (orgstructure.Resolver.TeamLeadOfEmail). Without it nobody has
// a team lead.
type LeadLookup interface {
	TeamLeadOfEmail(email string) string
}

func teamLeadOf(org UnitLookup) func(email string) string {
	ll, ok := org.(LeadLookup)
	if !ok {
		return nil
	}
	return ll.TeamLeadOfEmail
}

// isAmong reports whether email is one of the people, case-insensitive.
func isAmong(email string, people []Person) bool {
	for _, p := range people {
		if email != "" && strings.EqualFold(p.Email, email) {
			return true
		}
	}
	return false
}

// ChiefLookup is the optional half of an org lookup that knows who a person
// answers to (orgstructure.Tree.ChiefOf). Without it nobody gets a chief.
type ChiefLookup interface {
	ChiefOfEmail(email string) string
}

// chiefOfDoers is the chief of the first person doing the task who has one that
// isn't doing it too — who hears about its deadline. Empty when there is none,
// and on a task they couldn't open (aboveDoers). Ops tasks have none.
func chiefOfDoers(org UnitLookup, t Task) string {
	cl, ok := org.(ChiefLookup)
	if !ok {
		return ""
	}
	return aboveDoers(t, cl.ChiefOfEmail)
}

// EscalationManagers is who an automatic escalation reaches beyond the people
// on the task: from L1 the team lead over the doer, from L2 also the chief of
// the doer's unit — each the first doer's who has one (aboveDoers). leadOf and
// chiefOf may be nil (no tree). Deduplicated; may name someone on the task, the
// caller merges.
func EscalationManagers(t Task, level int, leadOf, chiefOf func(email string) string) []string {
	var out []string
	add := func(e string) {
		if e != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, e) }) {
			out = append(out, e)
		}
	}
	if leadOf != nil && level >= 1 {
		add(aboveDoers(t, leadOf))
	}
	if chiefOf != nil && level >= 2 {
		add(aboveDoers(t, chiefOf))
	}
	return out
}

// ReviewEscalationManager is who an overdue review reaches above its reviewer:
// the team lead over the reviewer, else their chief — never the reviewer, and
// under the limits EscalationManagers keeps (aboveDoers): nobody on a task
// closed on its own or an ops task, only one in a closed project's circle.
// Empty with no reviewer; leadOf and chiefOf may be nil (no tree).
func ReviewEscalationManager(t Task, leadOf, chiefOf func(email string) string) string {
	if t.Reviewer == nil {
		return ""
	}
	// aboveDoers over the reviewer alone.
	r := t
	r.Responsible = []Person{*t.Reviewer}
	for _, above := range []func(string) string{leadOf, chiefOf} {
		if above == nil {
			continue
		}
		if who := aboveDoers(r, above); who != "" {
			return who
		}
	}
	return ""
}

// aboveDoers is the person above names for the first doer who has one that
// isn't doing it too. Empty on a task they couldn't open — closed on its own,
// or in a closed project they are outside of — and on an ops task.
func aboveDoers(t Task, above func(email string) string) string {
	if t.Restricted || IsOps(t.Tags) {
		return ""
	}
	for _, p := range t.Responsible {
		who := strings.TrimSpace(above(p.Email))
		if who == "" || isAmong(who, t.Responsible) {
			continue
		}
		if t.ProjectRestricted && !slices.ContainsFunc(t.ProjectPeople, func(e string) bool { return strings.EqualFold(e, who) }) {
			continue
		}
		return who
	}
	return ""
}

// handedOffReviewer is the reviewer a task should gain when its author stops
// doing it. A task the author made for themselves has no reviewer (no one signs
// off their own work); once they step out of the doers and leave it to others,
// the ordinary default applies, as DefaultReviewer picks it for the new doers.
// Nil when nothing changes: a reviewer is already set, the author was not doing
// it, or still is. org is the author's, as DefaultReviewer takes it.
func handedOffReviewer(t Task, next []Person, org ReviewerOrg) *Person {
	if t.Reviewer != nil || !isAmong(t.CreatedBy, t.Responsible) || isAmong(t.CreatedBy, next) {
		return nil
	}
	return DefaultReviewer(t.CreatedBy, authorName(t), t.Tags, next, org.Within(t.Restricted, t.ProjectRestricted, t.ProjectPeople))
}

// authorReviewerOrg is the task's author's ReviewerOrg: from the caller's token
// when the author is the one changing it, else from the tree.
func (h *Handler) authorReviewerOrg(c *httpx.Claims, t Task) ReviewerOrg {
	if c != nil && strings.EqualFold(c.Email, t.CreatedBy) {
		return ClaimsReviewerOrg(c, h.lookup())
	}
	return RecordReviewerOrg(h.lookup(), t.CreatedBy)
}

// namedReviewer gives a reviewer the server picked its name, when it has none
// and the handler can look it up.
func (h *Handler) namedReviewer(ctx context.Context, p *Person) *Person {
	if p == nil || p.Name != "" || h.personName == nil {
		return p
	}
	named := *p
	named.Name = h.personName(ctx, p.Email)
	return &named
}

// authorName is the author's display name as the task's first history row
// recorded it; empty when the history doesn't say.
func authorName(t Task) string {
	for _, h := range t.History {
		if strings.EqualFold(h.By, t.CreatedBy) && h.ByName != "" {
			return h.ByName
		}
	}
	return ""
}

// effectiveReviewer is the reviewer a pending patch leaves on the task.
func effectiveReviewer(t Task, set map[string]any) *Person {
	if v, ok := set["reviewer"]; ok {
		p, _ := v.(*Person)
		return p
	}
	return t.Reviewer
}

// effectiveResponsible is the responsible list a pending patch leaves on the
// task.
func effectiveResponsible(t Task, set map[string]any) []Person {
	if v, ok := set["responsible"].([]Person); ok {
		return v
	}
	return t.Responsible
}

// AwaitsSignOffBy reports whether the task sits in awaiting_review waiting for
// this person, its reviewer. One with no reviewer (it reached review before they
// existed) waits for nobody in particular: whoever manages it may close it.
func (t Task) AwaitsSignOffBy(email string) bool {
	return t.Status == StatusAwaitingReview && t.Reviewer != nil && email != "" &&
		strings.EqualFold(t.Reviewer.Email, email)
}

// sameReviewer reports whether a patch leaves the reviewer as it was.
func sameReviewer(a, b *Person) bool {
	if a == nil || b == nil {
		return a == b
	}
	return strings.EqualFold(a.Email, b.Email)
}
