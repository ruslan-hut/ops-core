import { Component, ElementRef, Injector, afterNextRender, computed, effect, inject, signal, untracked } from '@angular/core';
import { DatePipe, Location } from '@angular/common';
import { ActivatedRoute, NavigationStart, Params, Router, RouterLink } from '@angular/router';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subscription, filter, map } from 'rxjs';
import { ownFailure } from '../../core/api-error.interceptor';

import { DocumentsStore, PortalDocument, docIcon, isEmojiIcon } from '../../state/documents.store';
import { normalizeDocUrl } from '../../state/doc-url';
import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { ApiService } from '../../core/api.service';

import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { DsMenuAction, MoreMenuComponent } from '../../../ui/primitives/more-menu.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { WikiSectionsComponent } from './wiki-sections.component';
import { DocAccessBadgeComponent } from './doc-access-badge.component';
import { DocRead, DocReadsTableComponent } from './doc-reads-table.component';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { markClass } from '../../../ui/colors';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { docAccessOptions, documentAudience } from '../../shared/access';
import { copyText } from '../../shared/clipboard';
import { langLabel, versionsOf } from '../../shared/doc-langs';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { DocVersionsEditorComponent } from './doc-versions-editor.component';

/**
 * Reader for API-backed company documents (/wiki/doc/:id). Mirrors the
 * static handbook reader's layout; content renders through the shared
 * op-wiki-sections component. Admin/chief get edit + delete actions.
 */
@Component({
  selector: 'op-document-view',
  standalone: true,
  imports: [
    DatePipe, RouterLink, TranslateModule,
    BadgeComponent, CardComponent, IconComponent, ButtonComponent, MoreMenuComponent, PageComponent, ModalComponent,
    WikiSectionsComponent, DocAccessBadgeComponent, AccessBlockComponent, WhoSeesComponent,
    DocReadsTableComponent, SegComponent, DocVersionsEditorComponent
  ],
  template: `
    <ds-page [heading]="doc()?.title ?? ''" [back]="{ label: 'wiki.title' | translate, link: '/wiki', query: catalogQuery }">
      @if (versions().length) {
        <ds-seg ngProjectAs="[ds-page-views]" [inline]="true" [manual]="true"
                [options]="versions()" [value]="id()"
                [ariaLabel]="'wiki.versions.switch' | translate"
                (change)="openVersion($event)" />
      }
      @if (doc(); as d) {
        <div ngProjectAs="[ds-page-actions]" class="dv__actions">
          @if (canManage() || canEditDoc(d)) {
            <ds-button variant="secondary" size="toolbar" [ariaLabel]="'common.edit' | translate" (click)="edit(d)">
              <ds-icon ds-button-leading name="edit" [size]="18" />
              <span class="ds-label-wide">{{ 'common.edit' | translate }}</span>
            </ds-button>
          }
          <ds-more-menu [actions]="moreActions()" [busy]="copyingMd() || reverting() || removing()"(pick)="runMore($event, d)" />
        </div>
      }

      @if (store.error()) {
        <div class="wd__missing" role="alert">
          {{ 'wiki.reader.versionsFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="loadVersions()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (doc(); as d) {
        <div class="ds-record ds-record--reading">
        <div class="ds-record__main">
        @if (readsOpen() && closed(d)) {
          <ds-card padding="md">
            <div class="dv__panel-head">
              <h2 id="dv-reads" class="ds-h3 dv__panel-title" tabindex="-1">{{ 'docReads.heading' | translate }}</h2>
              <ds-button variant="ghost" size="toolbar" [ariaLabel]="'common.close' | translate" [title]="'common.close' | translate"
                         (click)="closeReads()">
                <ds-icon name="close" [size]="18" />
              </ds-button>
            </div>
            @let rows = reads();
            @if (readsFailed()) {
              <div class="wd__missing" role="alert">
                {{ 'wiki.reader.readsFailed' | translate }}
                <ds-button variant="secondary" size="sm" (click)="showReads(d)">{{ 'common.retry' | translate }}</ds-button>
              </div>
            } @else if (rows) {
              <op-doc-reads-table [rows]="rows" />
            } @else {
              <p class="wd__loading" role="status">{{ 'common.loading' | translate }}</p>
            }
          </ds-card>
        }
        <div class="dv__text">
        @if (closed(d) || (!versions().length && lang(d) !== uiLang())) {
          <div class="dv__notice">
            <op-doc-access-badge [doc]="d" [explain]="true" />
            @if (!versions().length && lang(d) !== uiLang()) {
              <ds-badge variant="neutral">{{ 'wiki.docs.langNotice' | translate: { lang: langMark(lang(d)) } }}</ds-badge>
            }
          </div>
        }
        @if (meta()?.translationStaleSince; as since) {
          <div class="dv__stale" role="note">
            <ds-icon name="update" [size]="20" />
            <p>{{ 'wiki.versions.stale' | translate: { date: (since | date: 'dd.MM.yyyy') } }}</p>
            @if (canManage() || canEditDoc(d)) {
              <ds-button variant="secondary" size="sm" [loading]="confirming()" [disabled]="confirming()"
                         (click)="confirmTranslation(d)">{{ 'wiki.versions.confirm' | translate }}</ds-button>
            }
          </div>
        }
        @if (d.summary) {
          <p class="wd__summary">{{ d.summary }}</p>
        }

        @if (d.contentRestricted) {
          <ds-card padding="md">
            <div class="dv__linkonly" role="note">
              <ds-icon name="lock" [size]="32" />
              <p class="dv__restricted-title">{{ 'wiki.docs.contentRestricted.title' | translate }}
                ({{ ('wiki.docs.contentRestricted.to.' + restrictedTo(d)) | translate }})</p>
              <p>{{ 'wiki.docs.contentRestricted.note' | translate }}</p>
            </div>
          </ds-card>
        } @else if (d.status === 'link_only' && d.source && d.source.url) {
          <ds-card padding="md">
            <div class="dv__linkonly">
              <ds-icon name="link" [size]="32" />
              <p>{{ 'wiki.docs.linkOnlyNote' | translate }}</p>
              <a class="dv__linkonly-open" [href]="d.source.url" target="_blank" rel="noopener">
                <ds-icon name="open_in_new" [size]="16" />
                <span>{{ 'wiki.docs.openSource' | translate }}</span>
              </a>
            </div>
          </ds-card>
        } @else {
          <op-wiki-sections [sections]="d.sections ?? []" [collapsible]="true"
                            [initialGroups]="readingGroups.get(d.id) ?? 'all'"
                            (groupsChanged)="readingGroups.set(d.id, $event)" />
        }
        </div>
        </div>

        <aside class="ds-record__side" [attr.aria-label]="'wiki.reader.properties' | translate">
          <ds-card padding="md">
            <dl class="ds-props">
              <dt>{{ 'wiki.docs.props.type' | translate }}</dt>
              <dd class="dv__type">
                <ds-icon [name]="icon(d)" [size]="16" />
                {{ (d.category ? 'wiki.docs.categories.' + d.category : 'wiki.docs.eyebrow') | translate }}
              </dd>
              @if (d.projectIds?.length) {
                <dt>{{ 'projects.title' | translate }}</dt>
                <dd class="dv__projects">
                  @for (p of d.projectIds; track p) {
                    <a class="dv__project" [class]="projectMark(p)" [routerLink]="['/projects', p]">{{ projectName(p) }}</a>
                  }
                </dd>
              }
              @if (d.source && d.source.url) {
                <dt>{{ 'wiki.docs.props.source' | translate }}</dt>
                <dd class="dv__source">
                  <a [href]="d.source.url" target="_blank" rel="noopener" [title]="'wiki.docs.openSource' | translate">
                    <span>{{ providerName(d) }}</span><ds-icon name="open_in_new" [size]="14" />
                  </a>
                  @if (d.source.fetchedAt) {
                    <span class="ds-tabular">{{ d.source.fetchedAt | date: 'medium' }}</span>
                  }
                </dd>
              }
            </dl>
          </ds-card>
          @if (canManage() || canEditDoc(d)) {
            <ds-card padding="md">
              <button type="button" class="dv__fold" [attr.aria-expanded]="accessOpen()" (click)="accessOpen.set(!accessOpen())">
                <ds-icon name="visibility" [size]="18" /><span>{{ 'access.helper.heading' | translate }}</span>
                <ds-icon [name]="accessOpen() ? 'expand_less' : 'expand_more'" [size]="18" />
              </button>
              @if (accessOpen()) {
                <div class="dv__access">
                  <ds-access-block [options]="accessOptions" [value]="d.access ?? ''" [readonly]="true" />
                  <op-who-sees [source]="audience(d)" />
                </div>
              }
              @if (meta(); as m) {
                <button type="button" class="dv__fold" [attr.aria-expanded]="versionsOpen()" (click)="versionsOpen.set(!versionsOpen())">
                  <ds-icon name="translate" [size]="18" /><span>{{ 'wiki.versions.heading' | translate }}</span>
                  <ds-icon [name]="versionsOpen() ? 'expand_less' : 'expand_more'" [size]="18" />
                </button>
                @if (versionsOpen()) {
                  <div class="dv__access">
                    <op-doc-versions-editor [doc]="m" (closed)="versionsOpen.set(false)" />
                  </div>
                }
              }
            </ds-card>
          }
        </aside>
        </div>
      } @else if (loadState() === 'notFound') {
        <ds-card padding="md">
          <p class="wd__missing">
            <ds-icon name="search_off" [size]="20" />
            {{ 'wiki.errors.not_found' | translate }}
          </p>
        </ds-card>
      } @else if (loadState() === 'error') {
        <ds-card padding="md">
          <p class="wd__missing" role="alert">
            <ds-icon name="error" [size]="20" />
            {{ 'wiki.errors.load_failed' | translate }}
            <ds-button variant="secondary" size="sm" (click)="retryLoad()">
              {{ 'common.retry' | translate }}
            </ds-button>
          </p>
        </ds-card>
      } @else {
        <!-- Also the first paint, before the effect below has asked for the
             document — "not found" there would be a lie. -->
        <p class="wd__loading">{{ 'common.loading' | translate }}</p>
      }
      @if (manualCopy(); as text) {
        <ds-modal [open]="true" [ariaLabel]="'wiki.reader.manual' | translate" (closed)="manualCopy.set('')">
          <div class="ds-modal__body">
            <label>{{ 'wiki.reader.manual' | translate }}
              <textarea #source class="dv__copy" readonly [value]="text" (focus)="source.select()"></textarea>
            </label>
          </div>
          <div class="ds-modal__footer">
            <ds-button (click)="manualCopy.set('')">{{ 'common.close' | translate }}</ds-button>
          </div>
        </ds-modal>
      }
    </ds-page>
  `,
  styles: [`
    ds-page { --page-title-wrap: balance; }
    .dv__copy { display: block; width: 100%; min-height: 7rem; margin-top: 0.75rem; background: var(--surface-sunken); color: var(--text-primary); }
    @media (max-width: 767.98px) {
      ds-seg { --seg-height: 40px; --seg-min-width: 40px; }
      .ds-record__main .dv__text { gap: 0.75rem; }
    }
    /* A readable line; the page itself keeps the full width. */
    .dv__text { display: flex; flex-direction: column; gap: 1.25rem; max-width: 48rem; min-width: 0; }
    .wd__loading { color: var(--text-muted); margin: 0; }
    .wd__missing {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem;
      color: var(--text-muted);
      margin: 0;
    }
    .wd__summary {
      margin: 0;
      color: var(--text-secondary);
      font-size: 0.9375rem;
      line-height: 1.6;
    }
    .dv__panel-head { display: flex; align-items: center; gap: 0.5rem; margin-bottom: 0.5rem; }
    .dv__panel-title { flex: 1; margin: 0; }
    .dv__panel-title:focus { outline: none; }
    .dv__notice { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem 0.75rem; }
    .dv__stale {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem;
      padding: 0.625rem 0.875rem; border-radius: var(--radius-md);
      background: var(--status-review-bg); color: var(--status-review-fg);
    }
    .dv__stale p { flex: 1 1 14rem; margin: 0; font-size: 0.875rem; line-height: 1.45; }
    .dv__type { display: flex; align-items: center; gap: 0.375rem; }
    .dv__source {
      display: flex;
      flex-direction: column;
      gap: 0.125rem;
    }
    .dv__source a {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      color: var(--accent);
      text-decoration: none;
      font-weight: 500;
    }
    .dv__source a:hover { text-decoration: underline; }
    .dv__projects {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.375rem;
    }
    .dv__project {
      display: inline-flex;
      align-items: center;
      min-height: 24px;
      padding: 0.25rem 0.5rem;
      border-radius: var(--radius-sm);
      line-height: 1.3;
      background: var(--mark-soft, var(--surface-sunken));
      color: var(--text-primary);
      font-family: var(--font-compact);
      font-size: 0.75rem;
      text-decoration: none;
    }
    .dv__project:hover { color: var(--accent); }
    .dv__access { display: flex; flex-direction: column; gap: 0.75rem; padding: 0.5rem 0 0.75rem; }
    .dv__fold {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      width: 100%;
      min-height: 40px;
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--text-primary);
      font: inherit;
      font-size: 0.875rem;
      font-weight: 500;
      text-align: left;
      cursor: pointer;
    }
    .dv__fold > span { flex: 1; }
    .dv__fold:hover { color: var(--accent); }
    .dv__fold:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: var(--radius-sm); }
    .dv__actions { display: flex; gap: 0.375rem; }
    .dv__linkonly {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 0.625rem;
      padding: 1.5rem 1rem;
      text-align: center;
      color: var(--text-secondary);
    }
    .dv__linkonly p { margin: 0; font-size: 0.9375rem; }
    .dv__restricted-title { color: var(--text-primary); font-weight: 600; }
    .dv__linkonly-open {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      color: var(--accent);
      font-weight: 600;
      text-decoration: none;
    }
    .dv__linkonly-open:hover { text-decoration: underline; }
  `]
})
export class DocumentViewComponent {
  protected readonly store = inject(DocumentsStore);
  protected readonly perms = inject(PermissionService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly catalogQuery: Params | undefined =
    this.router.getCurrentNavigation()?.extras.state?.['wikiQuery'] ??
    (inject(Location).getState() as { wikiQuery?: Params } | null)?.wikiQuery;
  protected readonly readingGroups = new Map<string, ReadonlySet<number>>();
  private readonly positions = new Map<string, number>();
  private restoredId = '';
  private readonly retry = signal(0);
  private readsRequest?: Subscription;
  private copyRequest?: Subscription;
  private copyGeneration = 0;
  private copyToast?: number;
  protected readonly manualCopy = signal('');
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly i18n = inject(TranslationService);
  private readonly projects = inject(ProjectsStore);
  private readonly injector = inject(Injector);
  /** Bumps once a language's dictionary is in. */
  private readonly langTick = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)),
    { initialValue: this.translate.currentLang });

  protected readonly id = toSignal(
    this.route.paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' }
  );

  /** Only meaningful while `doc()` is empty: a 404 reads "not found", any
   *  other failure reads as an error with retry. */
  protected readonly loadState = signal<'pending' | 'notFound' | 'error'>('pending');
  protected readonly removing = signal(false);
  protected readonly reverting = signal(false);

  protected readonly doc = computed<PortalDocument | undefined>(() => {
    const id = this.id();
    return id ? this.store.doc(id) : undefined;
  });

  protected readonly uiLang = computed(() => this.i18n.lang());

  /** The document as the list has it: only the list says which language
   *  versions the reader has. */
  protected readonly meta = computed(() => this.store.byId().get(this.id()));
  /** The switch between language versions; empty when there is one. A version
   *  closed to the reader is not in it: the server does not mention it. */
  protected readonly versions = computed<DsSegOption[]>(() => {
    this.langTick();
    const m = this.meta();
    return m ? versionsOf(m, this.store.byId()).map((v) => ({
      value: v.id, label: langLabel(v.lang), ariaLabel: this.translate.instant(`docLangs.${v.lang}`),
    })) : [];
  });
  protected readonly versionsOpen = signal(false);
  protected readonly langMark = langLabel;
  /** Linking sets a document's language without touching the document. */
  protected lang(d: PortalDocument): string {
    return this.meta()?.lang ?? d.lang;
  }

  protected openVersion(id: string): void {
    this.router.navigate(['/wiki/doc', id], { state: { wikiQuery: this.catalogQuery } });
  }

  protected readonly confirming = signal(false);
  protected confirmTranslation(d: PortalDocument): void {
    if (this.confirming()) return;
    this.confirming.set(true);
    this.store.confirmTranslation(d.id, ownFailure()).subscribe({
      next: () => {
        this.confirming.set(false);
        this.toast.success(this.translate.instant('wiki.versions.confirmed'));
      },
      error: (e) => {
        this.confirming.set(false);
        // Someone else has dealt with it: the list shows how it stands.
        if (e?.error?.code === 'not_stale') this.store.reload();
        else this.toast.danger(this.translate.instant('wiki.reader.confirmFailed'));
      },
    });
  }

  protected readonly canManage = computed(() => this.perms.isSystemAdmin());
  protected readonly copyingMd = signal(false);

  private readonly project = (id: string) => this.projects.byId(id);

  /** Whether the "who sees" panel is open (for those who edit the document). */
  protected readonly accessOpen = signal(false);
  protected readonly accessOptions = docAccessOptions(true);
  /** The read journal of a closed document, for whoever edits it: loaded on
   *  first open; undefined while loading. */
  protected readonly readsOpen = signal(false);
  protected readonly readsFailed = signal(false);
  protected readonly reads = signal<DocRead[] | undefined>(undefined);
  /** Not open to the whole company: its reads are journaled. */
  protected closed(d: PortalDocument): boolean {
    return !!d.section || !!d.access;
  }
  /** Who the content is for, as an i18n suffix of wiki.docs.contentRestricted.to. */
  protected restrictedTo(d: PortalDocument): string {
    if (d.section) return 'section';
    return d.access || 'section';
  }
  /** Opens the journal above the text and goes to it: the menu is in reach
   *  from anywhere down the document. */
  protected showReads(d: PortalDocument): void {
    this.closeReads();
    this.readsOpen.set(true);
    afterNextRender(() => document.getElementById('dv-reads')?.focus(), { injector: this.injector });
    this.readsRequest = this.api.get<DocRead[]>(`/documents/${d.id}/reads`, undefined, ownFailure()).subscribe({
      next: rows => this.reads.set(rows),
      error: () => this.readsFailed.set(true),
    });
  }

  protected closeReads(): void {
    this.readsRequest?.unsubscribe();
    this.readsOpen.set(false);
    this.readsFailed.set(false);
    this.reads.set(undefined);
  }

  protected audience(d: PortalDocument): string {
    return documentAudience(d.id, d.updatedAt);
  }

  /** A project's material: its editors and the managers of its unit; any
   *  other document: its author. Mirrors the PATCH gate. */
  protected canEditDoc(d: PortalDocument): boolean {
    return this.perms.canEditDocument(d, this.project);
  }

  protected canDeleteDoc(d: PortalDocument): boolean {
    return this.perms.canDeleteDocument(d, this.project);
  }

  /** The Markdown editor: a project material's, or a wiki document's. */
  protected writeLink(d: PortalDocument): string[] {
    return d.projectIds?.length ? ['/projects/materials', d.id, 'edit'] : ['/wiki/doc', d.id, 'write'];
  }

  protected projectName(id: string): string {
    return this.projects.byId(id)?.name ?? this.translate.instant('materials.unknownProject');
  }

  protected projectMark(id: string): string {
    return markClass(this.projects.byId(id)?.color);
  }

  private cancelCopy(): void {
    this.copyGeneration++;
    if (this.copyToast !== undefined) this.toast.dismiss(this.copyToast);
    this.copyToast = undefined;
    this.copyRequest?.unsubscribe();
    this.copyingMd.set(false);
    this.manualCopy.set('');
  }

  protected copyLink(d: PortalDocument): void {
    this.cancelCopy();
    this.copy(`${location.origin}/wiki/doc/${d.id}`, this.translate.instant('materials.linkCopied'));
  }

  protected copyMarkdown(d: PortalDocument): void {
    this.cancelCopy();
    this.copyingMd.set(true);
    const done = this.translate.instant('wiki.reader.copied', { title: d.title, lang: langLabel(this.lang(d)) });
    this.copyRequest = this.store.markdown(d.id, ownFailure()).subscribe({
      next: md => {
        this.copyingMd.set(false);
        this.copy(`# ${d.title}\n\n${md}`, done);
      },
      error: () => {
        this.copyingMd.set(false);
        this.copyToast = this.toast.danger(this.translate.instant('wiki.reader.markdownFailed'));
      }
    });
  }

  private copy(text: string, done: string): void {
    const generation = this.copyGeneration;
    copyText(text).then(ok => {
      if (generation !== this.copyGeneration) return;
      if (ok) this.copyToast = this.toast.success(done);
      else this.manualCopy.set(text);
    });
  }

  protected loadVersions(force = true): void {
    this.store.load(force, ownFailure()).subscribe({ error: () => undefined });
  }

  constructor() {
    // The meta list powers in-portal link resolution inside the body —
    // make sure it's there when the reader is opened by direct URL.
    this.loadVersions(false);
    this.projects.load().subscribe({ error: () => undefined });
    inject(OrgStore).ensureLoaded().subscribe({ error: () => undefined });
    // NavigationEnd resets the shell's scroll. Record the old position first.
    this.router.events.pipe(filter(e => e instanceof NavigationStart), takeUntilDestroyed()).subscribe(() => {
      const main = this.host.nativeElement.closest('main');
      if (main && this.doc()) this.positions.set(this.id(), main.scrollTop);
    });
    // Another version opens in this same page: what was open was the last one's.
    effect(() => {
      this.id();
      untracked(() => {
        this.restoredId = '';
        this.accessOpen.set(false);
        this.closeReads();
        this.cancelCopy();
        this.versionsOpen.set(false);
      });
    });
    effect((onCleanup) => {
      const id = this.id();
      if (!id || this.removing()) return;
      if (!this.doc()) {
        this.retry();
        this.loadState.set('pending');
        const request = this.store.loadDoc(id, ownFailure()).subscribe({
          error: e => this.loadState.set(e?.status === 404 ? 'notFound' : 'error'),
        });
        onCleanup(() => request.unsubscribe());
        return;
      }
      if (this.restoredId === id) return;
      this.restoredId = id;
      const top = this.positions.get(id);
      if (top !== undefined) {
        afterNextRender(() => {
          if (this.id() === id) this.host.nativeElement.closest('main')?.scrollTo({ top, behavior: 'instant' });
        }, { injector: this.injector });
      }
    });
  }

  ngOnDestroy(): void {
    this.closeReads();
    this.cancelCopy();
  }

  protected retryLoad(): void {
    this.retry.update(value => value + 1);
  }

  /** Material Symbol for the header. A Notion emoji icon is replaced by the
   *  provider default — the UI renders no emoji. */
  protected icon(d: PortalDocument): string {
    return isEmojiIcon(d.icon) ? docIcon({ ...d, icon: undefined }) : docIcon(d);
  }

  protected providerName(d: PortalDocument): string {
    // Recompute from the URL — stored provider may predate a normalizer
    // upgrade (e.g. app.notion.com links registered as "other").
    const p = d.source ? (normalizeDocUrl(d.source.url)?.provider ?? d.source.provider) : 'other';
    return this.translate.instant(`wiki.docs.providers.${p}`);
  }

  /** An admin edits the sections, an author writes the text. */
  protected edit(d: PortalDocument): void {
    this.router.navigate(this.canManage() ? ['/wiki/doc', d.id, 'edit'] : this.writeLink(d));
  }

  protected readonly moreActions = computed<DsMenuAction[]>(() => {
    this.langTick();
    const d = this.doc();
    if (!d) return [];
    const t = (k: string) => this.translate.instant(k);
    const out: DsMenuAction[] = [{ key: 'link', icon: 'link', label: t('materials.copyLink') }];
    if (d.status !== 'link_only' && !d.contentRestricted) {
      out.push({ key: 'markdown', icon: 'content_copy', label: t('materials.copyMarkdown'), disabled: this.copyingMd() });
    }
    if (this.closed(d) && (this.canManage() || this.canEditDoc(d))) {
      out.push({ key: 'reads', icon: 'policy', label: t('docReads.heading') });
    }
    if (this.canManage() && d.status !== 'link_only' && d.source) {
      out.push({ key: 'linkOnly', icon: 'link_off', label: t('wiki.docs.makeLinkOnly'), disabled: this.reverting() });
    }
    if (this.canManage() || this.canDeleteDoc(d)) {
      out.push({ key: 'delete', icon: 'delete', label: t('common.delete'), danger: true, disabled: this.removing() });
    }
    return out;
  });

  protected runMore(key: string, d: PortalDocument): void {
    switch (key) {
      case 'link': this.copyLink(d); break;
      case 'markdown': this.copyMarkdown(d); break;
      case 'reads': this.showReads(d); break;
      case 'linkOnly': void this.makeLinkOnly(d); break;
      case 'delete': void this.remove(d); break;
    }
  }

  /** Reverts an imported/manual document to a pure external-link entry.
   *  Content stays stored — flipping the status back restores it. */
  protected async makeLinkOnly(d: PortalDocument): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('wiki.docs.makeLinkOnlyConfirm', { title: d.title }),
      confirmLabel: this.translate.instant('wiki.docs.makeLinkOnly'),
      danger: true,
    });
    if (!ok) return;
    this.reverting.set(true);
    this.api.patch<{ document: PortalDocument; warnings: string[] }>(`/documents/${d.id}`, { status: 'link_only' }, ownFailure())
      .subscribe({
        next: (res) => {
          this.reverting.set(false);
          this.store.applyUpdated(res.document);
          this.toast.success(this.translate.instant('wiki.docs.madeLinkOnly'));
        },
        error: () => {
          this.reverting.set(false);
          this.toast.danger(this.translate.instant('wiki.reader.linkOnlyFailed'));
        }
      });
  }

  protected async remove(d: PortalDocument): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('wiki.docs.deleteConfirm', { title: d.title }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok || this.removing()) return;
    this.removing.set(true);
    this.api.delete<void>(`/documents/${d.id}`, ownFailure()).subscribe({
      next: () => {
        // `removing` stays set: the page is leaving, and it stops the load
        // effect from re-fetching the id applyDeleted just evicted.
        this.store.applyDeleted(d.id);
        this.toast.success(this.translate.instant('wiki.docs.deleted'));
        this.router.navigate(['/wiki']);
      },
      error: () => {
        this.removing.set(false);
        this.toast.danger(this.translate.instant('wiki.reader.deleteFailed'));
      }
    });
  }
}
