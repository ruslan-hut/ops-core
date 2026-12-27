import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable, catchError, debounceTime, distinctUntilChanged, of, switchMap, tap } from 'rxjs';

import { ApiService } from '../core/api.service';
import { IconComponent } from '../../ui/primitives/icon.component';
import { AudienceEntry, AudienceResponse, AudienceSource } from './access';

const KIND_ICON: Record<AudienceEntry['kind'], string> = {
  everyone: 'public',
  allChiefs: 'supervisor_account',
  unit: 'groups',
  unitChiefs: 'supervisor_account',
  companyHeads: 'corporate_fare',
  person: 'person',
  admins: 'admin_panel_settings',
  section: 'lock',
};

/**
 * "Who sees this": the groups and people with access, as the server computes
 * them (auth.WhoSeesTask / WhoSeesProject), never re-derived here. `source` is a
 * string from the helpers in shared/access.ts, so a template can build it on
 * every check and only a real change fetches.
 */
@Component({
  selector: 'op-who-sees',
  standalone: true,
  imports: [TranslateModule, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ws" [attr.aria-busy]="loading()">
      <div class="ws__head">{{ 'access.helper.heading' | translate }}</div>
      @if (failed()) {
        <p class="ws__note">{{ 'access.helper.failed' | translate }}</p>
      } @else {
        <ul class="ws__list" [class.ws__list--stale]="loading()">
          @for (row of rows(); track row.key) {
            <li class="ws__row">
              <ds-icon [name]="row.icon" [size]="16" />
              <span class="ws__who">
                <span class="ws__name">{{ row.label }}</span>
                @if (row.detail) { <span class="ws__detail">{{ row.detail }}</span> }
              </span>
              <span class="ws__right">{{ row.right }}</span>
            </li>
          }
        </ul>
        @if (leftOut()) {
          <p class="ws__note ws__note--warn">
            <ds-icon name="lock" [size]="14" />{{ 'access.helper.projectPeopleLeftOut' | translate }}
          </p>
        }
      }
    </div>
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    .ws { display: flex; flex-direction: column; gap: 0.25rem; }
    .ws__head { font-size: 0.75rem; font-weight: 600; color: var(--text-secondary); }
    .ws__list { list-style: none; margin: 0; padding: 0; transition: opacity var(--motion-base); }
    .ws__list--stale { opacity: 0.6; }
    .ws__row {
      display: grid; grid-template-columns: 1rem minmax(0, 1fr) auto;
      align-items: center; column-gap: 0.5rem;
      min-height: 32px; padding: 0.25rem 0;
      border-top: 1px solid var(--border-subtle);
      color: var(--text-muted);
    }
    .ws__who { display: flex; flex-direction: column; min-width: 0; }
    .ws__name { font-size: 0.8125rem; color: var(--text-primary); overflow-wrap: anywhere; }
    .ws__detail { font-size: 0.75rem; color: var(--text-muted); overflow-wrap: anywhere; }
    .ws__right { font-size: 0.75rem; color: var(--text-secondary); white-space: nowrap; }
    .ws__note { margin: 0; font-size: 0.75rem; color: var(--text-muted); }
    .ws__note--warn { display: flex; align-items: flex-start; gap: 0.25rem; padding-top: 0.25rem; color: var(--text-secondary); }
    .ws__note--warn ds-icon { flex: none; margin-top: 0.0625rem; }
  `],
})
export class WhoSeesComponent {
  private readonly api = inject(ApiService);
  private readonly translate = inject(TranslateService);

  readonly source = input.required<string>();

  private readonly entries = signal<AudienceEntry[]>([]);
  protected readonly leftOut = signal(false);
  protected readonly loading = signal(true);
  protected readonly failed = signal(false);

  protected readonly rows = computed(() => this.entries().map((e, i) => ({
    key: `${e.kind}|${e.scope ?? ''}|${e.email ?? i}`,
    icon: KIND_ICON[e.kind],
    ...this.describe(e),
    right: this.translate.instant(`access.helper.right.${e.right}`),
  })));

  constructor() {
    toObservable(this.source).pipe(
      distinctUntilChanged(),
      tap(() => this.loading.set(true)),
      debounceTime(150),
      switchMap((json) => this.fetch(JSON.parse(json) as AudienceSource).pipe(
        catchError(() => of(null)),
      )),
      takeUntilDestroyed(),
    ).subscribe((res) => {
      this.loading.set(false);
      this.failed.set(res === null);
      this.entries.set(res?.entries ?? []);
      this.leftOut.set(res?.projectPeopleLeftOut ?? false);
    });
  }

  private fetch(src: AudienceSource): Observable<AudienceResponse> {
    return src.body
      ? this.api.post<AudienceResponse>(src.path, src.body)
      : this.api.get<AudienceResponse>(src.path, src.access === undefined ? undefined : { access: src.access });
  }

  private describe(e: AudienceEntry): { label: string; detail: string } {
    const T = (key: string, params?: object) => this.translate.instant(`access.helper.${key}`, params);
    switch (e.kind) {
      case 'person':
        return {
          label: e.name || e.email || '',
          detail: (e.roles ?? []).map((r) => T(`role.${r}`)).join(', '),
        };
      case 'unit':
        return { label: T('unit', { name: e.unitName || T('unitUnknown') }), detail: '' };
      case 'section':
        return { label: T('section', { name: this.translate.instant(`accessSections.names.${e.section}`) }), detail: '' };
      case 'unitChiefs':
        return { label: T('unitChiefs', { name: e.unitName || T('unitUnknown') }), detail: e.chiefName ?? '' };
      default:
        return { label: T(e.scope === 'tasks' ? `${e.kind}Tasks` : e.kind), detail: '' };
    }
  }
}
