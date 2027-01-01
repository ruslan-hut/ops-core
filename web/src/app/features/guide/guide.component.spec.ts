import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { GuideComponent } from './guide.component';
import { GuideBotStore, GuideSuite, compareTestKeys, guideKindToken, guideResultsCsv } from '../../state/guide-bot.store';

const suite: GuideSuite = {
  suite: { version: 'v1.10', created: 2, updated: 0, unchanged: 0, at: '2026-11-17T12:00:00Z' },
  tests: [
    { id: 'T-36', criterion: 'c', question: 'q36', expected: 'e', check: 'k', source: 's' },
    { id: 'T-41', criterion: 'c', question: 'q "41"', expected: 'e', check: 'k', source: '' },
  ],
};

describe('guide-bot helpers', () => {
  it('maps answer kinds onto status tokens', () => {
    expect(guideKindToken('answered')).toBe('done');
    expect(guideKindToken('closed')).toBe('review');
    expect(guideKindToken('limited')).toBe('draft');
    expect(guideKindToken('truncated')).toBe('blocked');
    expect(guideKindToken(undefined)).toBe('blocked');
  });

  it('writes the protocol as quoted CSV in key order, unrun tests included', () => {
    const csv = guideResultsCsv(suite.tests, {
      'T-41': { testId: 'T-41', question: 'q "41"', answer: 'a,\nb', verdict: 'fail', comment: 'x' },
      'CLOSED-1': { testId: 'CLOSED-1', question: 'qc', answer: 'ac', verdict: 'pass' },
    });
    expect(csv.charCodeAt(0)).toBe(0xfeff);
    const lines = csv.slice(1).split('\r\n');
    expect(lines[0].startsWith('"test","criterion","question"')).toBeTrue();
    expect(lines[0]).toContain('"form","source","scenario","reconcile"');
    expect(lines[1]).toContain('"CLOSED-1","","qc","","","","","pass"');
    expect(lines[2]).toContain('"T-36","c","q36","e","k","","","","","","","","","","","s"');
    expect(lines[3]).toContain('"T-41","c","q ""41""","e","k","","","fail","x","","","","","a,\nb"');
  });

  it('orders test keys by their number, not as text', () => {
    expect(['T-10', 'T-2', 'CLOSED-1', 'T-01'].sort(compareTestKeys)).toEqual(['CLOSED-1', 'T-01', 'T-2', 'T-10']);
  });
});

describe('GuideBotStore', () => {
  let store: GuideBotStore;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    store = TestBed.inject(GuideBotStore);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  function ready(): void {
    store.suite.set(suite);
    store.suiteState.set('ready');
    store.resultsState.set('ready');
  }

  it('merges a comment blur and verdict change while the first write is pending', () => {
    ready();
    const t = suite.tests[0];
    store.results.set({ [t.id]: { testId: t.id, question: t.question, answer: 'A', verdict: 'pass' } });
    store.editResult(t, { comment: 'note' }).subscribe();
    const first = http.expectOne(r => r.method === 'PUT');
    store.editResult(t, { verdict: 'fail' }).subscribe();
    http.expectNone(r => r.method === 'PUT');
    first.flush({ ...first.request.body, testId: t.id, at: '2026-11-17T12:00:00Z' });
    const second = http.expectOne(r => r.method === 'PUT');
    expect(second.request.body.baseAt).toBe('2026-11-17T12:00:00Z');
    expect(second.request.body).toEqual(jasmine.objectContaining({ comment: 'note', verdict: 'fail' }));
    second.flush({ ...second.request.body, testId: t.id });
    expect(store.pending().size).toBe(0);
    expect(store.summary().fail).toBe(1);
  });

  it('retries the saved answer without asking twice', () => {
    ready();
    const t = suite.tests[0];
    store.runTest(t).subscribe({ error: () => {} });
    http.expectOne(r => r.url.endsWith('/ask')).flush({ text: 'answer', kind: 'answered' });
    http.expectOne(r => r.method === 'PUT').flush({}, { status: 503, statusText: 'Offline' });
    expect(store.pending().get(t.id)?.answer).toBe('answer');
    store.runTest(t).subscribe();
    store.retrySave(t.id).subscribe();
    const retry = http.expectOne(r => r.method === 'PUT');
    retry.flush({ ...retry.request.body, testId: t.id });
    expect(store.unsettled()).toBeFalse();
    expect(store.results()[t.id].answer).toBe('answer');
  });

  it('keeps stale runs out of the score and protects retired tests', () => {
    ready();
    const t = suite.tests[0];
    store.results.set({ [t.id]: { testId: t.id, question: 'old', answer: 'A', verdict: 'pass' } });
    expect(store.summary().pass).toBe(0);
    expect(guideResultsCsv([t], store.results())).toContain('"old","A","pass",""');
    store.editResult(t, { verdict: 'fail' }).subscribe();
    store.runTest({ ...t, retired: true }).subscribe();
    http.expectNone(() => true);
  });

  it('ignores stale suite reads and blocks writes on failed results', () => {
    store.loadSuite().subscribe();
    const first = http.expectOne(r => r.url.endsWith('/tests'));
    store.loadSuite().subscribe();
    http.expectOne(r => r.url.endsWith('/tests')).flush(suite);
    first.flush({ ...suite, tests: [] });
    expect(store.suite()?.tests.length).toBe(2);
    store.loadResults().subscribe({ error: () => {} });
    http.expectOne(r => r.url.endsWith('/test-results')).flush({}, { status: 503, statusText: 'Offline' });
    expect(store.ready()).toBeFalse();
    store.runTest(suite.tests[0]).subscribe();
    http.expectNone(() => true);
  });

  it('preserves a conflicting draft until explicitly discarded', () => {
    ready();
    const t = suite.tests[0];
    store.results.set({ [t.id]: { testId: t.id, question: t.question, answer: 'A', at: '2026-11-17T12:00:00Z' } });
    store.editResult(t, { verdict: 'fail' }).subscribe({ error: () => {} });
    const put = http.expectOne(r => r.method === 'PUT');
    expect(put.request.body.baseAt).toBe('2026-11-17T12:00:00Z');
    put.flush({ code: 'result_changed' }, { status: 409, statusText: 'Conflict' });
    expect(store.conflicts().has(t.id)).toBeTrue();
    expect(store.failedSaves()).toEqual([t.id]);
    store.retrySave(t.id).subscribe();
    http.expectNone(() => true);
    store.discard(t.id);
    expect(store.summary().fail).toBe(0);
    expect(store.unsettled()).toBeFalse();
  });

  it('retains the dialog after failed reset and a later draft during retry', () => {
    store.ask('x'.repeat(4001)).subscribe();
    http.expectNone(() => true);
    store.ask('question').subscribe({ error: () => {} });
    http.expectOne(r => r.url.endsWith('/ask')).flush({}, { status: 503, statusText: 'Offline' });
    expect(store.messages()[0].failed).toBeTrue();
    store.draft.set('next');
    store.ask('question', store.messages()[0]).subscribe();
    http.expectOne(r => r.url.endsWith('/ask')).flush({ sessionId: 's1', text: 'answer' });
    store.newConversation().subscribe({ error: () => {} });
    store.ask('blocked').subscribe();
    http.expectOne(r => r.url.endsWith('/reset')).flush({}, { status: 503, statusText: 'Offline' });
    expect(store.sessionId()).toBe('s1');
    expect(store.messages().length).toBe(2);
    expect(store.draft()).toBe('next');
  });

  it('opens a session with the first question and continues it', () => {
    store.ask('one').subscribe();
    const first = http.expectOne((r) => r.url.endsWith('/guide/ask'));
    expect(first.request.body).toEqual({ text: 'one' });
    expect(store.busy()).toBeTrue();
    first.flush({ sessionId: 's1', text: 'A', kind: 'answered', modelCalls: 1, toolCalls: 0, durationMs: 10, at: 'now' });
    expect(store.busy()).toBeFalse();
    expect(store.messages().map((m) => m.role)).toEqual(['user', 'assistant']);

    store.ask('two').subscribe();
    const second = http.expectOne((r) => r.url.endsWith('/guide/ask'));
    expect(second.request.body).toEqual({ sessionId: 's1', text: 'two' });
    second.flush({ sessionId: 's1', text: 'B', kind: 'answered', modelCalls: 1, toolCalls: 0, durationMs: 10, at: 'now' });

    store.newConversation()!.subscribe();
    const reset = http.expectOne((r) => r.url.endsWith('/guide/reset'));
    expect(reset.request.body).toEqual({ sessionId: 's1' });
    reset.flush(null);
    expect(store.messages()).toEqual([]);
    expect(store.sessionId()).toBeNull();
  });

  it('asks a test in a fresh dialog and stores the answer unjudged', () => {
    ready();
    store.results.set({ 'T-36': { testId: 'T-36', question: 'q36', answer: 'old', verdict: 'pass', comment: 'keep' } });
    store.sessionId.set('dialog');
    store.runTest(suite.tests[0]).subscribe();
    expect(store.running().has('T-36')).toBeTrue();
    const ask = http.expectOne((r) => r.url.endsWith('/guide/ask'));
    expect(ask.request.body).toEqual({ text: 'q36' });
    ask.flush({ sessionId: 's2', text: 'new', kind: 'answered', modelCalls: 2, toolCalls: 3, durationMs: 10, at: 'when' });
    expect(store.running().size).toBe(1);
    expect(store.sessionId()).toBe('dialog');

    const put = http.expectOne((r) => r.url.endsWith('/guide/test-results/T-36'));
    expect(put.request.method).toBe('PUT');
    expect(put.request.body).toEqual({ baseAt: '0001-01-01T00:00:00Z', question: 'q36', answer: 'new', kind: 'answered', verdict: '', comment: 'keep', askedAt: 'when' });
    put.flush({ testId: 'T-36', question: 'q36', answer: 'new', verdict: '' });
    expect(store.running().size).toBe(0);
    expect(store.results()['T-36'].answer).toBe('new');
  });

  it('sorts the loaded suite by key and keeps retired tests out of the score', () => {
    store.loadSuite().subscribe();
    http.expectOne((r) => r.url.endsWith('/guide/tests')).flush({
      suite: { created: 0, updated: 0, unchanged: 0 },
      tests: [{ id: 'T-10', question: 'a' }, { id: 'T-2', question: 'b' }, { id: 'T-20', question: 'c', retired: true }],
    });
    expect(store.suite()!.tests.map((t) => t.id)).toEqual(['T-2', 'T-10', 'T-20']);
    expect(store.summary().total).toBe(2);
  });

  it('reports the upload separately from a subsequent reload', () => {
    let meta: unknown;
    store.importSuite(new File(['x'], 'suite.xlsx')).subscribe((m) => (meta = m));
    const up = http.expectOne((r) => r.url.endsWith('/guide/tests/import'));
    expect(up.request.body instanceof FormData).toBeTrue();
    up.flush({ version: 'v1.10', created: 1, updated: 0, unchanged: 0 });
    http.expectNone(r => r.url.endsWith('/guide/tests'));
    expect((meta as { version: string }).version).toBe('v1.10');
  });
});

describe('GuideComponent', () => {
  it('renders the dialog and switches to the suite', async () => {
    await TestBed.configureTestingModule({
      imports: [GuideComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(GuideComponent);
    fixture.detectChanges();
    http.expectOne((r) => r.url.endsWith('/guide/tests')).flush(suite);
    http.expectOne((r) => r.url.endsWith('/guide/test-results')).flush({ results: [] });
    fixture.detectChanges();

    const el: HTMLElement = fixture.nativeElement;
    expect(el.querySelector('.gd__composer textarea')).not.toBeNull();

    (el.querySelectorAll('.ds-seg__btn')[1] as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(el.querySelectorAll('.gd__test').length).toBe(2);
    expect(el.textContent).toContain('q36');
    expect(el.querySelector('.gd__pager')).toBeNull();
  });

  it('pages a long suite by ten', async () => {
    await TestBed.configureTestingModule({
      imports: [GuideComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(GuideComponent);
    fixture.detectChanges();
    const tests = Array.from({ length: 23 }, (_, i) => ({ id: `T-${i + 1}`, question: `q${i + 1}` }));
    http.expectOne((r) => r.url.endsWith('/guide/tests')).flush({ suite: { created: 23, updated: 0, unchanged: 0 }, tests });
    http.expectOne((r) => r.url.endsWith('/guide/test-results')).flush({ results: [] });
    const el: HTMLElement = fixture.nativeElement;
    (el.querySelectorAll('.ds-seg__btn')[1] as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(el.querySelectorAll('.gd__test').length).toBe(10);
    expect(el.querySelector('.gd__test')!.textContent).toContain('T-1');
    expect(el.querySelectorAll('.gd__pager').length).toBe(2);

    const lastPage = Array.from(el.querySelectorAll('.gd__pager')[0].querySelectorAll('button'))
      .find((b) => b.textContent!.trim() === '3') as HTMLButtonElement;
    lastPage.click();
    fixture.detectChanges();
    expect(el.querySelectorAll('.gd__test').length).toBe(3);
    expect(el.querySelector('.gd__test')!.textContent).toContain('T-21');
  });
});
