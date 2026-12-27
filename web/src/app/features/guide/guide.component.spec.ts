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
    expect(lines[1]).toBe('"CLOSED-1","","qc","","","","","pass","","","","","","ac"');
    expect(lines[2]).toBe('"T-36","c","q36","e","k","","","","","","","","",""');
    expect(lines[3]).toBe('"T-41","c","q ""41""","e","k","","","fail","x","","","","","a,\nb"');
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
    store.results.set({ 'T-36': { testId: 'T-36', question: 'q36', answer: 'old', verdict: 'pass', comment: 'keep' } });
    store.sessionId.set('dialog');
    store.runTest(suite.tests[0]).subscribe();
    expect(store.running().has('T-36')).toBeTrue();
    const ask = http.expectOne((r) => r.url.endsWith('/guide/ask'));
    expect(ask.request.body).toEqual({ text: 'q36' });
    ask.flush({ sessionId: 's2', text: 'new', kind: 'answered', modelCalls: 2, toolCalls: 3, durationMs: 10, at: 'when' });
    expect(store.running().size).toBe(0);
    expect(store.sessionId()).toBe('dialog');

    const put = http.expectOne((r) => r.url.endsWith('/guide/test-results/T-36'));
    expect(put.request.method).toBe('PUT');
    expect(put.request.body).toEqual({ question: 'q36', answer: 'new', kind: 'answered', verdict: '', comment: 'keep', askedAt: 'when' });
    put.flush({ testId: 'T-36', question: 'q36', answer: 'new', verdict: '' });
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

  it('imports a suite file and reloads the list', () => {
    let meta: unknown;
    store.importSuite(new File(['x'], 'suite.xlsx')).subscribe((m) => (meta = m));
    const up = http.expectOne((r) => r.url.endsWith('/guide/tests/import'));
    expect(up.request.body instanceof FormData).toBeTrue();
    up.flush({ version: 'v1.10', created: 1, updated: 0, unchanged: 0 });
    http.expectOne((r) => r.url.endsWith('/guide/tests')).flush({ suite: { created: 1, updated: 0, unchanged: 0 }, tests: [] });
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
