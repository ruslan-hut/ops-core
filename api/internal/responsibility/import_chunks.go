package responsibility

import (
	"sync"
	"time"
)

// Commit payloads above the per-request caps arrive in chunks: the client
// generates a session id, streams sequential batches, and the server applies
// the combined payload atomically when the last chunk lands. Accumulating
// server-side (instead of committing each batch) keeps `replace` mode and the
// merge-identity planning correct — they need the whole payload at once.

// chunkSessionTTL bounds how long an unfinished session may sit in memory.
const chunkSessionTTL = 15 * time.Minute

// maxCommitChunks bounds the envelope so a bogus `chunks` can't pin a
// session open forever.
const maxCommitChunks = 200

// commitChunkMeta is the transport envelope shared by both commit endpoints.
// All-zero means a plain single-shot commit.
type commitChunkMeta struct {
	SessionID string `json:"sessionId,omitempty"`
	Chunk     int    `json:"chunk,omitempty"`
	Chunks    int    `json:"chunks,omitempty"`
}

func (m commitChunkMeta) chunked() bool {
	return m.SessionID != "" || m.Chunk != 0 || m.Chunks != 0
}

// commitSession accumulates one client's chunked commit. Only the fields of
// the entity being imported are used.
type commitSession struct {
	mode    string
	next    int // next expected chunk, 1-based
	total   int
	touched time.Time

	matrixRows   []MatrixCommitRow
	matrixNodes  []MatrixCommitNode
	catalogNodes []CatalogCommitNode
}

// chunkStore holds in-flight chunked commits, keyed by caller identity +
// client session id. In-process state is fine here for the same reason as
// the vacations quota lock: the deployment is a single API instance.
type chunkStore struct {
	mu       sync.Mutex
	sessions map[string]*commitSession
}

func newChunkStore() *chunkStore {
	return &chunkStore{sessions: make(map[string]*commitSession)}
}

// push validates the envelope, folds this chunk's payload into the session
// via add, and returns the completed session once the last chunk arrived
// (nil while more chunks are pending). A non-empty errCode rejects the chunk;
// the session is dropped so the client restarts cleanly with a fresh id.
// count reports the accumulated payload size for the total-rows cap.
func (c *chunkStore) push(
	key, mode string,
	meta commitChunkMeta,
	now time.Time,
	add func(*commitSession),
	count func(*commitSession) int,
) (*commitSession, string) {
	if meta.SessionID == "" || len(meta.SessionID) > 64 ||
		meta.Chunks < 2 || meta.Chunks > maxCommitChunks ||
		meta.Chunk < 1 || meta.Chunk > meta.Chunks {
		return nil, "invalid_chunk"
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for k, s := range c.sessions {
		if now.Sub(s.touched) > chunkSessionTTL {
			delete(c.sessions, k)
		}
	}

	s, ok := c.sessions[key]
	if !ok {
		if meta.Chunk != 1 {
			return nil, "invalid_chunk"
		}
		s = &commitSession{mode: mode, next: 1, total: meta.Chunks}
		c.sessions[key] = s
	}
	if s.total != meta.Chunks || s.mode != mode || s.next != meta.Chunk {
		delete(c.sessions, key)
		return nil, "invalid_chunk"
	}

	add(s)
	if count(s) > maxImportRows {
		delete(c.sessions, key)
		return nil, "too_many_rows"
	}
	s.next++
	s.touched = now

	if meta.Chunk == s.total {
		delete(c.sessions, key)
		return s, ""
	}
	return nil, ""
}
