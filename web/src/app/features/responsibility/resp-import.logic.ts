import { CatalogKind, CatalogNode } from '../../state/process-catalog.store';

/** Server match verdict for one cell — mirrors responsibility.MatchResult. */
export interface MatchCell {
  raw: string;
  id?: string;
  label?: string;
  confidence: 'exact' | 'fuzzy' | 'ambiguous' | 'none';
  reason?: string;
}

export interface ImportStats {
  total: number;
  matched: number;
  fuzzy: number;
  unmatched: number;
  existing: number;
}

/** Import mode: merge updates by natural key and keeps the rest; replace
 *  also deletes everything not in the file; wipe deletes everything first
 *  and imports fresh (new ids, no merge). */
export type ImportMode = 'merge' | 'replace' | 'wipe';

/** One sheet row: one subprocess plus any number of processes — the commit
 *  expands it into one record per process, all sharing the subprocess, task
 *  and the rest. Owner cells are row-scoped. */
export interface MatrixPreviewRow {
  key: number;
  processes: MatchCell[];
  subprocess: MatchCell;
  processOwner: MatchCell;
  subprocessOwner: MatchCell;
  task: string;
  /** The main role of the position cell; the cell's other roles follow in
   *  extraPositions. The employee column is not imported — who does a
   *  task is whoever holds its roles in 1C. */
  position: MatchCell;
  extraPositions?: MatchCell[];
  tools?: string[];
  regulations?: string[];
  flowchartUrl?: string;
  /** Index-aligned with processes ('' = new record); a row with no process
   *  cell carries exactly one entry for its subprocess-only record. */
  existingRowIds?: string[];
}

export interface MatrixPreview {
  rows: MatrixPreviewRow[];
  stats: ImportStats;
}

export interface CatalogPreviewNode {
  key: number;
  kind: CatalogKind;
  parentKey: number;
  name: string;
  owner: MatchCell;
  existingNodeId?: string;
}

export interface CatalogPreview {
  nodes: CatalogPreviewNode[];
  stats: ImportStats;
}

/** User corrections, keyed `${rowKey}:${field}:${index}` → picked id
 *  ('' = cleared, SKIP_MATCH = deliberately unmatched). index addresses the
 *  list item: the process index for process cells, the extra role's index,
 *  0 for the subprocess, owners, the main position and catalog owners. */
export type Corrections = Record<string, string>;

/** Sentinel correction: "skip during import" — the cell imports its raw
 *  text without a match, on purpose. Unlike an explicit clear (''), a
 *  skipped cell is a resolved decision: not red, not counted as needing
 *  attention, and it derives no auto-create draft. Never sent to the
 *  server — cellId folds it to ''. */
export const SKIP_MATCH = '__skip__';

export function corrKey(rowKey: number, field: string, index: number): string {
  return `${rowKey}:${field}:${index}`;
}

export type MissingNodeMode = 'unlinked' | 'autoCreate';

/** Effective id of a cell: an explicit correction wins; otherwise exact and
 *  fuzzy matches pre-fill, ambiguous/none stay empty. A skip folds to '' —
 *  the server sees a plain unmatched cell. */
export function cellId(cell: MatchCell, correction: string | undefined): string {
  if (correction === SKIP_MATCH) return '';
  if (correction !== undefined) return correction;
  if (cell.confidence === 'exact' || cell.confidence === 'fuzzy') return cell.id ?? '';
  return '';
}

/** A cell is red when it carries text that resolves to nothing — unless the
 *  user chose to skip it, which makes the no-match intentional. */
export function cellUnresolved(cell: MatchCell, correction: string | undefined): boolean {
  if (correction === SKIP_MATCH) return false;
  return !!cell.raw && !cellId(cell, correction);
}

const norm = (s: string): string => s.toLowerCase().trim().replace(/\s+/g, ' ');

/** The row's owner cell as a commit ref, correction applied. */
function ownerPayload(
  row: MatrixPreviewRow,
  field: 'processOwner' | 'subprocessOwner',
  corrections: Corrections
): { raw?: string; unitId?: string } {
  const cell = row[field];
  if (!cell?.raw) return {};
  return {
    raw: cell.raw || undefined,
    unitId: cellId(cell, corrections[corrKey(row.key, field, 0)]) || undefined,
  };
}

/** A cell still needs a human decision: unresolved (incl. explicit clears),
 *  an uncorrected fuzzy guess, or an exact match against an inactive unit. */
export function cellNeedsAttention(cell: MatchCell, correction: string | undefined): boolean {
  if (!cell.raw) return false;
  if (cellUnresolved(cell, correction)) return true;
  if (correction !== undefined) return false;
  if (cell.confidence === 'fuzzy') return true;
  return cell.confidence === 'exact' && cell.reason === 'inactive_unit';
}

export function rowNeedsAttention(row: MatrixPreviewRow, corrections: Corrections): boolean {
  return rowCells(row).some((c) =>
    cellNeedsAttention(c.cell, corrections[corrKey(c.key, c.field, c.index)]));
}

export function nodeNeedsAttention(node: CatalogPreviewNode, corrections: Corrections): boolean {
  return cellNeedsAttention(node.owner, corrections[corrKey(node.key, 'owner', 0)]);
}

/** One match cell of the active preview, addressable by its correction key
 *  parts. */
export interface PreviewCellRef {
  key: number;
  field: string;
  index: number;
  cell: MatchCell;
}

/** Flattens one row into addressable cells: each process, the subprocess,
 *  the row-scoped owners, the main position, and each extra role. */
function rowCells(row: MatrixPreviewRow): PreviewCellRef[] {
  const refs: PreviewCellRef[] = [];
  row.processes.forEach((cell, i) => {
    refs.push({ key: row.key, field: 'process', index: i, cell });
  });
  if (row.subprocess?.raw) {
    refs.push({ key: row.key, field: 'subprocess', index: 0, cell: row.subprocess });
  }
  if (row.processOwner?.raw) {
    refs.push({ key: row.key, field: 'processOwner', index: 0, cell: row.processOwner });
  }
  if (row.subprocessOwner?.raw) {
    refs.push({ key: row.key, field: 'subprocessOwner', index: 0, cell: row.subprocessOwner });
  }
  refs.push({ key: row.key, field: 'position', index: 0, cell: row.position });
  (row.extraPositions ?? []).forEach((cell, i) => {
    refs.push({ key: row.key, field: 'extraPosition', index: i, cell });
  });
  return refs;
}

export function matrixCellRefs(rows: MatrixPreviewRow[]): PreviewCellRef[] {
  return rows.flatMap(rowCells);
}

export function catalogCellRefs(nodes: CatalogPreviewNode[]): PreviewCellRef[] {
  return nodes.map((n) => ({ key: n.key, field: 'owner', index: 0, cell: n.owner }));
}

/** Fields that all resolve against 1C positions — the same raw text means the
 *  same unit wherever it appears, so a fix crosses these fields. Process and
 *  subprocess identity is likewise global (a shared node, whatever the
 *  parent), so those fields propagate by name alone too. */
const UNIT_FIELDS: ReadonlySet<string> = new Set(['position', 'extraPosition', 'processOwner', 'subprocessOwner', 'owner']);

function sameDomain(a: PreviewCellRef, b: PreviewCellRef): boolean {
  if (UNIT_FIELDS.has(a.field)) return UNIT_FIELDS.has(b.field);
  return a.field === b.field;
}

/** Apply a pick to its cell and to every other cell that carries the same raw
 *  text in the same value domain and still needs attention — the "fix once"
 *  rule. Clearing ('') stays per-cell; explicit corrections are never
 *  overwritten. `extra` counts the cells fixed beyond the direct one. */
export function propagateCorrection(
  cells: PreviewCellRef[],
  corrections: Corrections,
  key: number,
  field: string,
  index: number,
  value: string
): { corrections: Corrections; extra: number } {
  const next: Corrections = { ...corrections, [corrKey(key, field, index)]: value };
  if (!value) return { corrections: next, extra: 0 };
  const source = cells.find((c) => c.key === key && c.field === field && c.index === index);
  if (!source?.cell.raw) return { corrections: next, extra: 0 };
  const raw = norm(source.cell.raw);
  let extra = 0;
  for (const t of cells) {
    if (t.key === key && t.field === field && t.index === index) continue;
    if (!sameDomain(source, t)) continue;
    if (!t.cell.raw || norm(t.cell.raw) !== raw) continue;
    const k = corrKey(t.key, t.field, t.index);
    if (corrections[k] !== undefined) continue;
    if (!cellNeedsAttention(t.cell, undefined)) continue;
    next[k] = value;
    extra++;
  }
  return { corrections: next, extra };
}

/** One catalog node the auto-create toggle will mint, editable in the
 *  preview before commit. */
export interface CreateNodeDraft {
  key: string;
  kind: Extract<CatalogKind, 'process' | 'subprocess'>;
  name: string;
  /** For processes: the macro the user picked ('' = not yet chosen — the
   *  node is skipped server-side and its rows import unlinked). For
   *  subprocesses whose process already exists: that process id. */
  parentId: string;
  /** For subprocesses whose process is itself a draft: the process draft key. */
  parentKey: string;
  ownerRaw: string;
  ownerUnitId: string;
}

/** User edits to drafts, keyed by draft key. */
export type NodeEdits = Record<string, Partial<CreateNodeDraft>>;

/** Derive the to-be-created nodes from the selected rows' unresolved
 *  process/subprocess cells, deduped by normalized name. */
export function deriveCreateNodes(
  rows: MatrixPreviewRow[],
  selected: ReadonlySet<number>,
  corrections: Corrections
): CreateNodeDraft[] {
  const drafts = new Map<string, CreateNodeDraft>();
  for (const row of rows) {
    if (!selected.has(row.key)) continue;
    const procOwner = ownerPayload(row, 'processOwner', corrections);
    const subOwner = ownerPayload(row, 'subprocessOwner', corrections);
    // First resolvable process of the row parents the subprocess draft —
    // the server attaches the remaining processes as extra parents.
    let firstProcId = '';
    let firstProcDraftKey = '';
    row.processes.forEach((cell, i) => {
      // Skipped cells are deliberately unmatched — they never spawn drafts.
      const skipped = corrections[corrKey(row.key, 'process', i)] === SKIP_MATCH;
      const procId = cellId(cell, corrections[corrKey(row.key, 'process', i)]);
      let procDraftKey = '';
      if (!procId && !skipped && cell.raw) {
        procDraftKey = `p:${norm(cell.raw)}`;
        if (!drafts.has(procDraftKey)) {
          drafts.set(procDraftKey, {
            key: procDraftKey,
            kind: 'process',
            name: cell.raw,
            parentId: '',
            parentKey: '',
            ownerRaw: procOwner.raw ?? '',
            ownerUnitId: procOwner.unitId ?? '',
          });
        }
      }
      if (!firstProcId && !firstProcDraftKey) {
        firstProcId = procId;
        firstProcDraftKey = procDraftKey;
      }
    });
    const subSkipped = corrections[corrKey(row.key, 'subprocess', 0)] === SKIP_MATCH;
    const subId = cellId(row.subprocess, corrections[corrKey(row.key, 'subprocess', 0)]);
    if (!subId && !subSkipped && row.subprocess?.raw && (firstProcId || firstProcDraftKey)) {
      // Subprocess identity is global — one draft per name, whatever the
      // process; the first-seen process becomes its primary parent and the
      // server attaches the rest as extras.
      const subKey = `s:${norm(row.subprocess.raw)}`;
      if (!drafts.has(subKey)) {
        drafts.set(subKey, {
          key: subKey,
          kind: 'subprocess',
          name: row.subprocess.raw,
          parentId: firstProcId,
          parentKey: firstProcDraftKey,
          ownerRaw: subOwner.raw ?? '',
          ownerUnitId: subOwner.unitId ?? '',
        });
      }
    }
  }
  return Array.from(drafts.values());
}

export function applyNodeEdits(drafts: CreateNodeDraft[], edits: NodeEdits): CreateNodeDraft[] {
  return drafts.map((d) => ({ ...d, ...edits[d.key] }));
}

/** One record of the commit payload — a preview row expands into one of
 *  these per process cell. */
export interface MatrixCommitRow {
  processId: string; processKey: string; processName: string;
  subprocessId: string; subprocessKey: string; subprocessName: string;
  processOwner: { raw?: string; unitId?: string };
  subprocessOwner: { raw?: string; unitId?: string };
  task: string;
  position: { raw?: string; unitId?: string };
  extraPositions: { raw?: string; unitId?: string }[];
  tools: string[]; regulations: string[]; flowchartUrl: string;
}

/** The commit payload the matrix endpoint takes. */
export interface MatrixCommitPayload {
  mode: ImportMode;
  createNodes: {
    key: string; kind: string; parentId: string; parentKey: string;
    name: string; owner: { raw?: string; unitId?: string };
  }[];
  rows: MatrixCommitRow[];
}

export function buildMatrixCommit(
  rows: MatrixPreviewRow[],
  selected: ReadonlySet<number>,
  corrections: Corrections,
  mode: ImportMode,
  missing: MissingNodeMode,
  drafts: CreateNodeDraft[]
): MatrixCommitPayload {
  const useDrafts = missing === 'autoCreate';
  const draftByKey = new Map(drafts.map((d) => [d.key, d]));
  const payload: MatrixCommitPayload = {
    mode,
    createNodes: useDrafts
      ? drafts.map((d) => ({
          key: d.key, kind: d.kind, parentId: d.parentId, parentKey: d.parentKey,
          name: d.name, owner: { raw: d.ownerRaw || undefined, unitId: d.ownerUnitId || undefined },
        }))
      : [],
    rows: [],
  };
  for (const row of rows) {
    if (!selected.has(row.key)) continue;
    // Owners are row-scoped: the same resolved owner rides every record.
    const processOwner = ownerPayload(row, 'processOwner', corrections);
    const subprocessOwner = ownerPayload(row, 'subprocessOwner', corrections);
    // The single subprocess cell is shared by every record of the row.
    const subSkipped = corrections[corrKey(row.key, 'subprocess', 0)] === SKIP_MATCH;
    const subId = cellId(row.subprocess, corrections[corrKey(row.key, 'subprocess', 0)]);
    let subKey = '';
    if (!subId && !subSkipped && useDrafts && row.subprocess?.raw) {
      const k = `s:${norm(row.subprocess.raw)}`;
      if (draftByKey.has(k)) subKey = k;
    }
    const shared = {
      subprocessId: subId, subprocessKey: subKey, subprocessName: row.subprocess?.raw ?? '',
      processOwner, subprocessOwner,
      task: row.task,
      position: {
        raw: row.position.raw || undefined,
        unitId: cellId(row.position, corrections[corrKey(row.key, 'position', 0)]) || undefined,
      },
      extraPositions: (row.extraPositions ?? []).map((cell, i) => ({
        raw: cell.raw || undefined,
        unitId: cellId(cell, corrections[corrKey(row.key, 'extraPosition', i)]) || undefined,
      })),
      tools: row.tools ?? [], regulations: row.regulations ?? [],
      flowchartUrl: row.flowchartUrl ?? '',
    };
    if (row.processes.length === 0) {
      // No process cell — one subprocess-only record.
      payload.rows.push({ processId: '', processKey: '', processName: '', ...shared });
      continue;
    }
    // One record per process, all sharing the subprocess and the rest.
    row.processes.forEach((cell, i) => {
      const procSkipped = corrections[corrKey(row.key, 'process', i)] === SKIP_MATCH;
      const procId = cellId(cell, corrections[corrKey(row.key, 'process', i)]);
      let procKey = '';
      if (!procId && !procSkipped && useDrafts && cell.raw) {
        const k = `p:${norm(cell.raw)}`;
        if (draftByKey.has(k)) procKey = k;
      }
      payload.rows.push({
        processId: procId, processKey: procKey, processName: cell.raw,
        ...shared,
      });
    });
  }
  return payload;
}

/** Rows per chunked-commit request. Payloads above this stream in batches
 *  under one session id; the server accumulates them and applies the whole
 *  plan atomically when the last chunk lands. */
export const COMMIT_CHUNK_ROWS = 1000;

export interface CommitChunkMeta {
  sessionId?: string;
  chunk?: number;
  chunks?: number;
}

/** Split a matrix commit into sequential chunk requests. Payloads within
 *  `size` go out untouched as a plain single-shot commit. createNodes ride
 *  on the first chunk only — the server accumulates them per session. */
export function splitMatrixCommit(
  payload: MatrixCommitPayload,
  size: number,
  sessionId: string
): (MatrixCommitPayload & CommitChunkMeta)[] {
  if (payload.rows.length <= size) return [payload];
  const chunks = Math.ceil(payload.rows.length / size);
  return Array.from({ length: chunks }, (_, i) => ({
    mode: payload.mode,
    createNodes: i === 0 ? payload.createNodes : [],
    rows: payload.rows.slice(i * size, (i + 1) * size),
    sessionId,
    chunk: i + 1,
    chunks,
  }));
}

export function splitCatalogCommit(
  payload: CatalogCommitPayload,
  size: number,
  sessionId: string
): (CatalogCommitPayload & CommitChunkMeta)[] {
  if (payload.nodes.length <= size) return [payload];
  const chunks = Math.ceil(payload.nodes.length / size);
  return Array.from({ length: chunks }, (_, i) => ({
    mode: payload.mode,
    nodes: payload.nodes.slice(i * size, (i + 1) * size),
    sessionId,
    chunk: i + 1,
    chunks,
  }));
}

/** The existing catalog node a preview node will land on: the server's
 *  exact name match, or the user's explicit merge pick ('' = a new node
 *  will be created). Merge picks are stored as corrections under the
 *  'node' field. */
export function catalogNodeTarget(node: CatalogPreviewNode, corrections: Corrections): string {
  return node.existingNodeId || corrections[corrKey(node.key, 'node', 0)] || '';
}

/** The commit payload the catalog endpoint takes. */
export interface CatalogCommitPayload {
  mode: ImportMode;
  nodes: {
    key: number; kind: string; parentKey: number; name: string;
    nodeId?: string;
    owner: { raw?: string; unitId?: string };
  }[];
}

export function buildCatalogCommit(
  nodes: CatalogPreviewNode[],
  selected: ReadonlySet<number>,
  corrections: Corrections,
  mode: ImportMode
): CatalogCommitPayload {
  return {
    mode,
    nodes: nodes
      .filter((n) => selected.has(n.key))
      .map((n) => ({
        key: n.key, kind: n.kind, parentKey: n.parentKey, name: n.name,
        nodeId: corrections[corrKey(n.key, 'node', 0)] || undefined,
        owner: {
          raw: n.owner.raw || undefined,
          unitId: cellId(n.owner, corrections[corrKey(n.key, 'owner', 0)]) || undefined,
        },
      })),
  };
}

/** Selecting a catalog child pulls its ancestors in; deselecting a parent
 *  drops all its descendants — the server skips dangling children anyway,
 *  this just keeps the checkboxes honest about it. */
export function toggleCatalogNode(
  nodes: CatalogPreviewNode[],
  selected: ReadonlySet<number>,
  key: number
): Set<number> {
  const next = new Set(selected);
  const byKey = new Map(nodes.map((n) => [n.key, n]));
  if (next.has(key)) {
    const drop = (k: number) => {
      next.delete(k);
      for (const n of nodes) if (n.parentKey === k) drop(n.key);
    };
    drop(key);
  } else {
    let cur: CatalogPreviewNode | undefined = byKey.get(key);
    while (cur) {
      next.add(cur.key);
      cur = cur.parentKey >= 0 ? byKey.get(cur.parentKey) : undefined;
    }
  }
  return next;
}

/** Macro options for the create-node editor's parent picker. */
export function macroOptions(nodes: CatalogNode[]): { value: string; label: string }[] {
  return nodes.filter((n) => n.kind === 'macro').map((n) => ({ value: n.id, label: n.name }));
}
