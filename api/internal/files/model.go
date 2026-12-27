// Package files implements attachment storage — binary blobs that hang
// off a Task, Comment, Project or Document. Storage is hybrid: blobs up
// to InlineMaxBytes live inline on the file doc (cheap, one collection,
// backup-for-free), anything larger streams into the database's GridFS
// bucket and the file doc carries only metadata plus the `in_gridfs`
// marker. The public API (upload/download/list/delete) is identical for
// both paths — callers never see the split. GridFS chunks ride the same
// database, so mongodump-based backups still cover everything.
package files

import "time"

// Allowed scope codes — where a file can be attached. Adding a new
// scope means adding a permission gate via ParentResolver below.
const (
	ScopeTask    = "task"
	ScopeComment = "comment"
	ScopeProject = "project"
	// ScopeDocument — images referenced by company-document sections
	// (documents package). Written by the document commit path, read by
	// every authenticated user through the same download endpoint.
	ScopeDocument = "document"
	// ScopePaymentRequestDraft — the document photo or file of a payment
	// request an employee prepares (paymentreq drafts). Only its author
	// reads it; attaching and deleting stop once the draft is sent, since
	// the files then travel to 1C with it.
	ScopePaymentRequestDraft = "payment_request_draft"
	// ScopePaymentRequest — a 1C payment request's invoice files, copied
	// from 1C so a second look does not call it again (scopeRef = the
	// request's 1C ref). Written and served only by paymentreq, which
	// gates them on the request: not a scope /files reads or attaches to.
	ScopePaymentRequest = "payment_request"
	// ScopePaymentRequestAuto — a file paymentreq unpacked from a request's
	// ZIP archive (origin auto), scopeRef its archive id. Served only by
	// paymentreq, like ScopePaymentRequest.
	ScopePaymentRequestAuto = "payment_request_auto"
)

// KnownScope reports whether scope is one files can hang off.
func KnownScope(scope string) bool {
	switch scope {
	case ScopeTask, ScopeComment, ScopeProject, ScopeDocument, ScopePaymentRequestDraft:
		return true
	}
	return false
}

// MaxFileBytes caps the per-file size at upload. Raised from the
// original 10 MiB so video walkthroughs (screen recordings run tens of
// MB) can be attached; large files go to GridFS, so Mongo's 16 MiB
// document ceiling no longer binds the cap. Raising it further needs a
// matching LimitRequestBody bump in deploy/apache-opscore.conf.
const MaxFileBytes int64 = 200 * 1024 * 1024

// InlineMaxBytes is the storage-split threshold: blobs at or under it
// are stored inline on the file doc (the original behaviour — every
// pre-existing file is inline), larger ones stream into GridFS. Must
// stay well below Mongo's 16 MiB document limit.
const InlineMaxBytes int64 = 10 * 1024 * 1024

// AllowedMimeTypes is the whitelist enforced at upload. Photos are
// the spec's "must support" set; video is optional but included so
// the bot's video walkthroughs can be attached. PDF + plaintext are
// thrown in because every internal tool ends up needing them for
// shared briefs.
//
// Anything outside this list returns 415 unsupported_mime.
var AllowedMimeTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/gif":       true,
	"image/webp":      true,
	"image/heic":      true, // iPhone default — converted client-side rarely; accept native
	"video/mp4":       true,
	"video/webm":      true,
	"video/quicktime": true,
	"application/pdf": true,
	"text/plain":      true,
}

// File is the persisted attachment record. `Data` carries the actual
// bytes; everything else is metadata used by the UI / permission
// checks / listing. JSON marshalling explicitly hides Data (it goes
// out via the dedicated download endpoint, not embedded in list
// responses).
type File struct {
	ID         string    `bson:"_id"         json:"id"`
	Name       string    `bson:"name"        json:"name"`
	MimeType   string    `bson:"mime_type"   json:"mimeType"`
	SizeBytes  int64     `bson:"size_bytes"  json:"sizeBytes"`
	UploadedBy string    `bson:"uploaded_by" json:"uploadedBy"`
	UploadedAt time.Time `bson:"uploaded_at" json:"uploadedAt"`

	// Scope + ScopeRef link this file to its parent. The pair is
	// indexed so List-by-parent is fast. Permission to read / mutate
	// the file is derived from the parent — file-level ACLs don't
	// exist by design.
	Scope    string `bson:"scope"     json:"scope"`
	ScopeRef string `bson:"scope_ref" json:"scopeRef"`

	// ParentTaskID — denormalised id of the task this file ultimately
	// belongs to. For scope=task, it equals ScopeRef. For scope=
	// comment, it's the owning task of that comment. Lets the
	// /files?inTask=<id> batch fetch all attachments (task-level and
	// every comment thread) in one query, instead of N round-trips.
	// Populated by the upload handler from the resolver.
	ParentTaskID string `bson:"parent_task_id,omitempty" json:"parentTaskId,omitempty"`

	// Data is the raw blob for inline-stored files (≤ InlineMaxBytes).
	// Hidden in JSON so the list endpoint can stream metadata without
	// paging in megabytes per row. Empty when InGridFS is set.
	Data []byte `bson:"data,omitempty" json:"-"`

	// InGridFS marks blobs stored in the GridFS bucket (under this
	// file's ID) instead of the inline Data field. Set by the repo on
	// the large-upload path; drives StreamTo and the delete cascade.
	InGridFS bool `bson:"in_gridfs,omitempty" json:"-"`
}

// MimeAllowed reports whether the MIME type passes the whitelist.
// Falsy for empty input — a client uploading a typeless blob gets
// rejected with the same 415 as an unknown type.
func MimeAllowed(mime string) bool {
	return AllowedMimeTypes[mime]
}
