package paymentreq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

// The request's own files in its list (T7ce2e7ed): Sync brings the archive to
// the files 1C has now, SyncDraft to the files of a draft. Both compare the
// whole set, so a file added, replaced or taken away is noticed whichever way
// it happened, and a repeat changes nothing.

// errStaleSnapshot: 1C's answer was read before OpsCore's own last change of
// the request's files; it has to be read again.
var errStaleSnapshot = errors.New("the files were read before the last delivery")

// refLock names the lock of a request in 1C: whichever archive it ends up in —
// its own or its draft's — only one of Sync, Sent and FromOneC decides at once.
func refLock(ref string) string { return "ref:" + strings.ToLower(ref) }

// listHash fingerprints the list as 1C takes it.
func listHash(items []Item) string {
	raw, _ := json.Marshal(items)
	return sha256Hex(raw)
}

// reading is what the archive itself knows of a file's bytes.
func (a Archive) reading(sha string) *ReceiptDoc {
	for _, f := range a.Files {
		if f.SHA256 == sha && f.Doc != nil {
			return f.Doc
		}
	}
	for _, g := range a.Gone {
		if g.SHA256 == sha && g.Doc != nil {
			return g.Doc
		}
	}
	return nil
}

// docSnapshot is a request's files as 1C answered them.
type docSnapshot struct {
	// listed is every file 1C has, by SHA-256.
	listed map[string]bool
	// payment are the laid-out ones it has as payment instructions.
	payment map[string]bool
	// manual are the attached files to read, once each, SHA256 filled.
	manual []DraftFile
	zips   []DraftFile
}

func snapshotOf(got []DraftFile) docSnapshot {
	s := docSnapshot{listed: map[string]bool{}, payment: map[string]bool{}}
	manual := map[string]bool{}
	for _, f := range got {
		if f.Origin == OriginAuto {
			sha := strings.ToLower(f.SHA256)
			s.listed[sha] = true
			if f.Kind == DocKindPayment {
				s.payment[sha] = true
			}
			continue
		}
		if len(f.Data) == 0 {
			continue
		}
		body, size := bytes.NewReader(f.Data), int64(len(f.Data))
		f.SHA256 = sha256Hex(f.Data)
		s.listed[f.SHA256] = true
		switch {
		case files.PaymentArchive(body, size):
			s.zips = append(s.zips, f)
		case f.Kind == DocKindPayment || manual[f.SHA256]:
		case files.PaymentDocument(files.DetectStored(f.Data, f.Name), body, size):
			manual[f.SHA256] = true
			s.manual = append(s.manual, f)
		}
	}
	return s
}

// fromOneC sets up the archive of a request made in 1C.
func fromOneC(ref string) func(a *Archive) {
	return func(a *Archive) {
		if a.OneCRef == "" {
			a.OneCRef, a.Actor, a.FromOneC = strings.ToLower(ref), archiveActor, true
		}
	}
}

// Sync brings the request's list to the files 1C has: new ones are read, the
// ones gone leave the list, and the list goes to 1C when it changed. got is
// 1C's answer, fetched the moment before it was asked for.
func (s *ArchiveService) Sync(ctx context.Context, ref string, got []DraftFile, fetched time.Time) error {
	snap := snapshotOf(got)
	defer s.lock(refLock(ref))()
	id := oneCArchiveID(ref)
	a, err := s.store.ByRef(ctx, ref)
	switch {
	case err == nil:
		id = a.ID
	case !errors.Is(err, ErrArchiveNotFound):
		return err
	case len(snap.manual) == 0 && len(snap.zips) == 0:
		return nil
	}
	if err := s.syncFiles(ctx, id, ref, snap, fetched); err != nil {
		return err
	}
	for _, z := range snap.zips {
		if err := s.addZip(ctx, id, fromOneC(ref), z.Name, "", z.Data, snap.listed); err != nil {
			return err
		}
	}
	s.kick(id)
	return nil
}

func (s *ArchiveService) syncFiles(ctx context.Context, id, ref string, snap docSnapshot, fetched time.Time) error {
	defer s.lock(id)()
	a, fresh, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if fresh && len(snap.manual) == 0 {
		return nil
	}
	if a.FilesSentAt != nil && !a.FilesSentAt.Before(fetched) {
		return errStaleSnapshot
	}
	fromOneC(ref)(&a)
	attached := make(map[string]DraftFile, len(snap.manual))
	for _, f := range snap.manual {
		attached[f.SHA256] = f
	}
	sent := map[string]bool{}
	if a.Delivery != nil {
		for _, sha := range a.Delivery.Sent {
			sent[sha] = true
		}
	}

	changed := false
	var stale, written []string
	kept := make([]AutoFile, 0, len(a.Files)+len(snap.manual))
	have := map[string]bool{}
	for _, f := range a.Files {
		m, isAttached := attached[f.SHA256]
		stays := isAttached
		if !f.manual() {
			// One not delivered yet lives as long as its archive does.
			stays = snap.listed[f.SHA256] || !sent[f.SHA256] && snap.listed[f.Zip]
		}
		if !stays {
			a.forget(f)
			if f.ownsBlob() {
				stale = append(stale, f.FileID)
			}
			changed = true
			continue
		}
		if f.manual() && f.Name != m.Name {
			f.Name, changed = m.Name, true
		}
		if p := snap.payment[f.SHA256]; !f.manual() && f.Payment != p {
			f.Payment, changed = p, true
		}
		if f.State == AutoFailed && f.FileID != "" && readableLater(f.Error) {
			f.State, f.Attempts, f.NextAt, f.Error, changed = AutoPending, 0, nil, "", true
		}
		have[f.SHA256] = true
		kept = append(kept, f)
	}
	a.Files = kept
	if a.dropZips(func(z ArchiveZip) bool { return snap.listed[z.SHA256] }) {
		changed = true
	}
	for _, m := range snap.manual {
		if have[m.SHA256] {
			continue
		}
		mime := files.DetectStored(m.Data, m.Name)
		f := AutoFile{SHA256: m.SHA256, Name: m.Name, Mime: mime, Size: int64(len(m.Data))}
		if f, err = s.withReading(ctx, a, f); err == nil && f.State == AutoPending {
			// 1C may not have the bytes by the time the model gets to them.
			f, err = s.storeBlob(ctx, id, UnpackedFile{Name: m.Name, Mime: mime, SHA256: m.SHA256, Data: m.Data})
			f.State, f.Copy = AutoPending, true
			written = append(written, f.FileID)
		}
		if err != nil {
			s.dropBlobs(context.WithoutCancel(ctx), written)
			return err
		}
		f.Origin = OriginManual
		a.Files = append(a.Files, f)
		changed = true
	}
	if !changed {
		return nil
	}
	a.markList(s.now())
	if err := s.save(ctx, &a); err != nil {
		s.dropBlobs(context.WithoutCancel(ctx), written)
		return err
	}
	s.dropBlobs(ctx, stale)
	return nil
}

// dropZips takes off the archives stays refuses, unless files laid out of them
// are still there (1C drops an archive once it has them), and reports whether
// any went.
func (a *Archive) dropZips(stays func(z ArchiveZip) bool) bool {
	gone := map[string]bool{}
	a.Zips = slices.DeleteFunc(a.Zips, func(z ArchiveZip) bool {
		if stays(z) || slices.ContainsFunc(a.Files, func(f AutoFile) bool { return !f.manual() && f.Zip == z.SHA256 }) {
			return false
		}
		gone[z.SHA256] = true
		return true
	})
	a.Skipped = slices.DeleteFunc(a.Skipped, func(e SkippedEntry) bool { return gone[e.ZipSHA256] })
	return len(gone) > 0
}

// DraftFileAdded takes a file a draft has just got into its list. A ZIP is
// unpacked in the background; the form follows the progress.
func (s *ArchiveService) DraftFileAdded(ctx context.Context, f files.File) {
	defer s.lock(f.ScopeRef)()
	if err := s.syncDraft(context.WithoutCancel(ctx), f.ScopeRef, ""); err != nil {
		slog.Error("paymentreq.draft_files_sync_failed", "draft", f.ScopeRef, "err", err)
	}
}

// SyncDraft brings the draft's list to its files: the ones added before the
// list read them, and the unpacking a restart cut, are picked up here. While
// an archive is being unpacked it leaves things as they are.
func (s *ArchiveService) SyncDraft(ctx context.Context, draftID string) {
	unlock, ok := s.tryLock(draftID)
	if !ok {
		return
	}
	defer unlock()
	if err := s.syncDraft(ctx, draftID, ""); err != nil {
		slog.Error("paymentreq.draft_files_sync_failed", "draft", draftID, "err", err)
	}
}

// DraftFileRemoved takes a file about to be deleted off the draft's list, an
// archive together with the files laid out of it.
func (s *ArchiveService) DraftFileRemoved(ctx context.Context, draftID, fileID string) error {
	defer s.lock(draftID)()
	return s.syncDraft(ctx, draftID, fileID)
}

// syncDraft does the work of the three above, passing over the file without.
// The caller holds the archive's lock.
func (s *ArchiveService) syncDraft(ctx context.Context, draftID, without string) error {
	a, _, err := s.load(ctx, draftID)
	if err != nil {
		return err
	}
	if a.OneCRef != "" {
		// 1C has the request: its files are the ones that count now.
		return nil
	}
	list, err := s.files.ListByScope(ctx, files.ScopePaymentRequestDraft, draftID)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(f files.File) bool { return f.ID == without })
	alive := make(map[string]bool, len(list))
	for _, f := range list {
		alive[f.ID] = true
	}
	gone := func(id string) bool { return !alive[id] }

	changed := false
	var stale []string
	known := map[string]bool{}
	zips := map[string]bool{}
	for _, z := range a.Zips {
		if alive[z.FileID] {
			zips[z.SHA256] = true
			// One seen unpacking under the lock was cut by a restart.
			known[z.FileID] = z.State != ZipUnpacking
		}
	}
	kept := make([]AutoFile, 0, len(a.Files))
	for _, f := range a.Files {
		n := len(f.Same)
		f.Same = slices.DeleteFunc(slices.Clone(f.Same), gone)
		changed = changed || len(f.Same) != n
		if f.manual() && gone(f.FileID) || !f.manual() && !zips[f.Zip] {
			changed = true
			if f.ownsBlob() {
				stale = append(stale, f.FileID)
			}
			if len(f.Same) == 0 {
				a.forget(f)
				continue
			}
			// The same bytes are attached to the draft besides.
			f.Origin, f.Zip, f.Payment = OriginManual, "", false
			f.FileID, f.Same = f.Same[0], f.Same[1:]
		}
		if f.manual() {
			known[f.FileID] = true
		}
		for _, id := range f.Same {
			known[id] = true
		}
		kept = append(kept, f)
	}
	a.Files = kept
	if a.dropZips(func(z ArchiveZip) bool { return zips[z.SHA256] }) {
		changed = true
	}

	var unpack []files.File
	for _, m := range list {
		if known[m.ID] {
			continue
		}
		if m.MimeType == files.MimeZip {
			unpack = append(unpack, m)
			continue
		}
		data, err := s.readFile(ctx, m)
		if errors.Is(err, files.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if !files.PaymentDocument(m.MimeType, bytes.NewReader(data), int64(len(data))) {
			continue
		}
		changed = true
		sha := sha256Hex(data)
		if i := slices.IndexFunc(a.Files, func(f AutoFile) bool { return f.SHA256 == sha }); i >= 0 {
			a.Files[i].Same = append(a.Files[i].Same, m.ID)
			continue
		}
		f, err := s.withReading(ctx, a, AutoFile{SHA256: sha, Name: m.Name, Mime: m.MimeType,
			Size: int64(len(data)), FileID: m.ID, Origin: OriginManual})
		if err != nil {
			return err
		}
		a.Files = append(a.Files, f)
		a.Actor = m.UploadedBy
	}
	if changed {
		a.DraftID = draftID
		if err := s.save(ctx, &a); err != nil {
			return err
		}
		s.dropBlobs(ctx, stale)
		s.kick(draftID)
	}
	for _, z := range unpack {
		if without != "" {
			// It may repeat the archive just taken off, and be wanted now.
			s.seenZips.Delete(z.ID)
		}
		s.unpackDraftZip(z)
	}
	return nil
}

// unpackDraftZip unpacks a draft's archive in the background, once per process.
func (s *ArchiveService) unpackDraftZip(f files.File) {
	if _, seen := s.seenZips.LoadOrStore(f.ID, true); seen {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.base, 5*time.Minute)
		defer cancel()
		data, err := s.readFile(ctx, f)
		if err == nil {
			err = s.addZip(ctx, f.ScopeRef, func(a *Archive) { a.DraftID, a.Actor = f.ScopeRef, f.UploadedBy }, f.Name, f.ID, data, nil)
		}
		if err != nil {
			s.seenZips.Delete(f.ID)
			slog.Error("paymentreq.archive_unpack_failed", "draft", f.ScopeRef, "file", f.ID, "err", err)
		}
	}()
}
