import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, finalize, map, switchMap, tap } from 'rxjs';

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
    'verdict', 'comment', 'kind', 'askedAt', 'by', 'at', 'answer'];
  const byId = new Map(tests.map((t) => [t.id, t]));
  const ids = [...new Set([...tests.map((t) => t.id), ...Object.keys(results)])].sort(compareTestKeys);
  const rows = ids.map((id) => {
    const r = results[id];
    const t = byId.get(id);
    return [id, t?.criterion ?? '', t?.question || r?.question || '', t?.expected ?? '', t?.check ?? '',
      t?.origin ?? '', t?.retired ? 'yes' : '', r?.verdict ?? '', r?.comment ?? '', r?.kind ?? '',
      r?.askedAt ?? '', r?.by ?? '', r?.at ?? '', r?.answer ?? '']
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

  readonly messages = signal<GuideMessage[]>([]);
  readonly sessionId = signal<string | null>(null);
  readonly busy = signal(false);

  readonly suite = signal<GuideSuite | null>(null);
  readonly results = signal<Record<string, GuideTestResult>>({});
  /** Test ids whose question is being answered right now. */
  readonly running = signal<ReadonlySet<string>>(new Set());

  readonly summary = computed(() => {
    const tests = (this.suite()?.tests ?? []).filter((t) => !t.retired);
    const res = this.results();
    let pass = 0, fail = 0, open = 0;
    for (const t of tests) {
      const v = res[t.id]?.verdict;
      if (v === 'pass') pass++;
      else if (v === 'fail') fail++;
      else open++;
    }
    return { pass, fail, open, total: tests.length };
  });

  /** Ask inside the running dialog. */
  ask(text: string): Observable<GuideAnswer> {
    const at = new Date().toISOString();
    this.messages.update((m) => [...m, { role: 'user', text, at }]);
    this.busy.set(true);
    return this.post(this.sessionId(), text).pipe(
      tap((a) => {
        this.sessionId.set(a.sessionId);
        this.messages.update((m) => [...m, { role: 'assistant', text: a.text, at: a.at, answer: a }]);
      }),
      finalize(() => this.busy.set(false)),
    );
  }

  /** Clear the dialog: the server session's turns go too. */
  newConversation(): Observable<void> | null {
    const id = this.sessionId();
    this.messages.set([]);
    this.sessionId.set(null);
    return id ? this.api.post<void>('/guide/reset', { sessionId: id }) : null;
  }

  loadSuite(): Observable<GuideSuite> {
    return this.api.get<GuideSuite>('/guide/tests').pipe(
      tap((s) => this.suite.set({ ...s, tests: [...s.tests].sort((a, b) => compareTestKeys(a.id, b.id)) })),
    );
  }

  /** Upsert the tests of a suite file by id (graph editors), then reload. */
  importSuite(file: File): Observable<GuideSuiteMeta> {
    const form = new FormData();
    form.append('file', file, file.name);
    return this.api.postForm<GuideSuiteMeta>('/guide/tests/import', form).pipe(
      switchMap((meta) => this.loadSuite().pipe(map(() => meta))),
    );
  }

  loadResults(): Observable<{ results: GuideTestResult[] }> {
    return this.api.get<{ results: GuideTestResult[] }>('/guide/test-results').pipe(
      tap((r) => this.results.set(Object.fromEntries(r.results.map((x) => [x.testId, x])))),
    );
  }

  /** Ask a test's question in a dialog of its own — the suite's rule that
   *  earlier answers must not bear on the next test. The answer is stored
   *  unjudged right away so it survives a reload. */
  runTest(t: GuideTest): Observable<GuideAnswer> {
    this.running.update((s) => new Set(s).add(t.id));
    return this.post(null, t.question).pipe(
      tap((a) => {
        const prev = this.results()[t.id];
        // A new answer voids the old verdict: it judged a different text.
        this.saveResult(t.id, {
          question: t.question, answer: a.text, kind: a.kind, verdict: '',
          comment: prev?.comment ?? '', askedAt: a.at,
        }).subscribe();
      }),
      finalize(() => this.running.update((s) => { const n = new Set(s); n.delete(t.id); return n; })),
    );
  }

  saveResult(testId: string, body: Omit<GuideTestResult, 'testId' | 'by' | 'at'>): Observable<GuideTestResult> {
    return this.api.put<GuideTestResult>(`/guide/test-results/${encodeURIComponent(testId)}`, body).pipe(
      tap((r) => this.results.update((m) => ({ ...m, [r.testId]: r }))),
    );
  }

  private post(sessionId: string | null, text: string): Observable<GuideAnswer> {
    return this.api.post<GuideAnswer>('/guide/ask', sessionId ? { sessionId, text } : { text });
  }
}
