// Package fonts ships the TrueType files we register with gofpdf so the
// generated PDFs can render Cyrillic. Montserrat (OFL-1.1, the brand font per
// docs/DESIGN_POLICY.md §1) keeps the protocol visually consistent with the
// web app. Bold is SemiBold 600 — the weight .ds-h1….ds-h3 use.
package fonts

import _ "embed"

//go:embed Montserrat-Regular.ttf
var Regular []byte

//go:embed Montserrat-SemiBold.ttf
var Bold []byte
