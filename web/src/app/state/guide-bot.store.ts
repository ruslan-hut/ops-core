import { Injectable, computed, inject, signal } from '@angular/core';
import { EMPTY, Observable, finalize, of, switchMap, tap } from 'rxjs';

import { ApiService } from '../core/api.service';

/** What the engine says about how an answer was produced. */
export type GuideKind =
  | 'answered' | 'closed' | 'out_of_zone' | 'unavailable' | 'refused'
  | 'truncated' | 'error' | 'disabled' | 'limited';

/** POST /guide/ask → one answer of the bot-guide. */
export interface GuideAnswer {
  sessionId: string;
  text: string;
  kind: GuideKind;
  modelCalls: number;
  toolCalls: number;
  durationMs: number;
  at: string;
}

export interface GuideMessage {
  role: 'user' | 'assistant';
  text: string;
  at: string;
  answer?: GuideAnswer;
  failed?: boolean;
}

/** One test of the imported acceptance suite (GET /guide/tests). */
export interface GuideTest {
  id: string;
  criterion?: string;
  form?: string;
  question: string;
  expected?: string;
  check?: string;
  source?: string;
  scenario?: string;
  origin?: string;
  reconcile?: string;
  /** Retired by a later edition: kept with its verdict, out of the score. */
  retired?: boolean;
  version?: string;
  by?: string;
  at?: string;
}

/** The last import's passport. */
export interface GuideSuiteMeta {
  version?: string;
  file?: string;
  created: number;
  updated: number;
  unchanged: number;
  by?: string;
  at?: string;
}

export interface GuideSuite {
  suite: GuideSuiteMeta;
  tests: GuideTest[];
}

export type GuideVerdict = 'pass' | 'fail' | '';

/** GET/PUT /guide/test-results — the latest verdict per test. */
export interface GuideTestResult {
  testId: string;
  question: string;
  answer: string;
  kind?: string;
  verdict?: GuideVerdict;
  comment?: string;
  askedAt?: string;
  by?: string;
  at?: string;
}

/** Status-chip token per answer kind: green answered, amber a rule's
 *  refusal (which is the expected outcome for closed data), red a failure,
 *  grey a guide that was not asked at all. */
export function guideKindToken(kind: string | undefined): string {
  switch (kind) {
    case 'answered': return 'done';
    case 'closed':
    case 'out_of_zone': return 'review';
    case 'disabled':
    case 'limited': return 'draft';
    default: return 'blocked';
  }
}

/** Orders test ids by key: the prefix as text, the trailing number as a
 *  number — T-2 before T-10, CLOSED-* before T-*. Mirrors guide.TestKeyLess. */
export function compareTestKeys(a: string, b: string): number {
  const split = (s: string): [string, number | null] => {
    const m = /^(.*?)(\d+)$/.exec(s.toUpperCase());
    return m ? [m[1], Number(m[2])] : [s.toUpperCase(), null];
  };
  const [pa, na] = split(a);
  const [pb, nb] = split(b);
  if (pa !== pb) return pa < pb ? -1 : 1;
  if (na !== null && nb !== null && na !== nb) return na - nb;
  return a < b ? -1 : a > b ? 1 : 0;
}

/** The protocol as CSV (RFC 4180 quoting, BOM so Excel reads UTF-8): each
 *  test as imported beside its latest run, in key order. The test columns
 *  carry headers the import reads, so the file can be imported back. */
export function guideResultsCsv(tests: readonly GuideTest[], results: Readonly<Record<string, GuideTestResult>>): string {
  const q = (v: unknown) => `"${String(v ?? '').replace(/"/g, '""')}"`;
  const head = ['test', 'criterion', 'question', 'expected', 'check', 'origin', 'retired',
    'verdict', 'comment', 'kind', 'askedAt', 'by', 'at', 'answer', 'form', 'source', 'scenario', 'reconcile', 'previousQuestion', 'previousAnswer', 'previousVerdict', 'previousComment',
    'previousKind', 'previousAskedAt', 'previousBy', 'previousAt'];
  const byId = new Map(tests.map((t) => [t.id, t]));
  const ids = [...new Set([...tests.map((t) => t.id), ...Object.keys(results)])].sort(compareTestKeys);
  const rows = ids.map((id) => {
    const t = byId.get(id);
    const saved = results[id];
    const previous = t && saved && saved.question !== t.question ? saved : undefined;
    const r = previous ? undefined : saved;
    return [id, t?.criterion ?? '', t?.question || r?.question || '', t?.expected ?? '', t?.check ?? '',
      t?.origin ?? '', t?.retired ? 'yes' : '', r?.verdict ?? '', r?.comment ?? '', r?.kind ?? '',
      r?.askedAt ?? '', r?.by ?? '', r?.at ?? '', r?.answer ?? '', t?.form, t?.source, t?.scenario, t?.reconcile,
      previous?.question, previous?.answer, previous?.verdict, previous?.comment,
      previous?.kind, previous?.askedAt, previous?.by, previous?.at]
      .map(q).join(',');
  });
  return '﻿' + [head.map(q).join(','), ...rows].join('\r\n') + '\r\n';
}

/**
 * The bot-guide's web dialog (admin-only for now: the test-suite run).
 * One running dialog — it survives switching between the dialog and the
 * suite view, and "new conversation" starts a fresh server session.
 */
@Injectable({ providedIn: 'root' })
export class GuideBotStore {
  private readonly api = inject(ApiService);

  readonly draft = signal('');
  readonly messages = signal<GuideMessage[]>([]);
  readonly sessionId = signal<string | null>(null);
  readonly resetting = signal(false);
  readonly started = signal<number | null>(null);
  readonly busy = computed(() => this.started() !== null || this.resetting());

  readonly suite = signal<GuideSuite | null>(null);
  readonly results = signal<Record<string, GuideTestResult>>({});
  readonly suiteState = signal<'loading' | 'ready' | 'error'>('loading');
  readonly resultsState = signal<'loading' | 'ready' | 'error'>('loading');
  readonly ready = computed(() => this.suiteState() === 'ready' && this.resultsState() === 'ready');
  readonly running = signal<ReadonlyMap<string, number>>(new Map());
  readonly pending = signal<ReadonlyMap<string, GuideTestResult>>(new Map());
  readonly conflicts = signal<ReadonlySet<string>>(new Set());
  private readonly base = new Map<string, string>();
  readonly failedSaves = computed(() => [...this.pending().keys()].filter(id => !this.saving().has(id)));
  readonly saving = signal<ReadonlySet<string>>(new Set());
  readonly importing = signal(false);
  readonly unsettled = computed(() => this.pending().size > 0 || this.running().size > 0);
  private suiteRead = 0;
  private resultsRead = 0;

  readonly summary = computed(() => {
    const tests = (this.suite()?.tests ?? []).filter(t => !t.retired);
    const res = this.results();
    let pass = 0, fail = 0, open = 0;
    for (const t of tests) {
      const row = this.pending().get(t.id) ?? res[t.id];
      const v = row?.question === t.question ? row.verdict : '';
      if (v === 'pass') pass++;
      else if (v === 'fail') fail++;
      else open++;
    }
    return { pass, fail, open, total: tests.length };
  });

  ask(text: string, retry?: GuideMessage): Observable<GuideAnswer> {
    if (this.busy() || !text.trim() || Array.from(text.trim()).length > 4000) return EMPTY;
    const question: GuideMessage = { role: 'user', text, at: new Date().toISOString() };
    this.messages.update(rows => [...rows.filter(row => row !== retry), question]);
    this.started.set(Date.now());
    return this.post(this.sessionId(), text).pipe(
      tap({
        next: a => {
          this.sessionId.set(a.sessionId);
          this.messages.update(rows => [...rows, { role: 'assistant', text: a.text, at: a.at, answer: a }]);
        },
        error: () => this.messages.update(rows => rows.map(row => row === question ? { ...row, failed: true } : row)),
      }),
      finalize(() => this.started.set(null)),
    );
  }

  newConversation(): Observable<void> {
    if (this.busy()) return EMPTY;
    const id = this.sessionId();
    this.resetting.set(true);
    const request = id ? this.api.post<void>('/guide/reset', { sessionId: id }) : of(undefined);
    return request.pipe(
      tap(() => {
        this.messages.set([]);
        this.sessionId.set(null);
      }),
      finalize(() => this.resetting.set(false)),
    );
  }

  loadSuite(): Observable<GuideSuite> {
    const read = ++this.suiteRead;
    this.suiteState.set('loading');
    return this.api.get<GuideSuite>('/guide/tests').pipe(tap({
      next: s => {
        if (read !== this.suiteRead) return;
        this.suite.set({ ...s, tests: [...s.tests].sort((a, b) => compareTestKeys(a.id, b.id)) });
        this.suiteState.set('ready');
      },
      error: () => { if (read === this.suiteRead) this.suiteState.set('error'); },
    }));
  }

  importSuite(file: File): Observable<GuideSuiteMeta> {
    if (this.importing() || this.unsettled()) return EMPTY;
    const form = new FormData();
    form.append('file', file, file.name);
    this.importing.set(true);
    return this.api.postForm<GuideSuiteMeta>('/guide/tests/import', form).pipe(
      finalize(() => this.importing.set(false)),
    );
  }

  loadResults(): Observable<{ results: GuideTestResult[] }> {
    const read = ++this.resultsRead;
    const before = this.results();
    this.resultsState.set('loading');
    return this.api.get<{ results: GuideTestResult[] }>('/guide/test-results').pipe(tap({
      next: r => {
        if (read !== this.resultsRead) return;
        const rows = new Map(r.results.map(row => [row.testId, row]));
        for (const [id, row] of Object.entries(this.results())) {
          if (before[id] !== row) rows.set(id, row);
        }
        this.results.set(Object.fromEntries(rows));
        this.resultsState.set('ready');
      },
      error: () => { if (read === this.resultsRead) this.resultsState.set('error'); },
    }));
  }

  runTest(t: GuideTest): Observable<GuideTestResult> {
    if (!this.ready() || t.retired || this.importing() || this.running().has(t.id) || this.pending().has(t.id)) return EMPTY;
    const prev = this.results()[t.id];
    this.running.update(runs => new Map(runs).set(t.id, Date.now()));
    return this.post(null, t.question).pipe(
      switchMap(a => {
        const comment = prev?.question === t.question ? prev.comment ?? '' : '';
        return this.enqueue({ testId: t.id, question: t.question, answer: a.text, kind: a.kind, verdict: '', comment, askedAt: a.at }, prev?.at);
      }),
      finalize(() => this.running.update(runs => {
        const next = new Map(runs);
        next.delete(t.id);
        return next;
      })),
    );
  }

  editResult(t: GuideTest, patch: Pick<GuideTestResult, 'comment' | 'verdict'>): Observable<GuideTestResult> {
    const row = this.pending().get(t.id) ?? this.results()[t.id];
    if (!this.ready() || this.importing() || t.retired || this.running().has(t.id) || this.conflicts().has(t.id) || row?.question !== t.question) return EMPTY;
    return this.enqueue({ ...row, ...patch }, row.at);
  }

  private enqueue(row: GuideTestResult, at?: string): Observable<GuideTestResult> {
    if (!this.pending().has(row.testId)) this.base.set(row.testId, at ?? '0001-01-01T00:00:00Z');
    this.pending.update(rows => new Map(rows).set(row.testId, row));
    return this.drain(row.testId);
  }

  retrySave(id: string): Observable<GuideTestResult> {
    if (!this.ready() || !this.pending().has(id) || this.saving().has(id) || this.conflicts().has(id)) return EMPTY;
    return this.drain(id);
  }

  discard(id: string): void {
    if (this.saving().has(id)) return;
    this.base.delete(id);
    this.pending.update(rows => {
      const next = new Map(rows);
      next.delete(id);
      return next;
    });
    this.conflicts.update(ids => {
      const next = new Set(ids);
      next.delete(id);
      return next;
    });
  }

  private drain(id: string): Observable<GuideTestResult> {
    if (this.saving().has(id)) return EMPTY;
    this.saving.update(ids => new Set(ids).add(id));
    return this.flush(id).pipe(finalize(() => this.saving.update(ids => {
      const next = new Set(ids);
      next.delete(id);
      return next;
    })));
  }

  // PUT replaces a whole row. Drain the newest merged edit only after the previous write returns.
  private flush(id: string): Observable<GuideTestResult> {
    const row = this.pending().get(id)!;
    const { question, answer, kind, verdict, comment, askedAt } = row;
    return this.api.put<GuideTestResult>(`/guide/test-results/${encodeURIComponent(id)}`,
      { question, answer, kind, verdict, comment, askedAt, baseAt: this.base.get(id) }).pipe(
      tap({ error: err => {
        if (err.status === 409) this.conflicts.update(ids => new Set(ids).add(id));
      } }),
      switchMap(saved => {
        this.base.set(id, saved.at ?? '0001-01-01T00:00:00Z');
        this.results.update(rows => ({ ...rows, [id]: saved }));
        if (this.pending().get(id) !== row) return this.flush(id);
        this.base.delete(id);
        this.pending.update(rows => {
          const next = new Map(rows);
          next.delete(id);
          return next;
        });
        return of(saved);
      }),
    );
  }

  private post(sessionId: string | null, text: string): Observable<GuideAnswer> {
    return this.api.post<GuideAnswer>('/guide/ask', sessionId ? { sessionId, text } : { text });
  }
}
