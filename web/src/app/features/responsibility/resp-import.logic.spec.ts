import {
  CatalogPreviewNode, MatchCell, MatrixCommitPayload,
  MatrixPreviewRow, PreviewCellRef, SKIP_MATCH, buildCatalogCommit,
  buildMatrixCommit, catalogCellRefs, catalogNodeTarget, cellId,
  cellNeedsAttention, cellUnresolved, deriveCreateNodes, matrixCellRefs,
  nodeNeedsAttention, propagateCorrection, rowNeedsAttention,
  splitCatalogCommit, splitMatrixCommit,
} from './resp-import.logic';

const cell = (
  confidence: MatchCell['confidence'],
  raw = 'x',
  id?: string,
  reason?: string
): MatchCell => ({ raw, id, confidence, reason });

const empty = (): MatchCell => ({ raw: '', confidence: 'none' });

const row = (
  key: number,
  over: Partial<MatrixPreviewRow> = {}
): MatrixPreviewRow => ({
  key,
  processes: [cell('exact', 'Sales', 'PC1')],
  subprocess: cell('exact', 'Leads', 'PC2'),
  processOwner: empty(),
  subprocessOwner: empty(),
  task: 'do the thing',
  position: cell('exact', 'Manager', 'U1'),
  extraPositions: [],
  ...over,
});

const node = (key: number, owner: MatchCell): CatalogPreviewNode => ({
  key, kind: 'process', parentKey: -1, name: `n${key}`, owner,
});

describe('cellNeedsAttention', () => {
  it('ignores cells with no raw text', () => {
    expect(cellNeedsAttention(empty(), undefined)).toBeFalse();
  });

  it('passes clean exact matches', () => {
    expect(cellNeedsAttention(cell('exact', 'x', 'U1'), undefined)).toBeFalse();
  });

  it('flags unresolved cells (none and ambiguous)', () => {
    expect(cellNeedsAttention(cell('none'), undefined)).toBeTrue();
    expect(cellNeedsAttention(cell('ambiguous'), undefined)).toBeTrue();
  });

  it('flags uncorrected fuzzy guesses, passes corrected ones', () => {
    expect(cellNeedsAttention(cell('fuzzy', 'x', 'U1'), undefined)).toBeTrue();
    expect(cellNeedsAttention(cell('fuzzy', 'x', 'U1'), 'U2')).toBeFalse();
  });

  it('flags exact matches against inactive units until corrected', () => {
    expect(cellNeedsAttention(cell('exact', 'x', 'U1', 'inactive_unit'), undefined)).toBeTrue();
    expect(cellNeedsAttention(cell('exact', 'x', 'U1', 'inactive_unit'), 'U2')).toBeFalse();
  });

  it('treats an explicit clear as still needing attention', () => {
    expect(cellNeedsAttention(cell('fuzzy', 'x', 'U1'), '')).toBeTrue();
  });

  it('drops a corrected unresolved cell', () => {
    expect(cellNeedsAttention(cell('none'), 'U1')).toBeFalse();
  });
});

describe('rowNeedsAttention / nodeNeedsAttention', () => {
  it('one bad cell flags the whole row', () => {
    const r = row(1, { extraPositions: [cell('none', 'Unknown Role')] });
    expect(rowNeedsAttention(r, {})).toBeTrue();
  });

  it('correcting the only bad cell unflags the row', () => {
    const r = row(1, { extraPositions: [cell('none', 'Unknown Role')] });
    expect(rowNeedsAttention(r, { '1:extraPosition:0': 'U7' })).toBeFalse();
  });

  it('a bad second process flags the row', () => {
    const r = row(1, { processes: [cell('exact', 'Sales', 'PC1'), cell('none', 'Tips')] });
    expect(rowNeedsAttention(r, {})).toBeTrue();
    expect(rowNeedsAttention(r, { '1:process:1': 'PC9' })).toBeFalse();
  });

  it('a clean row is not flagged', () => {
    expect(rowNeedsAttention(row(1), {})).toBeFalse();
  });

  it('catalog node mirrors its owner cell', () => {
    expect(nodeNeedsAttention(node(1, cell('none', 'Ghost')), {})).toBeTrue();
    expect(nodeNeedsAttention(node(1, cell('none', 'Ghost')), { '1:owner:0': 'U1' })).toBeFalse();
    expect(nodeNeedsAttention(node(1, empty()), {})).toBeFalse();
  });
});

describe('buildMatrixCommit — one record per process', () => {
  it('expands a multi-process row into one commit row per process', () => {
    const r = row(1, {
      processes: [
        cell('exact', 'Sales', 'PC1'),
        cell('exact', 'Marketing', 'PC3'),
        cell('none', 'Tips'),
      ],
    });
    const payload = buildMatrixCommit([r], new Set([1]), {}, 'merge', 'unlinked', []);
    expect(payload.rows.length).toBe(3);
    expect(payload.rows.map((x) => x.processId)).toEqual(['PC1', 'PC3', '']);
    expect(payload.rows.map((x) => x.processName)).toEqual(['Sales', 'Marketing', 'Tips']);
    // The subprocess, task and the rest are shared by every record.
    for (const cr of payload.rows) {
      expect(cr.subprocessId).toBe('PC2');
      expect(cr.subprocessName).toBe('Leads');
      expect(cr.task).toBe('do the thing');
      expect(cr.position.unitId).toBe('U1');
    }
  });

  it('a row with no process cell emits one subprocess-only record', () => {
    const r = row(1, { processes: [] });
    const payload = buildMatrixCommit([r], new Set([1]), {}, 'merge', 'unlinked', []);
    expect(payload.rows.length).toBe(1);
    expect(payload.rows[0].processId).toBe('');
    expect(payload.rows[0].processName).toBe('');
    expect(payload.rows[0].subprocessId).toBe('PC2');
  });

  it('carries the wipe mode through', () => {
    const payload = buildMatrixCommit([row(1)], new Set([1]), {}, 'wipe', 'unlinked', []);
    expect(payload.mode).toBe('wipe');
    expect(buildCatalogCommit([node(0, empty())], new Set([0]), {}, 'wipe').mode).toBe('wipe');
  });
});

describe('SKIP_MATCH — deliberate no-match', () => {
  it('folds to an empty id and clears the red/attention states', () => {
    const c = cell('none', 'Ghost');
    expect(cellId(c, SKIP_MATCH)).toBe('');
    expect(cellUnresolved(c, SKIP_MATCH)).toBeFalse();
    expect(cellNeedsAttention(c, SKIP_MATCH)).toBeFalse();
  });

  it('derives no auto-create draft for skipped process/subprocess cells', () => {
    const r = row(1, { processes: [cell('none', 'NewProc')], subprocess: cell('none', 'NewSub') });
    expect(deriveCreateNodes([r], new Set([1]), {}).length).toBe(2);
    const drafts = deriveCreateNodes(
      [r], new Set([1]),
      { '1:process:0': SKIP_MATCH, '1:subprocess:0': SKIP_MATCH }
    );
    expect(drafts.length).toBe(0);
  });

  it('commits a skipped cell as raw text with no draft key attached', () => {
    const r = row(1, { processes: [cell('none', 'NewProc')], subprocess: empty() });
    const drafts = deriveCreateNodes([r], new Set([1]), {});
    const withDraft = buildMatrixCommit([r], new Set([1]), {}, 'merge', 'autoCreate', drafts);
    expect(withDraft.rows[0].processKey).toBe('p:newproc');
    const skipped = buildMatrixCommit(
      [r], new Set([1]), { '1:process:0': SKIP_MATCH }, 'merge', 'autoCreate', drafts
    );
    expect(skipped.rows[0].processId).toBe('');
    expect(skipped.rows[0].processKey).toBe('');
    expect(skipped.rows[0].processName).toBe('NewProc');
  });

  it('commits a skipped cell exactly like an unmatched one — raw text, no id', () => {
    const r = row(1, {
      processes: [cell('none', 'NewProc')],
      subprocess: cell('none', 'NewSub'),
      extraPositions: [cell('none', 'Ghost')],
    });
    const corrections = {
      '1:process:0': SKIP_MATCH,
      '1:subprocess:0': SKIP_MATCH,
      '1:position:0': SKIP_MATCH,
      '1:extraPosition:0': SKIP_MATCH,
    };
    const payload = buildMatrixCommit([r], new Set([1]), corrections, 'merge', 'unlinked', []);
    // The skip sentinel never reaches the server: the cells commit as plain
    // unmatched text and go back to "needs attention" in the saved records.
    expect(JSON.stringify(payload)).not.toContain(SKIP_MATCH);
    const cr = payload.rows[0];
    expect(cr.processId).toBe('');
    expect(cr.processName).toBe('NewProc');
    expect(cr.position.unitId).toBeUndefined();
    expect(cr.extraPositions[0].unitId).toBeUndefined();
    expect(cr.extraPositions[0].raw).toBe('Ghost');
  });

  it('propagates to other cells carrying the same raw text', () => {
    const rows = [
      row(1, { processes: [cell('none', 'Tips')] }),
      row(2, { processes: [cell('none', 'Tips')] }),
    ];
    const refs = matrixCellRefs(rows);
    const { corrections, extra } = propagateCorrection(refs, {}, 1, 'process', 0, SKIP_MATCH);
    expect(extra).toBe(1);
    expect(corrections['2:process:0']).toBe(SKIP_MATCH);
  });
});

describe('deriveCreateNodes — single subprocess per row', () => {
  it('parents the subprocess draft on the first resolvable process', () => {
    const r = row(1, {
      processes: [cell('exact', 'Sales', 'PC1'), cell('none', 'NewProc')],
      subprocess: cell('none', 'NewSub'),
    });
    const drafts = deriveCreateNodes([r], new Set([1]), {});
    const sub = drafts.find((d) => d.kind === 'subprocess');
    expect(sub?.parentId).toBe('PC1');
    expect(sub?.parentKey).toBe('');
  });

  it('parents the subprocess on the process draft when nothing resolved', () => {
    const r = row(1, {
      processes: [cell('none', 'NewProc')],
      subprocess: cell('none', 'NewSub'),
    });
    const drafts = deriveCreateNodes([r], new Set([1]), {});
    const sub = drafts.find((d) => d.kind === 'subprocess');
    expect(sub?.parentId).toBe('');
    expect(sub?.parentKey).toBe('p:newproc');
  });

  it('dedupes subprocess drafts by normalized name across rows', () => {
    const rows = [
      row(1, { subprocess: cell('none', 'NewSub') }),
      row(2, { subprocess: cell('none', '  newsub ') }),
    ];
    const drafts = deriveCreateNodes(rows, new Set([1, 2]), {});
    expect(drafts.filter((d) => d.kind === 'subprocess').length).toBe(1);
  });
});

describe('catalogNodeTarget / buildCatalogCommit merge picks', () => {
  it('prefers the server name match, then the merge correction', () => {
    const matched = { ...node(1, empty()), existingNodeId: 'PC1' };
    expect(catalogNodeTarget(matched, {})).toBe('PC1');
    expect(catalogNodeTarget(node(2, empty()), { '2:node:0': 'PC7' })).toBe('PC7');
    expect(catalogNodeTarget(node(2, empty()), { '2:node:0': '' })).toBe('');
    expect(catalogNodeTarget(node(2, empty()), {})).toBe('');
  });

  it('carries the merge pick into the commit payload as nodeId', () => {
    const nodes = [node(0, empty()), node(1, empty())];
    const payload = buildCatalogCommit(nodes, new Set([0, 1]), { '1:node:0': 'PC7' }, 'merge');
    expect(payload.nodes[0].nodeId).toBeUndefined();
    expect(payload.nodes[1].nodeId).toBe('PC7');
  });

  it('a cleared merge pick sends no nodeId', () => {
    const payload = buildCatalogCommit([node(0, empty())], new Set([0]), { '0:node:0': '' }, 'merge');
    expect(payload.nodes[0].nodeId).toBeUndefined();
  });
});

describe('matrixCellRefs', () => {
  it('emits refs for every process and extra role with their indexes, subprocess once', () => {
    const r = row(1, {
      processes: [cell('exact', 'Sales', 'PC1'), cell('none', 'Second')],
      extraPositions: [cell('none', 'A'), cell('none', 'B')],
    });
    const refs = matrixCellRefs([r]);
    expect(refs.filter((x) => x.field === 'process').map((x) => x.index)).toEqual([0, 1]);
    expect(refs.filter((x) => x.field === 'subprocess').map((x) => x.index)).toEqual([0]);
    expect(refs.filter((x) => x.field === 'extraPosition').map((x) => x.index)).toEqual([0, 1]);
  });
});

describe('propagateCorrection', () => {
  const refs = (rows: MatrixPreviewRow[]): PreviewCellRef[] => matrixCellRefs(rows);

  it('always writes the direct pick', () => {
    const r = row(1, { position: cell('none', 'Sales Lead') });
    const { corrections } = propagateCorrection(refs([r]), {}, 1, 'position', 0, 'U9');
    expect(corrections['1:position:0']).toBe('U9');
  });

  it('clearing stays per-cell', () => {
    const rows = [
      row(1, { position: cell('fuzzy', 'Sales Lead', 'U1') }),
      row(2, { position: cell('fuzzy', 'Sales Lead', 'U1') }),
    ];
    const { corrections, extra } = propagateCorrection(refs(rows), {}, 1, 'position', 0, '');
    expect(corrections).toEqual({ '1:position:0': '' });
    expect(extra).toBe(0);
  });

  it('propagates across the unit domain fields with norm-equal raws', () => {
    const rows = [
      row(1, { position: cell('none', 'Sales Lead') }),
      row(2, { position: cell('none', '  sales  LEAD ') }),
      row(3, { processOwner: cell('none', 'Sales Lead') }),
    ];
    const { corrections, extra } = propagateCorrection(refs(rows), {}, 1, 'position', 0, 'U9');
    expect(corrections['2:position:0']).toBe('U9');
    expect(corrections['3:processOwner:0']).toBe('U9');
    expect(extra).toBe(2);
  });

  it('reaches catalog owner cells in the catalog preview', () => {
    const nodes = [node(1, cell('none', 'Ghost')), node(2, cell('none', 'ghost'))];
    const { corrections, extra } = propagateCorrection(catalogCellRefs(nodes), {}, 1, 'owner', 0, 'U9');
    expect(corrections['2:owner:0']).toBe('U9');
    expect(extra).toBe(1);
  });

  it('never overwrites an explicit pick or clear on a target', () => {
    const rows = [
      row(1, { position: cell('none', 'Sales Lead') }),
      row(2, { position: cell('none', 'Sales Lead') }),
      row(3, { position: cell('none', 'Sales Lead') }),
    ];
    const prior = { '2:position:0': 'U5', '3:position:0': '' };
    const { corrections, extra } = propagateCorrection(refs(rows), prior, 1, 'position', 0, 'U9');
    expect(corrections['2:position:0']).toBe('U5');
    expect(corrections['3:position:0']).toBe('');
    expect(extra).toBe(0);
  });

  it('overrides fuzzy prefills and inactive exacts, leaves clean exacts alone', () => {
    const rows = [
      row(1, { position: cell('none', 'Sales Lead') }),
      row(2, { position: cell('fuzzy', 'Sales Lead', 'U1') }),
      row(3, { position: cell('exact', 'Sales Lead', 'U1', 'inactive_unit') }),
      row(4, { position: cell('exact', 'Sales Lead', 'U1') }),
    ];
    const { corrections, extra } = propagateCorrection(refs(rows), {}, 1, 'position', 0, 'U9');
    expect(corrections['2:position:0']).toBe('U9');
    expect(corrections['3:position:0']).toBe('U9');
    expect(corrections['4:position:0']).toBeUndefined();
    expect(extra).toBe(2);
  });

  it('a role fixed once fixes it as another task\'s extra role too', () => {
    const rows = [
      row(1, { position: cell('none', 'Taylor') }),
      row(2, { extraPositions: [cell('none', 'Taylor')] }),
    ];
    const { corrections } = propagateCorrection(refs(rows), {}, 1, 'position', 0, 'U-taylor');
    expect(corrections['2:extraPosition:0']).toBe('U-taylor');
  });

  it('propagates subprocess picks across rows — identity is the name', () => {
    const rows = [
      row(1, { subprocess: cell('none', 'Leads') }),
      row(2, { subprocess: cell('none', 'Leads') }),
      row(3, { processes: [cell('exact', 'HR', 'PC7')], subprocess: cell('none', 'Leads') }),
    ];
    const { corrections, extra } = propagateCorrection(refs(rows), {}, 1, 'subprocess', 0, 'PC5');
    expect(corrections['2:subprocess:0']).toBe('PC5');
    expect(corrections['3:subprocess:0']).toBe('PC5');
    expect(extra).toBe(2);
  });
});

describe('splitMatrixCommit / splitCatalogCommit', () => {
  const matrixPayload = (n: number): MatrixCommitPayload => ({
    mode: 'merge',
    createNodes: [{ key: 'p:x', kind: 'process', parentId: 'M1', parentKey: '', name: 'X', owner: {} }],
    rows: Array.from({ length: n }, (_, i) => ({
      processId: 'PC1', processKey: '', processName: 'P',
      subprocessId: '', subprocessKey: '', subprocessName: '',
      processOwner: {}, subprocessOwner: {},
      task: `t${i}`, position: {}, extraPositions: [],
      tools: [], regulations: [], flowchartUrl: '',
    })),
  });

  it('leaves payloads within the chunk size untouched', () => {
    const parts = splitMatrixCommit(matrixPayload(3), 10, 'sid');
    expect(parts.length).toBe(1);
    expect(parts[0].sessionId).toBeUndefined();
  });

  it('splits into sequential chunks covering every row exactly once', () => {
    const parts = splitMatrixCommit(matrixPayload(25), 10, 'sid');
    expect(parts.length).toBe(3);
    expect(parts.map((p) => p.rows.length)).toEqual([10, 10, 5]);
    expect(parts.map((p) => p.chunk)).toEqual([1, 2, 3]);
    expect(parts.every((p) => p.chunks === 3 && p.sessionId === 'sid' && p.mode === 'merge')).toBeTrue();
    const tasks = parts.flatMap((p) => p.rows.map((r) => r.task));
    expect(tasks).toEqual(matrixPayload(25).rows.map((r) => r.task));
  });

  it('sends createNodes on the first chunk only', () => {
    const parts = splitMatrixCommit(matrixPayload(25), 10, 'sid');
    expect(parts[0].createNodes.length).toBe(1);
    expect(parts[1].createNodes.length).toBe(0);
    expect(parts[2].createNodes.length).toBe(0);
  });

  it('splits catalog nodes the same way, wipe mode included', () => {
    const payload = {
      mode: 'wipe' as const,
      nodes: Array.from({ length: 12 }, (_, i) => ({
        key: i, kind: 'process', parentKey: -1, name: `n${i}`, owner: {},
      })),
    };
    const parts = splitCatalogCommit(payload, 5, 'sid');
    expect(parts.map((p) => p.nodes.length)).toEqual([5, 5, 2]);
    expect(parts.map((p) => p.chunk)).toEqual([1, 2, 3]);
    expect(parts.every((p) => p.mode === 'wipe')).toBeTrue();
  });
});
