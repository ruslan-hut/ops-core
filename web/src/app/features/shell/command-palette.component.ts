import {
  ChangeDetectionStrategy, Component, HostListener, ViewChild, ElementRef,
  computed, inject, signal,
} from '@angular/core';

import { CdkTrapFocus } from '@angular/cdk/a11y';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { catchError, map, of, switchMap, timer } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { TaskStatus } from '../../shared/models';
import { shortTaskRef, taskRefFromQuery } from '../../shared/task-ref';
import { SessionStore } from '../../state/session.store';
import { ADMIN_PAGES, visibleNav } from '../../core/nav.model';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import { SectionsStore } from '../../state/sections.store';
import { TasksStore } from '../../state/tasks.store';
import { ProjectsStore } from '../../state/projects.store';
import { ViewsStore } from '../../state/views.store';
import { QuickCreateService } from '../../core/quick-create.service';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { KbdComponent } from '../../../ui/primitives/kbd.component';
import { dialogOpen, isTopLayer } from '../../../ui/overlay';

/** Typing pause before the server is asked for a task number. */
const RESOLVE_DELAY_MS = 200;

interface TaskHit {
  id: string;
  title: string;
  status: TaskStatus;
}

type PaletteGroup = 'ref' | 'action' | 'nav' | 'task' | 'project';
interface PaletteItem {
  id: string;
  group: PaletteGroup;
  label: string;
  sublabel?: string;
  icon: string;
  /** Keyboard shortcut taught on the row (Linear-style discovery). */
  shortcut?: string;
  run: () => void;
}

/**
 * Global command palette (Cmd/Ctrl+K). One mount at the shell level.
 * Fuzzy-jumps to any screen, opens any task/project, or fires the
 * "new task" action — so the user never has to remember which of the
 * 17 screens a thing lives on. Linear's core interaction, ported.
 *
 * Keyboard: Cmd/Ctrl+K toggles, ↑/↓ move, Enter runs, Esc closes.
 */
@Component({
  selector: 'op-command-palette',
  standalone: true,
  imports: [CdkTrapFocus, FormsModule, TranslateModule, IconComponent, KbdComponent],
  template: `
    @if (open()) {
      <div class="cmdk__scrim" (click)="close()"></div>
      <!-- Focus is trapped here and handed back to whatever opened the
           palette when it closes. Options are tabindex=-1: the caret stays
           in the input and the active row is announced through
           aria-activedescendant, which is how a combobox is meant to work. -->
      <div #panel class="cmdk" role="dialog" aria-modal="true"
           cdkTrapFocus [cdkTrapFocusAutoCapture]="true"
           [attr.aria-label]="'cmdk.placeholder' | translate">
        <div class="cmdk__search">
          <ds-icon name="search" [size]="20" class="cmdk__search-icon" />
          <input #searchInput type="text" class="cmdk__input"
                 role="combobox"
                 aria-expanded="true"
                 aria-autocomplete="list"
                 aria-controls="cmdk-results"
                 [attr.aria-activedescendant]="results()[active()] ? optionId(active()) : null"
                 [(ngModel)]="query"
                 (ngModelChange)="onQuery()"
                 (keydown)="onKey($event)"
                 [placeholder]="'cmdk.placeholder' | translate"
                 autocomplete="off" spellcheck="false" />
          <kbd class="cmdk__hint">Esc</kbd>
        </div>

        <div #list id="cmdk-results" class="cmdk__results" role="listbox"
             [attr.aria-label]="'cmdk.placeholder' | translate">
          @if (results().length === 0) {
            <div class="cmdk__empty">{{ (resolving() ? 'common.loading' : 'cmdk.empty') | translate }}</div>
          } @else {
            @for (item of results(); track item.id; let i = $index) {
              @if (i === 0 || results()[i - 1].group !== item.group) {
                <div class="cmdk__group" role="presentation">{{ ('cmdk.sections.' + item.group) | translate }}</div>
              }
              <button type="button"
                      class="cmdk__item"
                      role="option"
                      tabindex="-1"
                      [id]="optionId(i)"
                      [attr.aria-selected]="i === active()"
                      [class.cmdk__item--active]="i === active()"
                      (mouseenter)="active.set(i)"
                      (click)="exec(item)">
                <ds-icon [name]="item.icon" [size]="18" class="cmdk__item-icon" />
                <span class="cmdk__item-label">{{ item.label }}</span>
                @if (item.sublabel) {
                  <span class="cmdk__item-sub">{{ item.sublabel }}</span>
                }
                @if (item.shortcut) {
                  <ds-kbd>{{ item.shortcut }}</ds-kbd>
                }
              </button>
            }
          }
        </div>
      </div>
    }
  `,
  styles: [`
    .cmdk__scrim {
      position: fixed; inset: 0;
      background: var(--overlay-scrim);
      z-index: var(--z-palette);
      animation: cmdk-fade var(--motion-fast) var(--motion-ease);
    }
    .cmdk {
      position: fixed;
      top: 12vh; left: 50%;
      transform: translateX(-50%);
      width: min(92vw, 560px);
      max-height: 64vh;
      display: flex;
      flex-direction: column;
      background: var(--surface-overlay);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-2);
      z-index: calc(var(--z-palette) + 1);
      overflow: hidden;
      animation: cmdk-in var(--motion-base) var(--motion-ease);
    }
    @keyframes cmdk-fade { from { opacity: 0; } to { opacity: 1; } }
    @keyframes cmdk-in {
      from { opacity: 0; transform: translate(-50%, -8px); }
      to   { opacity: 1; transform: translate(-50%, 0); }
    }
    .cmdk__search {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      padding: 0.875rem 1rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .cmdk__search-icon { color: var(--text-muted); flex-shrink: 0; }
    .cmdk__input {
      flex: 1;
      min-width: 0;
      background: transparent;
      border: none;
      outline: none;
      color: var(--text-primary);
      font: inherit;
      font-size: 1rem;
    }
    .cmdk__input::placeholder { color: var(--text-muted); }
    .cmdk__hint {
      flex-shrink: 0;
      font-size: 0.6875rem;
      font-family: var(--font-compact);
      color: var(--text-muted);
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      padding: 0.0625rem 0.375rem;
    }
    .cmdk__results { overflow-y: auto; padding: 0.375rem; }
    .cmdk__empty {
      padding: 1.5rem 1rem;
      text-align: center;
      color: var(--text-muted);
      font-size: 0.875rem;
    }
    .cmdk__group {
      padding: 0.5rem 0.625rem 0.25rem;
      font-size: 0.6875rem;
      font-weight: 600;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: var(--text-muted);
    }
    .cmdk__item {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-md);
      cursor: pointer;
      text-align: left;
      color: var(--text-secondary);
    }
    .cmdk__item--active { background: var(--accent-soft); color: var(--accent); }
    .cmdk__item-icon { flex-shrink: 0; }
    .cmdk__item-label {
      flex: 1; min-width: 0;
      font-size: 0.875rem; font-weight: 500;
      color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .cmdk__item--active .cmdk__item-label { color: var(--accent); }
    .cmdk__item-sub {
      flex-shrink: 0;
      font-size: 0.75rem;
      color: var(--text-muted);
      max-width: 40%;
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommandPaletteComponent {
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly session = inject(SessionStore);
  private readonly paymentRequests = inject(PaymentRequestsStore);
  private readonly sectionsStore = inject(SectionsStore);
  private readonly tasks = inject(TasksStore);
  private readonly projects = inject(ProjectsStore);
  private readonly views = inject(ViewsStore);
  private readonly translate = inject(TranslateService);
  private readonly quickCreate = inject(QuickCreateService);

  @ViewChild('searchInput') private searchInput?: ElementRef<HTMLInputElement>;
  @ViewChild('panel') private panel?: ElementRef<HTMLElement>;
  @ViewChild('list') private list?: ElementRef<HTMLElement>;

  protected readonly open = signal(false);
  protected query = '';
  private readonly queryS = signal('');
  protected readonly active = signal(0);

  /** The task number the query names; '' when none, or the palette is closed. */
  private readonly ref = computed(() => (this.open() ? taskRefFromQuery(this.queryS()) : ''));
  /** The server's last answer, with the number it answers. */
  private readonly resolved = signal<{ ref: string; tasks: TaskHit[] }>({ ref: '', tasks: [] });
  protected readonly resolving = computed(() => this.ref() !== '' && this.resolved().ref !== this.ref());

  constructor() {
    // The delay sits inside switchMap so that the next number, or closing,
    // cancels the request in flight at once.
    toObservable(this.ref).pipe(
      switchMap((ref) => !ref
        ? of({ ref, tasks: [] })
        : timer(RESOLVE_DELAY_MS).pipe(
          switchMap(() => this.api.get<{ tasks: TaskHit[] }>(`/tasks/resolve/${encodeURIComponent(ref)}`)),
          map((res) => ({ ref, tasks: res.tasks })),
          catchError(() => of({ ref, tasks: [] })),
        )),
      takeUntilDestroyed(),
    ).subscribe((answer) => this.showResolved(answer));
  }

  /** The answer's rows land on top, so a row picked with the arrows meanwhile
   *  stays selected by id, not by position; otherwise the first row is. */
  private showResolved(answer: { ref: string; tasks: TaskHit[] }): void {
    const picked = this.active() > 0 ? this.results()[this.active()]?.id : undefined;
    this.resolved.set(answer);
    this.active.set(Math.max(this.results().findIndex((r) => r.id === picked), 0));
  }

  // Global open/close shortcut. Cmd+K (mac) / Ctrl+K. Esc closes.
  // Opening is refused while another dialog is up — the palette would land
  // under a modal, or on top of a half-filled quick-create — and Esc is
  // honoured only when the palette is the top layer.
  @HostListener('document:keydown', ['$event'])
  onGlobalKey(e: KeyboardEvent): void {
    if ((e.metaKey || e.ctrlKey) && (e.key === 'k' || e.key === 'K')) {
      if (!this.open() && dialogOpen()) return;
      e.preventDefault();
      this.toggle();
      return;
    }
    if (e.key === 'Escape' && this.open()) {
      const panel = this.panel?.nativeElement;
      if (panel && !isTopLayer(panel)) return;
      this.close();
    }
  }

  protected optionId(i: number): string { return 'cmdk-opt-' + i; }

  /** Public entry for the sidebar / topbar trigger buttons. */
  show(): void {
    this.openPalette();
  }

  private toggle(): void {
    this.open() ? this.close() : this.openPalette();
  }

  private openPalette(): void {
    this.query = '';
    this.queryS.set('');
    this.active.set(0);
    this.open.set(true);
    // Warm the data so search has tasks/projects even if the user
    // hasn't visited those screens yet this session.
    if (this.tasks.tasks().length === 0) this.tasks.load().subscribe({ error: () => {} });
    if (this.projects.projects().length === 0) this.projects.load().subscribe({ error: () => {} });
    // Focus the input after the view renders.
    setTimeout(() => this.searchInput?.nativeElement.focus(), 0);
  }

  protected close(): void {
    this.open.set(false);
  }

  protected onQuery(): void {
    this.queryS.set(this.query);
    this.active.set(0);
  }

  protected onKey(e: KeyboardEvent): void {
    const items = this.results();
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      this.active.set(Math.min(this.active() + 1, items.length - 1));
      this.scrollActiveIntoView();
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      this.active.set(Math.max(this.active() - 1, 0));
      this.scrollActiveIntoView();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      const item = items[this.active()];
      if (item) this.exec(item);
    }
  }

  /** Keeps the keyboard-selected row visible once the list overflows. The
   *  rows are already in the DOM — only their active class is pending — so
   *  there is nothing to wait for. */
  private scrollActiveIntoView(): void {
    const row = this.list?.nativeElement.querySelector('#' + this.optionId(this.active()));
    row?.scrollIntoView({ block: 'nearest' });
  }

  protected exec(item: PaletteItem): void {
    this.close();
    item.run();
  }

  /** Navigable destinations — the shared nav model, so the palette can jump
   *  anywhere the sidebar offers and nowhere it doesn't. It used to keep its
   *  own copy, which had quietly lost the gates on playbooks, templates,
   *  recurring and responsibility. */
  private navTargets(): { path: string; key: string; icon: string }[] {
    const targets = visibleNav(this.session.isSystemAdmin(), this.session.isChief(), this.paymentRequests.canOpen(), this.session.isTeamLead(), this.session.isGraphEditor(), this.sectionsStore.mine(), this.session.isMatrixEditor())
      .map((e) => ({ path: e.path, key: e.key, icon: e.icon }));
    // Administration is one sidebar entry; the palette reaches its pages
    // directly instead — the entry itself only opens the first of them.
    if (this.session.isSystemAdmin()) {
      return [
        ...targets.filter((t) => t.path !== 'admin'),
        ...ADMIN_PAGES.map((p) => ({ path: 'admin/' + p.path, key: p.key, icon: p.icon })),
      ];
    }
    return targets;
  }

  private taskItem(t: TaskHit, group: PaletteGroup): PaletteItem {
    return {
      id: 'task:' + t.id,
      group,
      label: t.title,
      sublabel: `${shortTaskRef(t.id)} · ${this.translate.instant('task.status.' + t.status)}`,
      icon: 'task_alt',
      run: () => this.router.navigate(['/work', 'board'], { queryParams: { open: t.id } }),
    };
  }

  /** The tasks whose id starts with the number in the query: the loaded ones,
   *  then those only the server knows. */
  private readonly refHits = computed<TaskHit[]>(() => {
    const ref = this.ref();
    if (!ref) return [];
    const loaded: TaskHit[] = this.tasks.tasks().filter((t) => t.id.startsWith(ref));
    const answer = this.resolved();
    const remote = answer.ref === ref ? answer.tasks : [];
    return [...loaded, ...remote.filter((r) => !loaded.some((t) => t.id === r.id))];
  });

  protected readonly results = computed<PaletteItem[]>(() => {
    const q = this.queryS().trim().toLowerCase();
    const tokens = q.split(/\s+/).filter(Boolean);
    const match = (s: string) => {
      if (tokens.length === 0) return true;
      const hay = s.toLowerCase();
      return tokens.every((t) => hay.includes(t));
    };

    // A group of their own on top, so Enter opens the task and the "Tasks"
    // heading further down is not repeated.
    const refHits = this.refHits();
    const out: PaletteItem[] = refHits.map((t) => this.taskItem(t, 'ref'));

    // Action — matched against its own localised label, so it surfaces
    // for the user's language without hardcoding synonyms here.
    const newTaskLabel = this.translate.instant('cmdk.newTask');
    if (match(newTaskLabel)) {
      out.push({
        id: 'action:new-task',
        group: 'action',
        label: newTaskLabel,
        icon: 'add_circle',
        shortcut: 'C',
        run: () => this.quickCreate.open(),
      });
    }

    // Saved views — jump straight to a named board preset.
    for (const v of this.views.views()) {
      if (match(v.name)) {
        out.push({
          id: 'view:' + v.id,
          group: 'nav',
          label: v.name,
          sublabel: this.translate.instant('nav.work'),
          icon: 'bookmark',
          run: () => this.router.navigate(['/work', 'board'], { queryParams: v.params }),
        });
      }
    }

    // Navigation.
    for (const n of this.navTargets()) {
      const label = this.translate.instant(n.key);
      if (match(label)) {
        out.push({
          id: 'nav:' + n.path,
          group: 'nav',
          label,
          icon: n.icon,
          // A path may have several segments (admin/integrations/telegram):
          // as one URL, not one command, or its slashes would be escaped.
          run: () => this.router.navigateByUrl('/' + n.path),
        });
      }
    }

    // Tasks + projects only once the user is actually searching —
    // listing every task on an empty query would bury the nav.
    if (q.length >= 1) {
      const taskHits = this.tasks.tasks()
        .filter((t) => match(t.title) && !refHits.some((r) => r.id === t.id))
        .slice(0, 6);
      for (const t of taskHits) out.push(this.taskItem(t, 'task'));
      const projHits = this.projects.projects().filter((p) => match(p.name)).slice(0, 5);
      for (const p of projHits) {
        out.push({
          id: 'project:' + p.id,
          group: 'project',
          label: p.name,
          icon: 'workspaces',
          run: () => this.router.navigate(['/projects', p.id]),
        });
      }
    }

    return out;
  });
}
