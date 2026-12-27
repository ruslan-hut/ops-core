package files

import (
	"context"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// TaskCommentResolver bundles the two repos files needs to gate on
// — the tasks collection (for scope=task) and the same tasks
// collection again (for scope=comment, since comments live inline on
// the task doc). One adapter struct lets main.go construct the files
// handler with a single dependency.
//
// Permission model:
//   - scope=task: anyone with auth.CanProgressTask can attach — the
//     people doing the work post their screenshots, not only whoever
//     manages the task; anyone who can see the task (tasks.CanView) can
//     read attachments.
//   - scope=comment: same task-level gate, plus a chief who may only read
//     the task, on their own comment (canAttachToComment). Comments inherit
//     the parent task's visibility.
type TaskCommentResolver struct {
	tasks    *tasks.Repo
	projects *projects.Repo
	docs     DocLookup
	drafts   DraftLookup
}

// DraftLookup is the narrow view of payment request drafts (paymentreq) for
// scope=payment_request_draft, declared here so the import direction stays
// paymentreq → files.
type DraftLookup interface {
	CanReadDraft(ctx context.Context, c *httpx.Claims, id string) bool
	CanAttachToDraft(ctx context.Context, c *httpx.Claims, id string) bool
}

// WithPaymentRequestDrafts wires the draft lookup.
func (r *TaskCommentResolver) WithPaymentRequestDrafts(d DraftLookup) *TaskCommentResolver {
	r.drafts = d
	return r
}

// DocLookup is the narrow view of the document portal this package needs
// for scope=document gating. Declared here (not in documents) so the
// import direction stays documents → files; main.go passes the documents
// handler through WithDocuments. A restricted document's images follow the
// document: only its section reads them.
type DocLookup interface {
	CanReadDocument(ctx context.Context, c *httpx.Claims, id string) bool
	CanAttachToDocument(ctx context.Context, c *httpx.Claims, id string) bool
}

func NewTaskCommentResolver(t *tasks.Repo, p *projects.Repo) *TaskCommentResolver {
	return &TaskCommentResolver{tasks: t, projects: p}
}

// WithDocuments wires the document lookup for scope=document files.
func (r *TaskCommentResolver) WithDocuments(d DocLookup) *TaskCommentResolver {
	r.docs = d
	return r
}

// CanReadParent: a task or comment file is readable by whoever may read
// the task (tasks.CanView). Comments inherit the gate of their owning task
// (see findTaskByCommentID below).
func (r *TaskCommentResolver) CanReadParent(ctx context.Context, claims *httpx.Claims, scope, scopeRef string) bool {
	if claims == nil || claims.Email == "" {
		return false
	}
	switch scope {
	case ScopeTask:
		t, err := r.tasks.Get(ctx, scopeRef)
		return err == nil && tasks.CanView(claims, t)
	case ScopeComment:
		t, ok := r.findTaskByCommentID(ctx, scopeRef)
		return ok && tasks.CanView(claims, t)
	case ScopeProject:
		if r.projects == nil {
			return false
		}
		p, err := r.projects.Get(ctx, scopeRef)
		return err == nil && projects.CanView(claims, p)
	case ScopeDocument:
		// A document's images are read by whoever reads the document:
		// everyone, or its section for a restricted one.
		return r.docs != nil && r.docs.CanReadDocument(ctx, claims, scopeRef)
	case ScopePaymentRequestDraft:
		return r.drafts != nil && r.drafts.CanReadDraft(ctx, claims, scopeRef)
	}
	return false
}

// CanAttachToParent: for tasks and comments, the same gate as moving the
// task along (CanProgressTask). For comments, only the comment author
// attaches files at the moment of comment creation — but we don't enforce
// author-match here because the comment handler controls that flow. Anyone
// who can progress the task can hang a comment-file off it after the fact
// (e.g. evidence onto an existing comment thread).
func (r *TaskCommentResolver) CanAttachToParent(ctx context.Context, claims *httpx.Claims, scope, scopeRef string) bool {
	if claims == nil || claims.Email == "" {
		return false
	}
	switch scope {
	case ScopeTask:
		t, err := r.tasks.Get(ctx, scopeRef)
		if err != nil {
			return false
		}
		// The author's files go on after creating the task, whoever they named.
		z := tasks.Zone(t)
		return auth.CanProgressTask(claims, z) || (auth.CanCommentTask(claims, z) && strings.EqualFold(claims.Email, t.CreatedBy))
	case ScopeComment:
		t, ok := r.findTaskByCommentID(ctx, scopeRef)
		return ok && canAttachToComment(claims, t, scopeRef)
	case ScopeProject:
		if r.projects == nil {
			return false
		}
		p, err := r.projects.Get(ctx, scopeRef)
		if err != nil {
			return false
		}
		return auth.CanLeadProject(claims, p.Zone())
	case ScopeDocument:
		// Whoever may edit the document: an admin, a chief, or an editor of
		// one of its projects — and only if they may read it.
		return r.docs != nil && r.docs.CanAttachToDocument(ctx, claims, scopeRef)
	case ScopePaymentRequestDraft:
		return r.drafts != nil && r.drafts.CanAttachToDraft(ctx, claims, scopeRef)
	}
	return false
}

// canAttachToComment: whoever can progress the task, on any of its comments. A
// chief who can comment without that right (tasks.CanComment), a reader
// through a visibility level, and the author who no longer does the work get
// their own comment only: a screenshot belongs
// with what they wrote, and they have no say over what others wrote.
func canAttachToComment(c *httpx.Claims, t tasks.Task, commentID string) bool {
	zone := tasks.Zone(t)
	if auth.CanProgressTask(c, zone) {
		return true
	}
	if c == nil || !(auth.IsChief(c) || strings.EqualFold(c.Email, t.CreatedBy)) || !tasks.CanComment(c, t) {
		return false
	}
	for _, comment := range t.Comments {
		if comment.ID == commentID {
			return strings.EqualFold(comment.Author, c.Email)
		}
	}
	return false
}

// findTaskByCommentID is the cheap-and-correct way to resolve a
// comment's parent: scan the few tasks that share the comment id
// prefix. Comments are embedded inline on the task doc, so we have
// to walk. In practice the call is O(1) — Mongo can index inside the
// comments array via {"comments.id": id}, which we add at boot in
// mongox/indexes.
func (r *TaskCommentResolver) findTaskByCommentID(ctx context.Context, commentID string) (tasks.Task, bool) {
	id := strings.TrimSpace(commentID)
	if id == "" {
		return tasks.Task{}, false
	}
	t, err := r.tasks.GetByCommentID(ctx, id)
	if err != nil {
		return tasks.Task{}, false
	}
	return t, true
}

// ResolveParentTaskID — pin the ultimate owning task id for a given
// scope. For task-scope it's just the scopeRef back; for comment-
// scope we walk to the owning task. Empty string when the parent
// can't be resolved (caller should have already failed permission).
func (r *TaskCommentResolver) ResolveParentTaskID(ctx context.Context, scope, scopeRef string) string {
	switch scope {
	case ScopeTask:
		return scopeRef
	case ScopeComment:
		t, ok := r.findTaskByCommentID(ctx, scopeRef)
		if !ok {
			return ""
		}
		return t.ID
	}
	return ""
}
