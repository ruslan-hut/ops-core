import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { TranslationService } from '../core/i18n/translation.service';
import { ArticleResult, WikiArticles, WikiStore } from './wiki.store';

describe('Built-in Wiki articles', () => {
  const unavailable = { status: 503, statusText: 'Unavailable' };
  let http: HttpTestingController;
  let articles: WikiArticles;
  const lang = signal('uk');

  beforeEach(() => {
    lang.set('uk');
    TestBed.configureTestingModule({ providers: [
      provideHttpClient(), provideHttpClientTesting(),
      { provide: TranslationService, useValue: { lang } },
    ] });
    http = TestBed.inject(HttpTestingController);
    articles = TestBed.inject(WikiArticles);
  });

  afterEach(() => http.verify());

  it('requests only the selected article and reuses a completed response', () => {
    const seen: ArticleResult[] = [];
    articles.read('ops-guide', 'uk').subscribe(r => seen.push(r));
    http.expectOne('assets/wiki/uk/ops-guide.json').flush({ slug: 'ops-guide' });
    articles.read('ops-guide', 'uk').subscribe(r => seen.push(r));
    expect(seen.map(r => r.doc?.slug)).toEqual(['ops-guide', 'ops-guide']);
  });

  it('distinguishes an unknown slug from a failed request and allows retry', () => {
    articles.read('unknown', 'uk').subscribe(r => expect(r).toEqual({ language: 'uk' }));
    articles.read('graph', 'uk').subscribe(r => expect(r.failed).toBeTrue());
    http.expectOne('assets/wiki/uk/graph.json').flush(null, unavailable);
    http.expectNone('assets/wiki/uk/graph.json');
    articles.read('graph', 'uk').subscribe(r => expect(r.doc?.slug).toBe('graph'));
    http.expectOne('assets/wiki/uk/graph.json').flush({ slug: 'graph' });
  });

  it('identifies the fallback language and retries only the missing translation', () => {
    const languages: string[] = [];
    const read = () => articles.read('graph', 'en').subscribe(r => languages.push(r.language));
    read();
    http.expectOne('assets/wiki/en/graph.json').flush(null, unavailable);
    http.expectOne('assets/wiki/uk/graph.json').flush({ slug: 'graph' });
    read();
    http.expectOne('assets/wiki/en/graph.json').flush({ slug: 'graph' });
    expect(languages).toEqual(['uk', 'en']);
  });

  it('shows available articles while another is pending and retries only failures', () => {
    const store = TestBed.inject(WikiStore);
    TestBed.flushEffects();
    const pending = http.match(() => true);
    const failed = pending.pop()!;
    for (const [i, request] of pending.entries()) request.flush({ slug: String(i), order: i });
    expect(store.index().length).toBeGreaterThan(0);
    expect(store.loading()).toBeTrue();
    failed.flush(null, unavailable);
    expect(store.error()).toBeTrue();
    expect(store.loading()).toBeFalse();
    store.retry();
    TestBed.flushEffects();
    http.expectOne(failed.request.url).flush({ slug: 'recovered' });
    expect(store.index().length).toBe(pending.length + 1);
    expect(store.error()).toBeFalse();
  });

  it('cancels the old language requests and keeps completed articles cached', () => {
    const store = TestBed.inject(WikiStore);
    TestBed.flushEffects();
    http.expectOne('assets/wiki/uk/graph.json').flush({ slug: 'graph' });
    const old = http.match(() => true);
    lang.set('en');
    TestBed.flushEffects();
    expect(old.every(r => r.cancelled)).toBeTrue();
    const english = http.match(() => true);
    lang.set('uk');
    TestBed.flushEffects();
    expect(english.every(r => r.cancelled)).toBeTrue();
    expect(store.index()[0].slug).toBe('graph');
    http.expectNone('assets/wiki/uk/graph.json');
    http.match(() => true).forEach(r => r.flush({ slug: r.request.url }));
  });
});
