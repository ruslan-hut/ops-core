package responsibility

import (
	"testing"
	"time"
)

func pushRows(c *chunkStore, key string, chunk, chunks, n int, now time.Time) (*commitSession, string) {
	return c.push(key, ModeMerge, commitChunkMeta{SessionID: "s1", Chunk: chunk, Chunks: chunks}, now,
		func(s *commitSession) { s.matrixRows = append(s.matrixRows, make([]MatrixCommitRow, n)...) },
		func(s *commitSession) int { return len(s.matrixRows) },
	)
}

func TestChunkStoreSequentialCommit(t *testing.T) {
	c := newChunkStore()
	now := time.Now()

	s, code := pushRows(c, "a", 1, 3, 10, now)
	if s != nil || code != "" {
		t.Fatalf("chunk 1: s=%v code=%q", s, code)
	}
	s, code = pushRows(c, "a", 2, 3, 10, now)
	if s != nil || code != "" {
		t.Fatalf("chunk 2: s=%v code=%q", s, code)
	}
	s, code = pushRows(c, "a", 3, 3, 10, now)
	if code != "" || s == nil {
		t.Fatalf("chunk 3: s=%v code=%q", s, code)
	}
	if len(s.matrixRows) != 30 {
		t.Fatalf("combined rows = %d, want 30", len(s.matrixRows))
	}
	if len(c.sessions) != 0 {
		t.Fatalf("session not cleaned up: %d left", len(c.sessions))
	}
}

func TestChunkStoreRejectsBadEnvelope(t *testing.T) {
	c := newChunkStore()
	now := time.Now()

	// First chunk must be #1.
	if _, code := pushRows(c, "a", 2, 3, 1, now); code != "invalid_chunk" {
		t.Fatalf("out-of-order start: code=%q", code)
	}
	// chunks < 2 is not a chunked commit.
	if _, code := c.push("a", ModeMerge, commitChunkMeta{SessionID: "s1", Chunk: 1, Chunks: 1}, now,
		func(*commitSession) {}, func(*commitSession) int { return 0 }); code != "invalid_chunk" {
		t.Fatalf("chunks=1: code=%q", code)
	}
	// Sequence gap drops the session.
	pushRows(c, "a", 1, 3, 1, now)
	if _, code := pushRows(c, "a", 3, 3, 1, now); code != "invalid_chunk" {
		t.Fatalf("gap: code=%q", code)
	}
	if len(c.sessions) != 0 {
		t.Fatalf("broken session not dropped")
	}
	// Mode flip mid-session drops it too.
	pushRows(c, "a", 1, 2, 1, now)
	if _, code := c.push("a", ModeReplace, commitChunkMeta{SessionID: "s1", Chunk: 2, Chunks: 2}, now,
		func(*commitSession) {}, func(*commitSession) int { return 0 }); code != "invalid_chunk" {
		t.Fatalf("mode flip: code=%q", code)
	}
}

func TestChunkStoreTotalRowCap(t *testing.T) {
	c := newChunkStore()
	now := time.Now()

	pushRows(c, "a", 1, 2, maxImportRows, now)
	if _, code := pushRows(c, "a", 2, 2, 1, now); code != "too_many_rows" {
		t.Fatalf("over cap: code=%q", code)
	}
	if len(c.sessions) != 0 {
		t.Fatalf("over-cap session not dropped")
	}
}

func TestChunkStoreExpiry(t *testing.T) {
	c := newChunkStore()
	start := time.Now()

	pushRows(c, "a", 1, 2, 1, start)
	// A later push (any key) sweeps expired sessions; the stale session is
	// gone, so its next chunk is rejected as an out-of-order start.
	later := start.Add(chunkSessionTTL + time.Minute)
	if _, code := pushRows(c, "a", 2, 2, 1, later); code != "invalid_chunk" {
		t.Fatalf("expired session: code=%q", code)
	}
}

func TestChunkStoreKeysAreIsolated(t *testing.T) {
	c := newChunkStore()
	now := time.Now()

	pushRows(c, "a", 1, 2, 5, now)
	pushRows(c, "b", 1, 2, 7, now)
	s, code := pushRows(c, "a", 2, 2, 5, now)
	if code != "" || s == nil || len(s.matrixRows) != 10 {
		t.Fatalf("key a: s=%+v code=%q", s, code)
	}
	s, code = pushRows(c, "b", 2, 2, 7, now)
	if code != "" || s == nil || len(s.matrixRows) != 14 {
		t.Fatalf("key b: s=%+v code=%q", s, code)
	}
}
