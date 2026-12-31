import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { UsersStore } from '../../state/users.store';
import { SessionStore } from '../../state/session.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { AuthUser, UserPost } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';

/** A post and the people holding it. `name` is empty for people placed in a
 *  department without a post the tree knows. */
interface PostGroup {
  id: string;
  name: string;
  people: AuthUser[];
  /** Emails of the people holding this post part-time (1C's part-time flag). */
  secondary: ReadonlySet<string>;
}

/** One department with its own posts. Sub-departments are separate sections
 *  that follow it in render order with a larger depth. */
interface DeptSection {
  id: string;
  name: string;
  depth: number;
  groups: PostGroup[];
  /** People in this department and every department under it. */
  total: number;
}

/** The pseudo-section for current employees the tree doesn't place. */
const UNPLACED = '__unplaced';
/** The admins-only pseudo-section for employees who left (deactivated). */
const DEPARTED = '__departed';
/** The pseudo-section for posts that sit outside any department. */
const ROOTLESS = '__root';

/** Emails of everyone in the groups — a person may sit under several posts. */
function distinctPeople(groups: readonly PostGroup[]): Set<string> {
  return new Set(groups.flatMap((g) => g.people.map((u) => u.email)));
}

/**
 * Org-chart — the company structure as 1C holds it: department → post →
 * the people holding it.
 *
 * People hang off their **post** when the tree knows it, and off their
 * department otherwise. (Hanging everyone off the department first, as this
 * used to, listed the people above a run of empty post rows.) Someone holding
 * several posts appears under each of them, part-time ones marked, so a
 * department headed part-time still shows its head. Counts are of distinct
 * people. A post nobody holds is left out: the chart answers "who is where",
 * and a vacancy list is a different question.
 *
 * Only current employees are charted: linked to 1C and not deactivated. Bots
 * and hand-made accounts live on the users screen; people who left get an
 * admins-only "Deactivated" section at the end.
 *
 * Built from `GET /org/tree` (units in render order, with depth) and the user
 * directory. The server breaks cycles in `orgstructure.Build`, so what arrives
 * is always a forest.
 *
 * Search narrows to the people whose name, email, post or department match;
 * the department picker jumps to one top-level department and its subtree;
 * every department folds. A person row opens their profile (`?from=team`, so
 * the profile's back link returns here) when the caller may see it — the
 * server's `auth.CanViewPerson`, mirrored for the link only.
 */
@Component({
  selector: 'op-org-chart',
  standalone: true,
  imports: [SearchBoxComponent, NgTemplateOutlet, FormsModule, RouterLink, TranslateModule, CardComponent, IconComponent, SelectComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
<ds-card class="org__card" padding="md">
  <div class="org__card-in">
  <header class="org__head">
    <h2 class="ds-h2 org__title">{{ 'team.orgChart.title' | translate }}</h2>
    @if (peopleCount() > 0) {
      <span class="ds-caption org__count ds-tabular">
        {{ 'team.orgChart.count' | translate: { count: peopleCount() } }}
      </span>
    }
  </header>

  @if (sections().length === 0) {
    <p class="org__empty">
      <ds-icon name="hub" [size]="32" />
      <span>{{ 'team.orgChart.empty' | translate }}</span>
    </p>
  } @else {
    <div class="org__tools">
      <ds-search-box class="org__search" [(value)]="query"
                     [placeholder]="'team.orgChart.search' | translate" />
      <ds-select class="org__dept-pick"
                 [options]="deptOptions()"
                 [placeholder]="'team.orgChart.allDepts' | translate"
                 [ariaLabel]="'team.orgChart.deptPick' | translate"
                 [clearable]="true"
                 [ngModel]="deptFilter()"
                 (ngModelChange)="deptFilter.set($event || '')" />
      <button type="button" class="org__fold-all"
              [title]="(allFolded() ? 'team.orgChart.expandAll' : 'team.orgChart.collapseAll') | translate"
              [attr.aria-label]="(allFolded() ? 'team.orgChart.expandAll' : 'team.orgChart.collapseAll') | translate"
              (click)="toggleAll()">
        <ds-icon [name]="allFolded() ? 'unfold_more' : 'unfold_less'" [size]="18" />
      </button>
    </div>

    @if (visible().length === 0) {
      <p class="org__none">{{ 'team.orgChart.noMatches' | translate }}</p>
    }

    <div class="org__list">
      @for (s of visible(); track s.id) {
        <section class="org__dept" [style.--depth]="s.depth">
          <button type="button" class="org__dept-head"
                  [attr.aria-expanded]="isOpen(s.id)"
                  (click)="toggle(s.id)">
            <ds-icon class="org__chev" [name]="isOpen(s.id) ? 'expand_more' : 'chevron_right'" [size]="18" />
            <span class="org__dept-name">{{ s.id === unplacedId ? ('team.orgChart.unplaced' | translate) : s.id === departedId ? ('team.orgChart.departed' | translate) : s.name }}</span>
            <span class="org__dept-count ds-tabular">{{ s.total }}</span>
          </button>
          @if (isOpen(s.id)) {
            @for (g of s.groups; track g.id) {
              <div class="org__post">
                <div class="org__post-name">{{ g.name || (s.id === unplacedId || s.id === departedId ? '' : ('team.orgChart.noPost' | translate)) }}</div>
                <ul class="org__people">
                  @for (u of g.people; track u.email) {
                    <li>
                      @if (canOpen(u)) {
                        <a class="org__person org__person--link"
                           [routerLink]="['/people', u.email]" [queryParams]="{ from: 'team' }"
                           [title]="'team.myTeam.openPerson' | translate">
                          <ng-container *ngTemplateOutlet="person; context: { $implicit: u, secondary: g.secondary.has(u.email) }" />
                          <ds-icon class="org__go" name="chevron_right" [size]="16" />
                        </a>
                      } @else {
                        <div class="org__person">
                          <ng-container *ngTemplateOutlet="person; context: { $implicit: u, secondary: g.secondary.has(u.email) }" />
                        </div>
                      }
                    </li>
                  }
                </ul>
              </div>
            }
          }
        </section>
      }
    </div>
  }
  </div>
</ds-card>

<ng-template #person let-u let-secondary="secondary">
  <span class="org__avatar" aria-hidden="true" [style.background]="avatarBg(u.email)">{{ initials(u.name || u.email) }}</span>
  <span class="org__name">{{ u.name || u.email }}</span>
  @if (secondary) {
    <span class="org__tag">{{ 'team.orgChart.secondary' | translate }}</span>
  }
  <span class="org__email ds-mono">{{ u.email }}</span>
</ng-template>
  `,
  styles: [`
    .org__card-in { container-type: inline-size; display: flex; flex-direction: column; gap: 0.75rem; }
    .org__head { display: flex; align-items: baseline; justify-content: space-between; gap: 0.75rem; }
    .org__title { margin: 0; }
    .org__count { color: var(--text-muted); }

    .org__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }
    .org__none { margin: 0; padding: 1rem 0; color: var(--text-muted); font-size: 0.875rem; }

    /* Keep the query readable when the sidebar or a long department name takes space. */
    .org__tools { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0.5rem; align-items: center; }
    .org__search { grid-column: 1 / -1; min-width: 0; }
    .org__dept-pick { min-width: 0; }
    @container (min-width: 40rem) {
      .org__tools { grid-template-columns: minmax(0, 1fr) minmax(12rem, 18rem) auto; }
      .org__search { grid-column: auto; }
    }
    .org__fold-all {
      display: inline-flex; align-items: center; justify-content: center;
      width: 40px; height: 40px;
      background: var(--surface-raised); color: var(--text-secondary);
      border: 1px solid var(--border-subtle); border-radius: var(--radius-sm);
      cursor: pointer;
    }
    .org__fold-all:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .org__fold-all:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }

    .org__list { display: flex; flex-direction: column; }

    /* Department: a fold header, then its posts. Nested departments indent. */
    .org__dept { --depth: 0; padding-left: calc(var(--depth) * 1rem); }
    .org__dept + .org__dept { border-top: 1px solid var(--border-subtle); }
    .org__dept-head {
      display: flex; align-items: center; gap: 0.375rem; width: 100%;
      min-height: 36px; padding: 0.25rem;
      background: transparent; border: none; border-radius: var(--radius-sm);
      cursor: pointer; text-align: left;
      color: var(--text-primary); font: inherit;
    }
    .org__dept-head:hover { background: var(--surface-sunken); }
    .org__dept-head:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .org__chev { color: var(--text-muted); flex-shrink: 0; }
    .org__dept-name {
      flex: 1; min-width: 0;
      font-family: var(--font-display); font-weight: 600; font-size: 0.9375rem;
    }
    .org__dept-count {
      min-width: 1.5rem; padding: 0 0.375rem; border-radius: 999px;
      background: var(--surface-sunken); color: var(--text-secondary);
      font-size: 0.75rem; text-align: center;
    }

    /* Post → people. Phone: stacked; from 768px the post sits in a left
       column so a run of posts reads as a two-column roster. */
    .org__post {
      display: grid; grid-template-columns: 1fr; gap: 0.125rem;
      padding: 0.25rem 0 0.375rem 1.75rem;
    }
    .org__post-name { font-size: 0.75rem; color: var(--text-muted); overflow-wrap: anywhere; }
    @media (min-width: 768px) {
      .org__post { grid-template-columns: minmax(10rem, 15rem) 1fr; gap: 0.75rem; align-items: start; }
      .org__post-name { padding-top: 0.4375rem; }
    }
    .org__people { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
    .org__person {
      display: flex; align-items: center; gap: 0.5rem;
      min-height: 32px; padding: 0.125rem 0.375rem; margin-left: -0.375rem;
      border-radius: var(--radius-sm);
      color: var(--text-primary); text-decoration: none; min-width: 0;
    }
    .org__person--link:hover { background: var(--surface-sunken); }
    .org__person--link:hover .org__go { opacity: 1; }
    .org__person--link:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .org__avatar {
      width: 24px; height: 24px; flex-shrink: 0;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: 50%;
      font-family: var(--font-compact-narrow); font-weight: 600; font-size: 0.625rem;
      color: var(--avatar-text);
    }
    .org__name { font-size: 0.875rem; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
    .org__tag { flex-shrink: 0; font-size: 0.6875rem; color: var(--text-muted); white-space: nowrap; }
    .org__email {
      display: none; font-size: 0.6875rem; color: var(--text-muted);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0;
    }
    @media (min-width: 768px) { .org__email { display: inline; } }
    .org__go { margin-left: auto; color: var(--text-muted); opacity: 0; flex-shrink: 0; }
  `]
})
export class OrgChartComponent implements OnInit {
  private readonly users = inject(UsersStore);
  private readonly session = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly unplacedId = UNPLACED;
  protected readonly departedId = DEPARTED;
  protected readonly query = signal('');
  /** Top-level department id; '' = all. */
  protected readonly deptFilter = signal('');
  private readonly folded = signal<ReadonlySet<string>>(new Set());

  /** Silent on error: a caller without permission simply gets no chart
   *  rather than an error surface on a page whose main content loaded. */
  ngOnInit(): void {
    this.users.load().subscribe({ error: () => {} });
    if (this.users.orgUnits().length === 0) {
      this.users.loadOrgUnits().subscribe({ error: () => {} });
    }
  }

  /** Departments in render order, each with its posts and their people. */
  protected readonly sections = computed<DeptSection[]>(() => {
    const units = this.users.orgUnits();
    const people = this.people();
    if (units.length === 0 && people.length === 0) return [];

    const byName = (a: AuthUser, b: AuthUser): number =>
      (a.name || a.email || '').localeCompare(b.name || b.email || '');

    const sections: DeptSection[] = [];
    const sectionOf = new Map<string, DeptSection>();
    const groupOf = new Map<string, PostGroup>();
    const stack: DeptSection[] = [];
    let rootless: DeptSection | null = null;
    for (const u of units) {
      while (stack.length > 0 && stack[stack.length - 1].depth >= u.depth) stack.pop();
      if (u.kind === 'department') {
        const s: DeptSection = { id: u.id, name: u.name, depth: u.depth, groups: [], total: 0 };
        sections.push(s);
        sectionOf.set(u.id, s);
        stack.push(s);
        continue;
      }
      let owner = stack[stack.length - 1];
      if (!owner) {
        rootless ??= { id: ROOTLESS, name: '', depth: 0, groups: [], total: 0 };
        owner = rootless;
      }
      const g: PostGroup = { id: u.id, name: u.name, people: [], secondary: new Set() };
      owner.groups.push(g);
      groupOf.set(u.id, g);
    }
    if (rootless) sections.push(rootless);

    const unplaced: AuthUser[] = [];
    for (const p of people) {
      // `posts` is sent only when there is more than one; primary first.
      const posts: UserPost[] = p.posts?.length ? p.posts : [{ positionId: p.positionId ?? '' }];
      let placed = false;
      for (const post of posts) {
        const g = post.positionId ? groupOf.get(post.positionId) : undefined;
        if (!g) continue;
        g.people.push(p);
        if (post.secondary) (g.secondary as Set<string>).add(p.email);
        placed = true;
      }
      if (placed) continue;
      const dept = p.departmentId ? sectionOf.get(p.departmentId) : undefined;
      if (!dept) { unplaced.push(p); continue; }
      const looseId = dept.id + ':none';
      let loose = dept.groups.find((g) => g.id === looseId);
      if (!loose) {
        loose = { id: looseId, name: '', people: [], secondary: new Set() };
        dept.groups.push(loose);
      }
      loose.people.push(p);
    }

    for (const s of sections) {
      s.groups = s.groups.filter((g) => g.people.length > 0);
      for (const g of s.groups) g.people.sort(byName);
    }

    // Totals include nested departments: everything after a section with a
    // greater depth, up to the next sibling, is its subtree. Distinct people,
    // so someone holding two posts in one subtree counts once.
    const own = sections.map((s) => distinctPeople(s.groups));
    sections.forEach((s, i) => {
      const all = new Set(own[i]);
      for (let j = i + 1; j < sections.length && sections[j].depth > s.depth; j++) {
        for (const e of own[j]) all.add(e);
      }
      s.total = all.size;
    });
    const out = sections.filter((s) => s.total > 0);
    if (unplaced.length > 0) {
      out.push({
        id: UNPLACED, name: '', depth: 0, total: unplaced.length,
        groups: [{ id: UNPLACED + ':none', name: '', people: unplaced.sort(byName), secondary: new Set() }],
      });
    }
    const departed = this.departed();
    if (departed.length > 0) {
      out.push({
        id: DEPARTED, name: '', depth: 0, total: departed.length,
        groups: [{ id: DEPARTED + ':none', name: '', people: [...departed].sort(byName), secondary: new Set() }],
      });
    }
    return out;
  });

  /** Current employees: accounts linked to 1C and not deactivated. Bots and
   *  hand-made accounts have no 1C link and belong to the users screen;
   *  merge leftovers and people who left are inactive. So "outside the
   *  structure" lists only a current employee the tree lost. */
  private readonly people = computed(() =>
    this.users.users().filter((u) => !!u.onecRef && u.accountState !== 'inactive'));

  /** People who left — still linked to 1C, deactivated. Admins only. */
  private readonly departed = computed(() =>
    this.session.user()?.systemRole === 'admin'
      ? this.users.users().filter((u) => !!u.onecRef && u.accountState === 'inactive')
      : []);

  protected readonly peopleCount = computed(() => this.people().length);

  /** Top-level departments for the picker, in tree order. */
  protected readonly deptOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return this.sections()
      .filter((s) => s.depth === 0 && s.id !== UNPLACED && s.id !== DEPARTED && s.id !== ROOTLESS)
      .map((s) => ({ value: s.id, label: s.name, hint: this.translate.instant('team.orgChart.count', { count: s.total }) }));
  });

  /** Sections after the department picker and search. */
  protected readonly visible = computed<DeptSection[]>(() => {
    let list = this.sections();
    const dept = this.deptFilter();
    if (dept) {
      const i = list.findIndex((s) => s.id === dept);
      if (i >= 0) {
        let j = i + 1;
        while (j < list.length && list[j].depth > list[i].depth) j++;
        list = list.slice(i, j);
      }
    }
    const q = this.query().trim().toLowerCase();
    if (!q) return list;
    const out: DeptSection[] = [];
    for (const s of list) {
      const deptHit = s.name.toLowerCase().includes(q);
      const groups = s.groups
        .map((g) => {
          if (deptHit || g.name.toLowerCase().includes(q)) return g;
          const people = g.people.filter((u) =>
            (u.name ?? '').toLowerCase().includes(q) || (u.email ?? '').toLowerCase().includes(q));
          return people.length > 0 ? { ...g, people } : null;
        })
        .filter((g): g is PostGroup => g !== null);
      if (groups.length > 0) {
        out.push({ ...s, groups, total: distinctPeople(groups).size });
      }
    }
    return out;
  });

  /** A search opens every section it leaves, so a hit is never folded away. */
  protected isOpen(id: string): boolean {
    return !!this.query().trim() || !this.folded().has(id);
  }

  protected toggle(id: string): void {
    const next = new Set(this.folded());
    if (next.has(id)) next.delete(id); else next.add(id);
    this.folded.set(next);
  }

  protected readonly allFolded = computed(() => {
    const f = this.folded();
    const list = this.visible();
    return list.length > 0 && list.every((s) => f.has(s.id));
  });

  protected toggleAll(): void {
    this.folded.set(this.allFolded() ? new Set() : new Set(this.sections().map((s) => s.id)));
  }

  /** Mirrors auth.CanViewPerson for the link only — the profile endpoint
   *  decides: an admin, yourself, someone in a unit you head, or a colleague
   *  in your own unit. */
  protected canOpen(u: AuthUser): boolean {
    const me = this.session.user();
    if (!me) return false;
    if (me.systemRole === 'admin') return true;
    if ((u.email ?? '').toLowerCase() === (me.email ?? '').toLowerCase()) return true;
    const units = [u.departmentId, u.positionId].filter((x): x is string => !!x);
    const scope = this.session.scope();
    if (units.some((x) => scope.includes(x))) return true;
    const mine = this.session.unitId();
    return !!mine && units.includes(mine);
  }

  /** Two-letter initials; for an email, from its local part. */
  protected initials(input: string): string {
    if (!input) return '?';
    const s = input.includes('@') ? input.split('@')[0] : input;
    const parts = s.split(/[\s.\-_]+/).filter(Boolean);
    if (parts.length === 0) return s.slice(0, 2).toUpperCase();
    if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
    return (parts[0][0] + parts[1][0]).toUpperCase();
  }

  /** Same person, same swatch: djb2 over the email → one of the 12 avatar
   *  tokens in tokens.css (themed), never a literal colour. */
  protected avatarBg(email: string): string {
    let hash = 5381;
    const s = email || '';
    for (let i = 0; i < s.length; i++) {
      hash = ((hash << 5) + hash + s.charCodeAt(i)) | 0;
    }
    return `var(--avatar-${(Math.abs(hash) % 12) + 1})`;
  }
}
