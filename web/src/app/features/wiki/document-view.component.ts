import { Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { DatePipe } from '@angular/common';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { map } from 'rxjs';

import { DocumentsStore, PortalDocument, docIcon, isEmojiIcon } from '../../state/documents.store';
import { normalizeDocUrl } from '../../state/doc-url';
import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { ApiService } from '../../core/api.service';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { WikiSectionsComponent } from './wiki-sections.component';
import { DocAccessBadgeComponent } from './doc-access-badge.component';
import { DocRead, DocReadsTableComponent } from './doc-reads-table.component';
import { WikiTitleComponent } from './wiki-title.component';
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
    CardComponent, IconComponent, ButtonComponent, BadgeComponent,
    WikiSectionsComponent, WikiTitleComponent, DocAccessBadgeComponent, AccessBlockComponent, WhoSeesComponent,
    DocReadsTableComponent, SegComponent, DocVersionsEditorComponent
  ],
  template: `
    <div class="wd">
      <a class="wd__back" routerLink="/wiki">
        <ds-icon name="arrow_back" [size]="16" />
        <span>{{ 'wiki.backToIndex' | translate }}</span>
      </a>

      @if (doc(); as d) {
        <header class="wd__head">
          <div class="dv__eyebrow">
            <ds-icon [name]="icon(d)" [size]="18" />
            <span class="ds-caption">{{ 'wiki.docs.eyebrow' | translate }}</span>
            @if (d.category) {
              <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + d.category) | translate }}</ds-badge>
            }
            @if (!versions().length && lang(d) !== uiLang()) {
              <ds-badge variant="neutral">{{ 'wiki.docs.langNotice' | translate: { lang: langMark(lang(d)) } }}</ds-badge>
            }
          </div>
          <op-wiki-title [title]="d.title" [path]="'/wiki/doc/' + d.id" />
          @if (versions().length) {
            <ds-seg class="dv__versions" [inline]="true" [manual]="true"
                    [options]="versions()" [value]="d.id"
                    [ariaLabel]="'wiki.versions.switch' | translate"
                    (change)="openVersion($event)" />
          }
          <op-doc-access-badge [doc]="d" [explain]="true" />
          @if (d.projectIds?.length) {
            <div class="dv__projects">
              <ds-icon name="workspaces" [size]="16" />
              <span class="dv__projects-label">{{ 'materials.ofProjects' | translate }}</span>
              @for (p of d.projectIds; track p) {
                <a class="dv__project" [class]="projectMark(p)" [routerLink]="['/projects', p]">{{ projectName(p) }}</a>
              }
            </div>
          }
          @if (d.summary) {
            <p class="wd__summary">{{ d.summary }}</p>
          }
          @if (d.source && d.source.url) {
            <p class="dv__source">
              @if (d.source.fetchedAt) {
                <span>{{ 'wiki.docs.importedFrom' | translate: { provider: providerName(d) } }}
                  · {{ d.source.fetchedAt | date: 'medium' }}</span>
              } @else {
                <span>{{ 'wiki.docs.linkedSource' | translate: { provider: providerName(d) } }}</span>
              }
              <a [href]="d.source.url" target="_blank" rel="noopener">
                <ds-icon name="open_in_new" [size]="14" />
                <span>{{ 'wiki.docs.openSource' | translate }}</span>
              </a>
            </p>
          }
          <div class="dv__share">
            <ds-button variant="ghost" size="sm" (click)="copyLink(d)">
              <ds-icon ds-button-leading name="link" [size]="16" />
              {{ 'materials.copyLink' | translate }}
            </ds-button>
            @if (d.status !== 'link_only' && !d.contentRestricted) {
              <ds-button variant="ghost" size="sm" [loading]="copyingMd()" (click)="copyMarkdown(d)">
                <ds-icon ds-button-leading name="content_copy" [size]="16" />
                {{ 'materials.copyMarkdown' | translate }}
              </ds-button>
            }
            @if (canManage() || canEditDoc(d)) {
              <ds-button variant="ghost" size="sm" [attr.aria-expanded]="accessOpen()" (click)="accessOpen.set(!accessOpen())">
                <ds-icon ds-button-leading name="visibility" [size]="16" />
                {{ 'access.helper.heading' | translate }}
              </ds-button>
            }
            @if (meta() && (canManage() || canEditDoc(d))) {
              <ds-button variant="ghost" size="sm" [attr.aria-expanded]="versionsOpen()" (click)="versionsOpen.set(!versionsOpen())">
                <ds-icon ds-button-leading name="translate" [size]="16" />
                {{ 'wiki.versions.heading' | translate }}
              </ds-button>
            }
            @if (closed(d) && (canManage() || canEditDoc(d))) {
              <ds-button variant="ghost" size="sm" [attr.aria-expanded]="readsOpen()" (click)="toggleReads(d)">
                <ds-icon ds-button-leading name="policy" [size]="16" />
                {{ 'docReads.heading' | translate }}
              </ds-button>
            }
            @if (!canManage() && canEditDoc(d)) {
              <ds-button variant="secondary" size="sm" [routerLink]="writeLink(d)">
                <ds-icon ds-button-leading name="edit" [size]="16" />
                {{ 'common.edit' | translate }}
              </ds-button>
            }
            @if (!canManage() && canDeleteDoc(d)) {
              <ds-button variant="danger" size="sm" [loading]="removing()" [disabled]="removing()" (click)="remove(d)">
                <ds-icon ds-button-leading name="delete" [size]="16" />
                {{ 'common.delete' | translate }}
              </ds-button>
            }
          </div>
          @if (accessOpen() && (canManage() || canEditDoc(d))) {
            <div class="dv__access">
              <ds-access-block [options]="accessOptions" [value]="d.access ?? ''" [readonly]="true" />
              <op-who-sees [source]="audience(d)" />
            </div>
          }
          @if (versionsOpen() && (canManage() || canEditDoc(d))) {
            @if (meta(); as m) {
              <div class="dv__access">
                <op-doc-versions-editor [doc]="m" (closed)="versionsOpen.set(false)" />
              </div>
            }
          }
          @if (readsOpen() && closed(d)) {
            <div class="dv__access">
              @if (reads(); as rows) {
                <op-doc-reads-table [rows]="rows" />
              } @else {
                <p class="wd__loading">{{ 'common.loading' | translate }}</p>
              }
            </div>
          }
          @if (canManage()) {
            <div class="dv__actions">
              <ds-button variant="secondary" size="sm" (click)="edit(d)">
                <ds-icon ds-button-leading name="edit" [size]="16" />
                {{ 'common.edit' | translate }}
              </ds-button>
              @if (d.status !== 'link_only' && d.source) {
                <ds-button variant="secondary" size="sm" [loading]="reverting()" (click)="makeLinkOnly(d)">
                  <ds-icon ds-button-leading name="link" [size]="16" />
                  {{ 'wiki.docs.makeLinkOnly' | translate }}
                </ds-button>
              }
              <ds-button variant="danger" size="sm" [loading]="removing()" [disabled]="removing()" (click)="remove(d)">
                <ds-icon ds-button-leading name="delete" [size]="16" />
                {{ 'common.delete' | translate }}
              </ds-button>
            </div>
          }
        </header>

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
          <op-wiki-sections [sections]="d.sections ?? []" [collapsible]="true" />
        }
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
            <ds-button variant="secondary" size="sm" (click)="fetch(id())">
              {{ 'common.retry' | translate }}
            </ds-button>
          </p>
        </ds-card>
      } @else {
        <!-- Also the first paint, before the effect below has asked for the
             document — "not found" there would be a lie. -->
        <p class="wd__loading">{{ 'common.loading' | translate }}</p>
      }
    </div>
  `,
  styles: [`
    .wd {
      max-width: 760px;
      margin: 0 auto;
      padding: 1.75rem 1.25rem 4rem;
      display: flex;
      flex-direction: column;
      gap: 1.25rem;
    }
    .wd__back {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      align-self: flex-start;
      padding: 0.25rem 0.5rem 0.25rem 0;
      color: var(--text-secondary);
      text-decoration: none;
      font-size: 0.8125rem;
      font-weight: 500;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .wd__back:hover { color: var(--accent); }
    .wd__loading { color: var(--text-muted); margin: 0; }
    .wd__missing {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem;
      color: var(--text-muted);
      margin: 0;
    }
    .wd__head {
      display: flex;
      flex-direction: column;
      gap: 0.375rem;
      padding-bottom: 1rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .wd__summary {
      margin: 0.5rem 0 0;
      color: var(--text-secondary);
      font-size: 0.9375rem;
      line-height: 1.6;
    }
    .dv__eyebrow {
      display: inline-flex;
      align-items: center;
      gap: 0.5rem;
      color: var(--accent);
    }
    .dv__source {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.375rem 0.75rem;
      margin: 0.5rem 0 0;
      color: var(--text-muted);
      font-size: 0.8125rem;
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
      margin-top: 0.25rem;
      color: var(--text-muted);
      font-size: 0.8125rem;
    }
    .dv__project {
      display: inline-flex;
      align-items: center;
      min-height: 24px;
      padding: 0 0.5rem;
      border-radius: var(--radius-pill);
      background: var(--mark-soft, var(--surface-sunken));
      color: var(--text-primary);
      font-family: var(--font-compact);
      font-size: 0.75rem;
      text-decoration: none;
    }
    .dv__project:hover { color: var(--accent); }
    .dv__versions { align-self: flex-start; margin-top: 0.25rem; }
    .dv__access { display: flex; flex-direction: column; gap: 0.75rem; max-width: 40rem; }
    .dv__share {
      display: flex;
      flex-wrap: wrap;
      gap: 0.25rem 0.5rem;
      margin-top: 0.5rem;
    }
    .dv__actions {
      display: flex;
      flex-wrap: wrap;
      gap: 0.5rem;
      margin-top: 0.75rem;
    }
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
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly i18n = inject(TranslationService);
  private readonly projects = inject(ProjectsStore);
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
    this.router.navigate(['/wiki/doc', id]);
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
  protected toggleReads(d: PortalDocument): void {
    const open = !this.readsOpen();
    this.readsOpen.set(open);
    if (!open) return;
    this.reads.set(undefined);
    this.api.get<DocRead[]>(`/documents/${d.id}/reads`).subscribe({
      next: (rows) => this.reads.set(rows),
      error: () => {
        this.readsOpen.set(false);
        this.toast.danger(this.translate.instant('common.error'));
      }
    });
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

  protected copyLink(d: PortalDocument): void {
    const url = `${location.origin}/wiki/doc/${d.id}`;
    this.copy(url, 'materials.linkCopied');
  }

  protected copyMarkdown(d: PortalDocument): void {
    this.copyingMd.set(true);
    this.store.markdown(d.id).subscribe({
      next: (md) => {
        this.copyingMd.set(false);
        this.copy(`# ${d.title}\n\n${md}`, 'materials.markdownCopied');
      },
      error: () => {
        this.copyingMd.set(false);
        this.toast.danger(this.translate.instant('common.error'));
      }
    });
  }

  private copy(text: string, doneKey: string): void {
    copyText(text).then((ok) => ok
      ? this.toast.success(this.translate.instant(doneKey))
      : this.toast.danger(this.translate.instant('common.error')));
  }

  constructor() {
    // The meta list powers in-portal link resolution inside the body —
    // make sure it's there when the reader is opened by direct URL.
    this.store.load().subscribe();
    this.projects.load().subscribe({ error: () => undefined });
    inject(OrgStore).ensureLoaded().subscribe({ error: () => undefined });
    // Another version opens in this same page: what was open was the last one's.
    effect(() => {
      this.id();
      untracked(() => {
        this.accessOpen.set(false);
        this.readsOpen.set(false);
        this.reads.set(undefined);
        this.versionsOpen.set(false);
      });
    });
    effect(() => {
      const id = this.id();
      if (!id || this.store.doc(id) || this.removing()) return;
      this.fetch(id);
    });
  }

  protected fetch(id: string): void {
    if (!id) return;
    this.loadState.set('pending');
    this.store.loadDoc(id).subscribe({
      error: (e) => this.loadState.set(e?.status === 404 ? 'notFound' : 'error')
    });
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

  protected edit(d: PortalDocument): void {
    this.router.navigate(['/wiki/doc', d.id, 'edit']);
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
    this.api.patch<{ document: PortalDocument; warnings: string[] }>(`/documents/${d.id}`, { status: 'link_only' })
      .subscribe({
        next: (res) => {
          this.reverting.set(false);
          this.store.applyUpdated(res.document);
          this.toast.success(this.translate.instant('wiki.docs.madeLinkOnly'));
        },
        error: () => {
          this.reverting.set(false);
          this.toast.danger(this.translate.instant('common.error'));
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
    this.api.delete<void>(`/documents/${d.id}`).subscribe({
      next: () => {
        // `removing` stays set: the page is leaving, and it stops the load
        // effect from re-fetching the id applyDeleted just evicted.
        this.store.applyDeleted(d.id);
        this.toast.success(this.translate.instant('wiki.docs.deleted'));
        this.router.navigate(['/wiki']);
      },
      error: () => {
        this.removing.set(false);
        this.toast.danger(this.translate.instant('common.error'));
      }
    });
  }
}
