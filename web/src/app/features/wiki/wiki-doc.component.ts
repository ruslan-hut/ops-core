import { Location } from '@angular/common';
import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, afterNextRender, computed, effect, inject, signal,
} from '@angular/core';
import { ActivatedRoute, Params, Router, RouterLink } from '@angular/router';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { animationFrameScheduler, auditTime, fromEvent, map, merge } from 'rxjs';

import { TranslationService } from '../../core/i18n/translation.service';
import { SectionsStore } from '../../state/sections.store';
import { SessionStore } from '../../state/session.store';
import { ArticleResult, WikiArticles } from '../../state/wiki.store';
import { copyText } from '../../shared/clipboard';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { WikiSectionsComponent } from './wiki-sections.component';

@Component({
  selector: 'op-wiki-doc',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, RouterLink, ButtonComponent, PageComponent, IconComponent, WikiSectionsComponent],
  template: `
    <ds-page #page="dsPage" [heading]="doc()?.title ?? ''"
             [back]="{ label: 'wiki.title' | translate, link: '/wiki', query: catalogQuery }">
      @if (doc(); as d) {
        <ds-button ngProjectAs="[ds-page-actions]" variant="ghost" size="toolbar" (click)="copyLink()"
                   [ariaLabel]="'materials.copyLink' | translate" [title]="'materials.copyLink' | translate">
          <ds-icon ds-button-leading name="link" [size]="18" />
          <span class="ds-label-wide">{{ 'materials.copyLink' | translate }}</span>
        </ds-button>
      }
      @if (!result()) {
        <p role="status">{{ 'common.loading' | translate }}</p>
      } @else if (result()?.failed || result()?.language !== i18n.lang()) {
        <div class="wd__notice" role="alert">
          {{ (result()?.failed ? 'wiki.errors.load_failed' : 'wiki.guide.fallback') | translate }}
          <ds-button variant="secondary" size="sm" (click)="retry()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      } @else if (!doc()) {
        <p role="status">{{ 'wiki.errors.not_found' | translate }}</p>
      }
      @if (manualUrl(); as url) {
        <div>
          <p role="alert">{{ 'wiki.guide.copyFailed' | translate }}</p>
          <input #manual class="wd__url" readonly [value]="url" (focus)="manual.select()"
                 [attr.aria-label]="'wiki.guide.url' | translate" />
        </div>
      }
      @if (doc(); as d) {
        <div class="ds-record ds-record--reading" [class.wd__wide]="page.wide()">
          @if (contents().length) {
            <nav class="ds-record__side wd__toc" [attr.aria-label]="'wiki.guide.contents' | translate">
              @if (page.wide()) {
                <strong class="wd__label">{{ 'wiki.guide.contents' | translate }}</strong>
              } @else {
                <button class="wd__toggle" type="button" [attr.aria-expanded]="expanded()"
                        aria-controls="guide-links" (click)="toggleContents()">
                  {{ 'wiki.guide.contents' | translate }}
                  <ds-icon [name]="expanded() ? 'expand_less' : 'expand_more'" [size]="18" />
                </button>
              }
              <div id="guide-links" [hidden]="!page.wide() && !expanded()" [attr.lang]="result()?.language">
                @for (item of contents(); track item.id) {
                  <a [routerLink]="['/wiki', d.slug]" [fragment]="item.id" [state]="{ wikiQuery: catalogQuery }"
                     [attr.aria-current]="active() === item.id ? 'location' : null"
                     [class.wd__nested]="item.nested" (click)="select(item.id)">{{ item.title }}</a>
                }
              </div>
              @if (active()) {
                <button type="button" class="wd__share" (click)="copyLink(active())"
                        [attr.aria-label]="'wiki.guide.shareSection' | translate"
                        [title]="'wiki.guide.shareSection' | translate">
                  <ds-icon name="link" [size]="18" />
                  {{ (page.wide() ? 'wiki.guide.shareSection' : 'wiki.guide.sectionLink') | translate }}
                </button>
              }
            </nav>
          }
          <div class="ds-record__main wd__text" [attr.lang]="result()?.language">
            @if (d.audience) {
              <p class="wd__audience">
                <ds-icon name="group" [size]="15" />
                <span>{{ d.audience }}</span>
              </p>
            }
            <op-wiki-sections [sections]="sections()" [anchors]="anchors()" />
          </div>
        </div>
      }
    </ds-page>
  `,
  styles: [`
    .ds-record--reading { --reading-width: 41rem; }
    .wd__text { max-width: var(--reading-width); grid-column: 1; }
    /* A narrow desktop keeps the shell's floating creation button. */
    @media (min-width: 768px) {
      .ds-record:not(.wd__wide) .wd__text { margin-inline-end: 3rem; }
    }
    .wd__audience, .wd__notice { display: flex; align-items: center; gap: .5rem; margin: 0; }
    .wd__notice { flex-wrap: wrap; }
    .wd__audience { font-size: .875rem; color: var(--text-secondary); }
    .wd__url { width: min(100%, 41rem); padding: .5rem; font: inherit; color: inherit;
      border: 1px solid var(--border-subtle); background: var(--surface-raised); border-radius: var(--radius-sm); }
    .wd__toc { background: var(--surface-canvas); font-size: .875rem; }
    .wd__wide .wd__toc { grid-column: 2; grid-row: 1; gap: .5rem; }
    .wd__wide .wd__text { grid-row: 1; }
    .wd__label { padding: .5rem .75rem; }
    #guide-links { overflow-y: auto; min-height: 0; }
    #guide-links a {
      display: block; padding: .5rem .75rem; border-radius: var(--radius-sm);
      text-decoration: none; line-height: 1.45; color: var(--text-secondary); overflow-wrap: anywhere;
    }
    #guide-links a.wd__nested { padding-left: 1.75rem; font-size: .8125rem; }
    #guide-links a:hover, .wd__share:hover { background: var(--surface-sunken); color: var(--text-primary); }
    #guide-links a[aria-current] { color: var(--accent-fg); background: var(--accent); font-weight: 600; }
    .wd__toggle, .wd__share {
      display: flex; align-items: center; gap: .5rem; font: inherit; color: var(--text-primary);
      min-height: 44px; padding: .5rem .75rem; cursor: pointer; background: none; border: 0;
    }
    .wd__share { color: var(--accent); text-align: left; }
    .ds-record:not(.wd__wide) .wd__toc {
      position: sticky; top: var(--page-head, 0px); z-index: 4; display: grid;
      grid-template-columns: minmax(0, 1fr) auto; gap: 0; border-block: 1px solid var(--border-subtle);
    }
    .wd__toggle { justify-content: space-between; font-weight: 600; }
    .ds-record:not(.wd__wide) .wd__share { grid-column: 2; grid-row: 1; padding-inline: .5rem; font-size: .8125rem; }
    .ds-record:not(.wd__wide) #guide-links { grid-column: 1 / -1; grid-row: 2; max-height: 46dvh; }
    .ds-record:not(.wd__wide) #guide-links a { min-height: 44px; display: flex; align-items: center; }
  `],
})
export class WikiDocComponent {
  private readonly articles = inject(WikiArticles);
  private readonly session = inject(SessionStore);
  private readonly access = inject(SectionsStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  protected readonly i18n = inject(TranslationService);
  protected readonly catalogQuery: Params | undefined =
    this.router.getCurrentNavigation()?.extras.state?.['wikiQuery'] ??
    (inject(Location).getState() as { wikiQuery?: Params } | null)?.wikiQuery;
  private readonly slug = toSignal(this.route.paramMap.pipe(map(p => p.get('slug') ?? '')), { initialValue: '' });
  private readonly fragment = toSignal(this.route.fragment);
  private readonly attempt = signal(0);
  protected readonly result = signal<ArticleResult | null>(null);
  protected readonly doc = computed(() => this.result()?.doc);
  protected readonly expanded = signal(false);
  protected readonly active = signal('');
  private landed?: { id: string; top: number };
  protected readonly manualUrl = signal('');

  protected readonly sections = computed(() => (this.doc()?.sections ?? []).map(section => {
    const route = section.link?.route;
    let restriction: string | undefined;
    if (route === '/graph' && !this.access.has('knowledge_graph')) restriction = 'wiki.guide.graphOnly';
    if (route === '/bp' && !this.session.isSystemAdmin() && !this.session.isChief()) restriction = 'wiki.guide.chiefOnly';
    if ((route === '/analytics' || route === '/dashboard') && !this.session.isSystemAdmin() && !this.session.leadsPeople()) {
      restriction = 'wiki.guide.teamOnly';
    }
    return restriction ? { ...section, restriction } : section;
  }));

  protected readonly contents = computed(() => (this.doc()?.sections ?? [])
    .map((s, index) => ({ index, title: s.text, nested: s.type === 'h2', heading: s.type === 'h1' || s.type === 'h2' }))
    .filter(s => s.heading)
    .map((s, i) => ({ ...s, id: 'section-' + (i + 1) })));
  protected readonly anchors = computed(() => new Map(this.contents().map(s => [s.index, s.id])));

  constructor() {
    effect(onCleanup => {
      const slug = this.slug();
      const lang = this.i18n.lang();
      this.attempt();
      this.result.set(null);
      this.manualUrl.set('');
      this.active.set('');
      this.landed = undefined;
      this.expanded.set(false);
      const request = this.articles.read(slug, lang).subscribe(result => this.result.set(result));
      onCleanup(() => request.unsubscribe());
    });
    effect(onCleanup => {
      const doc = this.doc();
      const id = this.fragment();
      if (!doc) return;
      const render = afterNextRender(() => {
        if (id) this.jump(id);
        else this.syncPosition();
      }, { injector: this.injector });
      onCleanup(() => render.destroy());
    });
    const main = this.host.closest('main');
    if (main) {
      merge(fromEvent(main, 'scroll'), fromEvent(window, 'resize'))
        .pipe(auditTime(0, animationFrameScheduler), takeUntilDestroyed())
        .subscribe(() => this.syncPosition());
    }
  }

  protected retry(): void {
    this.attempt.update(n => n + 1);
  }

  protected toggleContents(): void {
    this.expanded.update(open => !open);
    afterNextRender(() => {
      if (this.expanded()) this.reveal(this.active());
      else this.syncPosition();
    }, { injector: this.injector });
  }

  protected select(id: string): void {
    this.expanded.set(false);
    if (id === this.fragment()) afterNextRender(() => this.jump(id), { injector: this.injector });
  }

  private topEdge(): number {
    const main = this.host.closest('main');
    const page = this.host.querySelector('ds-page');
    const head = page ? parseFloat(getComputedStyle(page).getPropertyValue('--page-head')) : 0;
    const toggle = this.host.querySelector<HTMLElement>('.wd__toggle');
    const inset = main ? parseFloat(getComputedStyle(main).paddingTop) : 0;
    return (main?.getBoundingClientRect().top ?? 0) + inset + (head || 0) + (toggle?.offsetHeight ?? 0) + 12;
  }

  private jump(id: string): void {
    if (!this.contents().some(item => item.id === id)) return;
    // The section wrapper uses display: contents. Its heading owns the box and focus.
    const section = this.host.querySelector<HTMLElement>('#' + id + ' > :first-child');
    const main = this.host.closest('main');
    if (!section || !main) return;
    section.focus({ preventScroll: true });
    main.scrollBy({ top: section.getBoundingClientRect().top - this.topEdge(), behavior: 'instant' });
    // At the bottom several headings may share the same final scroll position.
    // Keep the one the reader chose until they move.
    this.landed = { id, top: main.scrollTop };
    this.syncPosition();
  }

  private syncPosition(): void {
    if (!this.doc() || this.expanded()) return;
    const edge = this.topEdge() + 6;
    let current = this.contents()[0]?.id ?? '';
    for (const heading of Array.from(this.host.querySelectorAll<HTMLElement>('.wd__text .wd__section[id] > :first-child'))) {
      if (heading.getBoundingClientRect().top > edge) break;
      current = heading.parentElement!.id;
    }
    const main = this.host.closest('main');
    if (main && main.scrollTop > 0 && main.scrollHeight - main.clientHeight - main.scrollTop < 2) {
      current = this.contents().at(-1)?.id ?? '';
    }
    if (this.landed && main?.scrollTop === this.landed.top) current = this.landed.id;
    else this.landed = undefined;
    if (this.active() === current) return;
    this.active.set(current);
    this.reveal(current);
  }

  private reveal(current: string): void {
    const list = this.host.querySelector<HTMLElement>('#guide-links');
    const link = list?.querySelector<HTMLElement>('a[href$="#' + current + '"]');
    if (link && list?.clientHeight) {
      const delta = link.getBoundingClientRect().top - list.getBoundingClientRect().top;
      if (delta < 0 || delta + link.offsetHeight > list.clientHeight) list.scrollTop += delta - list.clientHeight / 2;
    }
  }

  protected async copyLink(fragment = ''): Promise<void> {
    const slug = this.slug();
    const url = location.origin + '/wiki/' + slug + (fragment ? '#' + fragment : '');
    const ok = await copyText(url);
    if (this.slug() !== slug || !this.host.isConnected) return;
    this.manualUrl.set(ok ? '' : url);
    if (ok) this.toast.success(this.translate.instant('materials.linkCopied'));
    else afterNextRender(() => {
      const field = this.host.querySelector<HTMLInputElement>('.wd__url');
      field?.scrollIntoView({ block: 'center' });
      field?.focus({ preventScroll: true });
      field?.select();
    }, { injector: this.injector });
  }
}
