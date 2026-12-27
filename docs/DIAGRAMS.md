# Diagrams in the document portal: machine-readable by contract

Every diagram in the document portal is stored as a graph an AI agent can
read without looking at pixels. This is a standing rule for imports, manual
edits and transcriptions alike.

## The contract

A `diagram` section in a document stores the chart as **mermaid source
text** (`format: "mermaid"`, `source: "<mermaid>"`), not as a picture.
Any agent can read the full graph — nodes, edges, decision branches,
colors/roles (`classDef`) — from the API without rendering anything:

```
GET /api/v1/documents            → list, pick the id (kind "diagram" = the body is essentially one chart)
GET /api/v1/documents/{id}       → sections[]; diagram sections carry .format + .source
```

The importer's rules that keep this true:

- ` ```mermaid ` fences survive import as `diagram` sections — never
  rasterised.
- A flowchart that exists only as a picture/PDF at the source gets
  **transcribed to mermaid** and validated with `mermaid.parse` against
  the web bundle before pushing.
- A color legend at the source must land as `classDef`/`class` lines —
  the semantics live in the graph, not in a legend paragraph only.
- The only non-graph diagram form the model allows is a Miro board
  reference (`format: "miro"`: external board URL + preview image) —
  used when the source of truth is a live board we cannot own.

UI screenshots are not diagrams: they stay image sections and there is
nothing to convert.

## Keeping it true

1. Never commit an import where a source flowchart survives only as an
   image, a screenshot or a link to an attachment — transcribe it to
   mermaid first; an import that can't is not finished.
2. Validate transcriptions with `mermaid.parse` before pushing — the
   check harness pattern lives in this repo's history (jsdom +
   `web/node_modules/mermaid`).
3. Colors that encode roles/actors go into `classDef` lines, and the
   legend is restated as a document callout — both humans and agents get
   the semantics.
4. When a transcription reconstructs something the source lost (e.g. a
   label truncated in a PDF export), say so in a callout in the document
   itself.
