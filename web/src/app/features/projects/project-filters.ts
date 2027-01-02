import { Injectable, computed, inject, signal } from '@angular/core';
import { QueryBinding } from '../../core/list-query';
import { rememberedSignal } from '../../core/remembered';
import { Project, ProjectKind } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { DocCategory } from '../../state/documents.store';
import { matchesQuery } from '../../../ui/search';
import { modeOf } from './map-rows';

/** Option value for "no direction". */
export const NO_DIRECTION = ' ';

type Axis = 'scope' | 'kind' | 'units' | 'direction' | 'mode' | 'inactive';

/** A project's department as a filter key: its unit, or for a project the
 *  migration could not place, the old free-text label. */
export function deptKey(p: Project): string {
  if (p.ownerUnitId) return 'u:' + p.ownerUnitId;
  const d = (p.department ?? '').trim();
  return d ? 't:' + d : '';
}

/**
 * Which projects the Projects section is about: one set of picks for the list,
 * the materials, the map and the overview, so a switch between them keeps it.
 * Scope, kind and the inactive ones are remembered per device, the rest lasts
 * until the app is reloaded — and in the address, which each view binds with
 * `projectFilterBindings`.
 */
@Injectable({ providedIn: 'root' })
export class ProjectFilters {
  private readonly store = inject(ProjectsStore);
  private readonly session = inject(SessionStore);

  readonly scope = rememberedSignal<'mine' | 'all'>('projects.scope', 'mine', ['mine', 'all']);
  readonly kind = rememberedSignal<'all' | ProjectKind>('projects.kind', 'all', ['all', 'product', 'initiative']);
  private readonly inactiveFlag = rememberedSignal<'0' | '1'>('projects.showInactive', '0', ['0', '1']);
  readonly inactive = computed(() => this.inactiveFlag() === '1');
  /** Department keys (`deptKey`). */
  readonly units = signal<string[]>([]);
  readonly direction = signal('');
  readonly mode = signal('');
  readonly query = signal('');

  /** The materials' own two, kept here for the way back to them. */
  readonly materialProject = signal('');
  readonly materialCategory = signal<DocCategory>('');

  setInactive(on: boolean): void {
    this.inactiveFlag.set(on ? '1' : '0');
  }

  /** What the panel's Reset clears; scope and search stay on screen. */
  reset(): void {
    this.kind.set('all');
    this.units.set([]);
    this.direction.set('');
    this.mode.set('');
    this.setInactive(false);
  }

  /** Every project, for a screen the filters have left empty. */
  clear(): void {
    this.reset();
    this.scope.set('all');
    this.query.set('');
  }

  /** Every project the caller reads; the map's copy has more of it. */
  readonly all = computed<Project[]>(() => [...new Map<string, Project>(
    [...this.store.projects(), ...(this.store.map()?.projects ?? [])].map(p => [p.id, p])).values()]);
  private readonly byId = computed(() => new Map(this.all().map(p => [p.id, p])));
  private readonly me = computed(() => (this.session.user()?.email ?? '').toLowerCase());

  /** An initiative without a direction takes its product's. */
  directionOf(p: Project): string {
    return p.direction || this.byId().get(p.parentId ?? '')?.direction || '';
  }

  /** Mine = the caller leads it or takes part in it — the same rule as tasks
   *  (shared/task-mine.ts): creating a project doesn't make it yours. */
  isMine(p: Project): boolean {
    const me = this.me();
    return !!me && [...(p.responsible ?? []), ...(p.participants ?? [])].some(x => (x.email ?? '').toLowerCase() === me);
  }

  /** Passes every filter but the search, and but the one left out. */
  fits(p: Project, except?: Axis): boolean {
    const units = this.units();
    return (except === 'scope' || this.scope() === 'all' || this.isMine(p))
      && (except === 'kind' || this.kind() === 'all' || p.kind === this.kind())
      && (except === 'units' || !units.length || units.includes(deptKey(p)))
      && (except === 'direction' || !this.direction() || this.directionOf(p) === this.direction().trim())
      && (except === 'mode' || !this.mode() || modeOf(p) === this.mode())
      && (except === 'inactive' || this.inactive() || p.status === 'active');
  }

  /** Every word of the search hits the name, slug, description, tags or the
   *  product an initiative belongs to (the shared rule, ui/search.ts). */
  found(p: Project): boolean {
    const q = this.query();
    return !q.trim() || matchesQuery(q, p.name, p.slug, p.description, (p.tags ?? []).join(' '),
      this.byId().get(p.parentId ?? '')?.name);
  }

  readonly visible = computed(() => this.all().filter(p => this.fits(p) && this.found(p)));

  /** Less than all the active projects is asked for. */
  readonly narrowed = computed(() => this.scope() === 'mine' || this.kind() !== 'all' || this.units().length > 0
    || !!this.direction() || !!this.mode() || !!this.query().trim());
}

/** The shared filters' part of a view's address. */
export function projectFilterBindings(f: ProjectFilters): QueryBinding[] {
  return [
    { key: 'q', initial: '', get: () => f.query(), set: v => f.query.set(v) },
    { key: 'scope', initial: 'mine', get: () => f.scope(), set: v => f.scope.set(v === 'all' ? 'all' : 'mine') },
    { key: 'kind', initial: 'all', get: () => f.kind(), set: v => f.kind.set(v === 'product' || v === 'initiative' ? v : 'all') },
    { key: 'unit', initial: '', get: () => f.units().map(u => u.replace(/,/g, '%2C')).join(','),
      set: v => f.units.set(v.split(',').filter(Boolean).map(u => u.replace(/%2C/g, ','))) },
    { key: 'direction', initial: '', get: () => f.direction(), set: v => f.direction.set(v) },
    { key: 'mode', initial: '', get: () => f.mode(), set: v => f.mode.set(v) },
    { key: 'inactive', initial: '', get: () => (f.inactive() ? '1' : ''), set: v => f.setInactive(v === '1') },
  ];
}
