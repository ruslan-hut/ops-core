// Package mcpserver exposes the knowledge graph (wikigraph) and, opt-in,
// the work-task board to an external AI agent over the Model Context
// Protocol. It is a transport: every answer comes from wikigraph.Methods
// or the task adapters, in the one uniform Envelope.
package mcpserver

import "github.com/ruslan-hut/ops-core/api/internal/wikigraph"

// The envelope and its vocabulary live in wikigraph; the aliases keep the
// work-task tools and their tests reading naturally.
type (
	Envelope     = wikigraph.Envelope
	Completeness = wikigraph.Completeness
	SourceInfo   = wikigraph.SourceInfo
)

const (
	ErrNotFound        = wikigraph.ErrNotFound
	ErrAmbiguous       = wikigraph.ErrAmbiguous
	ErrSourceNotFilled = wikigraph.ErrSourceNotFilled
	ErrNotMatched      = wikigraph.ErrNotMatched
	ErrClosed          = wikigraph.ErrClosed
	ErrIndexStale      = wikigraph.ErrIndexStale
	ErrUnavailable     = wikigraph.ErrUnavailable
	ErrBadInput        = wikigraph.ErrBadInput
	ErrForbidden       = wikigraph.ErrForbidden
	ErrRejected        = wikigraph.ErrRejected

	MaxListRows = wikigraph.MaxListRows

	TypeDocument = wikigraph.TypeDocument
)
