import { AdminDraft } from './admin-draft';
import { AdminRead, AdminReadComponent } from './admin-read';
import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, OnInit, afterNextRender, computed, inject, signal, viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';

import { UsersStore } from '../../state/users.store';
import {
  ServiceAccessStore, ServiceClient, ServiceEvent, ServiceGrant, ServiceRole, ServiceSetup, parseRedirects, roleName,
} from '../../state/service-access.store';
import {
  ButtonComponent, ConfirmService, DsPerson, DsPersonRef, DsSelectOption, PageComponent, IconComponent,
  InputComponent, PersonPickerComponent, SectionComponent, SelectComponent, StatusDotComponent, ToastService,
} from '../../../ui';
import { ServiceLogComponent } from './service-log.component';
import { copyText } from '../../shared/clipboard';

const NO_ONE: DsPersonRef[] = [];

/**
 * One service's card (`/admin/services/:id`) and the form that registers one
 * (`/admin/services/new`): connection details for the service's developer,
 * the secret (shown once, after creating or re-issuing it), the settings and
 * roles, who holds which role, and the service's journal.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-service-detail',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, PageComponent, IconComponent, InputComponent, PersonPickerComponent, SectionComponent,
    SelectComponent, StatusDotComponent, ServiceLogComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="isNew() ? ('adminServices.newTitle' | translate) : (service()?.name || id())"
             [back]="{ label: 'adminServices.title' | translate, link: '/admin/services' }">

      @if (secret(); as s) {
        <section #secretBox class="sd__secret" role="status">
          <p class="sd__secret-title">
            <ds-icon name="key" [size]="18" />
            {{ 'adminServices.secretOnce' | translate }}
          </p>
          <div class="sd__secret-row">
            <code class="ds-mono sd__secret-value">{{ s }}</code>
            <ds-button variant="secondary" size="sm" (click)="copy(s)">
              <ds-icon ds-button-leading name="content_copy" [size]="16" />
              {{ 'common.copy' | translate }}
            </ds-button>
          </div>
        </section>
      }

      @if (!isNew() && setup() && !setup()!.ready) {
        <p class="sd__warn"><ds-status-dot state="warn" /> {{ 'adminServices.notReady' | translate }}</p>
      }

      <op-admin-read [read]="serviceRead" source="adminServices.settings" />
      <div class="ds-record">
      <div class="ds-record__main">
      @if (!isNew() && service(); as svc) {
        <ds-section class="sd__phone-only" [heading]="'adminServices.settings' | translate">
          <dl class="ds-props">
            <dt>{{ 'adminServices.fields.redirects' | translate }}</dt>
            <dd class="ds-mono">@for (u of svc.redirectUris; track u) { <div>{{ u }}</div> }</dd>
            <dt>{{ 'adminServices.fields.roles' | translate }}</dt>
            <dd>@for (r of svc.roles; track r.code) { <div>{{ role(r.code) }} <span class="ds-mono">{{ r.code }}</span></div> }</dd>
            <dt>{{ 'adminServices.cols.state' | translate }}</dt>
            <dd>{{ (svc.active ? 'adminServices.active' : 'adminServices.inactive') | translate }}</dd>
          </dl>
        </ds-section>
      }

      @if (isNew() || service()) {
        <ds-section class="ds-hide-phone" [heading]="'adminServices.settings' | translate">
          <div class="sd__form" [attr.inert]="busy() ? '' : null">
            @if (isNew()) {
              <ds-input [label]="'adminServices.fields.clientId' | translate" [help]="'adminServices.help.clientId' | translate"
                        [(ngModel)]="formId" name="id" autocomplete="off" />
            }
            <ds-input [label]="'adminServices.fields.name' | translate" [help]="'adminServices.help.name' | translate"
                      [(ngModel)]="formName" name="name" />
            <ds-input [label]="'adminServices.fields.redirects' | translate" [help]="'adminServices.help.redirects' | translate"
                      [multiline]="true" [rows]="3" [(ngModel)]="formRedirects" name="redirects" />
            <label class="sd__check">
              <input type="checkbox" [(ngModel)]="formActive" name="active" />
              {{ 'adminServices.fields.active' | translate }}
            </label>

            <div class="sd__roles">
              <p class="sd__label">{{ 'adminServices.fields.roles' | translate }}</p>
              @for (r of formRoles(); track $index; let i = $index) {
                <div class="sd__role">
                  <ds-input [ariaLabel]="'adminServices.fields.roleCode' | translate" [placeholder]="'adminServices.fields.roleCode' | translate"
                            [ngModel]="r.code" (ngModelChange)="setRole(i, 'code', $event)" [name]="'code' + i" />
                  <ds-input [ariaLabel]="'adminServices.fields.roleUk' | translate" [placeholder]="'adminServices.fields.roleUk' | translate"
                            [ngModel]="r.nameUk" (ngModelChange)="setRole(i, 'nameUk', $event)" [name]="'uk' + i" />
                  <ds-input [ariaLabel]="'adminServices.fields.roleEn' | translate" [placeholder]="'adminServices.fields.roleEn' | translate"
                            [ngModel]="r.nameEn" (ngModelChange)="setRole(i, 'nameEn', $event)" [name]="'en' + i" />
                  <ds-button variant="ghost" size="icon" [attr.aria-label]="'common.remove' | translate" (click)="removeRole(i)">
                    <ds-icon name="close" [size]="16" />
                  </ds-button>
                </div>
              }
              <ds-button variant="ghost" size="sm" (click)="addRole()">
                <ds-icon ds-button-leading name="add" [size]="16" />
                {{ 'adminServices.addRole' | translate }}
              </ds-button>
            </div>

            <div class="sd__actions">
              <ds-button variant="primary" size="sm" [loading]="busy()" [disabled]="busy()" (click)="save()">
                {{ (isNew() ? 'adminServices.create' : 'common.save') | translate }}
              </ds-button>
            </div>
          </div>
        </ds-section>
      }

      @if (!isNew() && service(); as svc) {
        <ds-section [heading]="'adminServices.people' | translate">
          <op-admin-read class="ds-hide-phone" [read]="peopleRead" source="users.title" />
          <div class="sd__grant ds-hide-phone" [attr.inert]="busy() || peopleRead.state() !== 'ready' ? '' : null">
            <ds-person-picker [people]="candidates()" [value]="pickedPerson()" [multiple]="false" [replaceable]="true"
                              [placeholder]="'adminServices.pickPerson' | translate"
                              (valueChange)="pickedPerson.set($event)" />
            <ds-select [options]="roleOptions()" [(ngModel)]="pickedRole"
                       [placeholder]="'adminServices.pickRole' | translate" />
            <ds-button variant="secondary" size="sm" [disabled]="busy() || !pickedPerson().length || !pickedRole" (click)="grant()">
              <ds-icon ds-button-leading name="person_add" [size]="16" />
              {{ 'adminServices.grant' | translate }}
            </ds-button>
          </div>
          @if (grants().length === 0) {
            <p class="sd__muted">{{ 'adminServices.nobody' | translate }}</p>
          } @else {
            <div class="ds-table-wrap">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th scope="col">{{ 'adminServices.cols.person' | translate }}</th>
                    <th scope="col">{{ 'adminServices.cols.role' | translate }}</th>
                    <th scope="col" class="ds-hide-phone">{{ 'adminServices.cols.granted' | translate }}</th>
                    <th scope="col" class="ds-table__mark ds-hide-phone" [attr.aria-label]="'adminServices.revoke' | translate"></th>
                  </tr>
                </thead>
                <tbody>
                  @for (g of grants(); track g) {
                    <tr>
                      <td>
                        <a class="sd__link" [routerLink]="['/admin/users', g.userId]">{{ g.name || g.userId }}</a>
                        <span class="ds-table__sub">
                          {{ g.email }}
                          @if (g.active === false) { · {{ 'adminServices.accountOff' | translate }} }
                        </span>
                      </td>
                      <td>
                        <span class="ds-hide-phone">
                          <ds-select [options]="roleOptions()" [disabled]="busy()" [ngModel]="g.role" (ngModelChange)="changeRole(g, $event)"
                                     [ariaLabel]="'adminServices.cols.role' | translate" />
                        </span>
                        <span class="sd__phone-only">{{ role(g.role) }}</span>
                      </td>
                      <td class="ds-hide-phone ds-tabular">
                        {{ g.grantedAt | date: 'dd.MM.yyyy' }}
                        <span class="ds-table__sub">{{ g.grantedByName }}</span>
                      </td>
                      <td class="ds-table__mark ds-hide-phone">
                        <ds-button variant="ghost" size="icon" [disabled]="busy()"
                                   [attr.aria-label]="'adminServices.revoke' | translate" (click)="revoke(g)">
                          <ds-icon name="person_remove" [size]="16" />
                        </ds-button>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          }
        </ds-section>

        <ds-section [heading]="'adminServices.logTitle' | translate">
          <op-admin-read [read]="logRead" source="adminServices.logTitle" />
          @if (logRead.state() === 'ready') {
            <op-service-log [events]="events()" [hideService]="true" />
          }
        </ds-section>
      }
      </div>

      @if (!isNew() && service(); as svc) {
        <div class="ds-record__side">
          <ds-section [heading]="'adminServices.connection' | translate">
            <dl class="ds-props">
              <dt>client_id</dt><dd class="ds-mono">{{ svc.id }}</dd>
              <dt>{{ 'adminServices.issuer' | translate }}</dt><dd class="ds-mono">{{ setup()?.issuer }}</dd>
              <dt>{{ 'adminServices.discovery' | translate }}</dt>
              <dd class="ds-mono">{{ setup()?.issuer }}/.well-known/openid-configuration</dd>
              <dt>{{ 'adminServices.secretRotated' | translate }}</dt>
              <dd class="ds-tabular">{{ svc.secretRotatedAt | date: 'dd.MM.yyyy HH:mm' }}</dd>
            </dl>
            <div class="sd__actions ds-hide-phone">
              <ds-button variant="secondary" size="sm" [disabled]="busy()" (click)="rotate()">
                <ds-icon ds-button-leading name="autorenew" [size]="16" />
                {{ 'adminServices.rotate' | translate }}
              </ds-button>
            </div>
          </ds-section>
        </div>
      }
      </div>
    </ds-page>
  `,
  styles: [`
    .sd__muted { margin: 0; color: var(--text-muted); }
    .sd__warn { margin: 0; display: flex; align-items: center; gap: 0.5rem; color: var(--text-secondary); }
    .sd__secret { padding: 1rem; border-radius: var(--radius-md); background: var(--surface-sunken); display: flex; flex-direction: column; gap: 0.5rem; }
    .sd__secret-title { margin: 0; display: flex; align-items: center; gap: 0.5rem; font-weight: 600; }
    .sd__secret-row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; }
    .sd__secret-value { overflow-wrap: anywhere; font-size: 0.875rem; }
    .sd__actions { margin-top: 0.75rem; display: flex; gap: 0.5rem; }
    .sd__form { display: flex; flex-direction: column; gap: 0.75rem; max-width: 44rem; }
    .sd__check { display: inline-flex; align-items: center; gap: 0.5rem; }
    .sd__label { margin: 0 0 0.25rem; font-size: 0.875rem; }
    .sd__roles { display: flex; flex-direction: column; gap: 0.5rem; align-items: flex-start; }
    .sd__role { display: grid; grid-template-columns: 1fr; gap: 0.5rem; width: 100%; }
    @media (min-width: 768px) { .sd__role { grid-template-columns: 10rem 1fr 1fr auto; align-items: center; } }
    .sd__grant { display: grid; grid-template-columns: 1fr 12rem auto; gap: 0.5rem; align-items: center; margin-bottom: 0.75rem; max-width: 44rem; }
    .sd__link { color: var(--accent); text-decoration: none; }
    .sd__link:hover { text-decoration: underline; }
    .sd__phone-only { display: block; }
    span.sd__phone-only { display: inline; }
    @media (min-width: 768px) { .sd__phone-only, span.sd__phone-only { display: none; } }
  `],
})
export class ServiceDetailComponent implements OnInit {
  private readonly store = inject(ServiceAccessStore);
  private readonly usersStore = inject(UsersStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);
  private readonly injector = inject(Injector);
  private readonly secretBox = viewChild<ElementRef<HTMLElement>>('secretBox');
  private readonly translate = inject(TranslateService);

  protected readonly serviceRead = new AdminRead();
  protected readonly peopleRead = new AdminRead();
  protected readonly logRead = new AdminRead();
  private readonly i18n = inject(TranslationService);
  protected readonly id = signal('');
  protected readonly isNew = computed(() => this.id() === '');
  protected readonly busy = signal(false);
  protected readonly service = signal<ServiceClient | null>(null);
  protected readonly setup = signal<ServiceSetup | null>(null);
  protected readonly grants = signal<ServiceGrant[]>([]);
  protected readonly events = signal<ServiceEvent[]>([]);
  protected readonly secret = signal<string | null>(null);

  protected formId = '';
  protected formName = '';
  protected formRedirects = '';
  protected formActive = true;
  protected readonly formRoles = signal<ServiceRole[]>([{ code: '', nameUk: '', nameEn: '' }]);

  protected readonly pickedPerson = signal<DsPersonRef[]>(NO_ONE);
  protected pickedRole = '';

  private snapshot(): string {
    return JSON.stringify([this.formId, this.formName, this.formRedirects, this.formActive, this.formRoles()]);
  }

  private baseline = this.snapshot();
  protected readonly guard = new AdminDraft(() => this.snapshot() !== this.baseline, this.busy);

  protected readonly roleOptions = computed<DsSelectOption[]>(() => {
    const lang = this.i18n.lang();
    return (this.service()?.roles ?? []).map((r) => ({ value: r.code, label: (lang === 'uk' ? r.nameUk : r.nameEn) || r.code, hint: r.code }));
  });

  /** Active accounts with an address who don't hold the service yet. */
  protected readonly candidates = computed<DsPerson[]>(() => {
    const held = new Set(this.grants().map((g) => g.userId));
    return this.usersStore.users()
      .filter((u) => u.email && !held.has(u.id) && (!u.accountState || u.accountState === 'active'))
      .map((u) => ({ email: u.email, name: u.name }));
  });

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void {
    const id = this.route.snapshot.paramMap.get('id') ?? '';
    this.id.set(id);
    if (id) {
      this.secret.set(this.store.takeSecret(id));
      this.load();
    }
  }

  private load(): void {
    this.serviceRead.load(() => this.store.get(this.id()), (r) => {
      this.apply(r.service);
      this.setup.set(r.setup);
      this.grants.set(r.grants);
    });
    this.loadEvents();
    this.peopleRead.load(() => this.usersStore.load(), () => {});
  }

  private loadEvents(): void {
    this.logRead.load(() => this.store.log({ client: this.id(), limit: 100 }), (events) => this.events.set(events));
  }

  private apply(s: ServiceClient): void {
    this.service.set(s);
    this.formName = s.name;
    this.formRedirects = s.redirectUris.join('\n');
    this.formActive = s.active;
    this.formRoles.set(s.roles.map((r) => ({ ...r })));
    this.baseline = this.snapshot();
    if (!s.roles.some((r) => r.code === this.pickedRole)) this.pickedRole = '';
  }

  protected role(code: string): string {
    return roleName(this.service()?.roles ?? [], code, this.i18n.lang());
  }

  protected setRole(i: number, field: keyof ServiceRole, value: string): void {
    this.formRoles.update((all) => all.map((r, j) => (j === i ? { ...r, [field]: value } : r)));
  }

  protected addRole(): void {
    this.formRoles.update((all) => [...all, { code: '', nameUk: '', nameEn: '' }]);
  }

  protected removeRole(i: number): void {
    this.formRoles.update((all) => all.filter((_, j) => j !== i));
  }

  protected save(): void {
    if (this.busy()) return;
    const draft = {
      name: this.formName,
      redirectUris: parseRedirects(this.formRedirects),
      roles: this.formRoles().filter((r) => r.code || r.nameUk || r.nameEn),
      active: this.formActive,
    };
    this.busy.set(true);
    if (this.isNew()) {
      this.store.create({ ...draft, id: this.formId.trim() }).subscribe({
        next: (r) => {
          this.busy.set(false);
          this.baseline = this.snapshot();
          this.router.navigate(['/admin/services', r.service.id]);
        },
        error: (e) => this.failed(e),
      });
      return;
    }
    this.store.patch(this.id(), draft).subscribe({
      next: (s) => {
        this.busy.set(false);
        this.apply(s);
        this.toast.success(this.translate.instant('adminServices.saved'));
      },
      error: (e) => this.failed(e),
    });
  }

  protected async rotate(): Promise<void> {
    const ok = await this.confirm.ask({
      title: this.translate.instant('adminServices.rotate'),
      message: this.translate.instant('adminServices.rotateConfirm'),
      danger: true,
    });
    if (!ok) return;
    this.busy.set(true);
    this.store.rotateSecret(this.id()).subscribe({
      next: (r) => {
        this.busy.set(false);
        this.secret.set(r.secret);
        // Shown once, at the top; on a narrow page the button is at the foot.
        afterNextRender(() => this.secretBox()?.nativeElement.scrollIntoView({ block: 'center' }), { injector: this.injector });
        this.service.update((s) => (s ? { ...s, secretRotatedAt: r.secretRotatedAt } : s));
      },
      error: (e) => this.failed(e),
    });
  }

  protected grant(): void {
    const email = this.pickedPerson()[0]?.email?.toLowerCase();
    const user = this.usersStore.users().find((u) => u.email.toLowerCase() === email);
    if (!user || !this.pickedRole) return;
    this.setGrant(user.id, this.pickedRole, () => {
      this.pickedPerson.set(NO_ONE);
      this.pickedRole = '';
    });
  }

  protected changeRole(g: ServiceGrant, role: string): void {
    if (!role || role === g.role) return;
    this.setGrant(g.userId, role);
  }

  private setGrant(userId: string, role: string, done?: () => void): void {
    this.busy.set(true);
    this.store.grant(this.id(), userId, role).subscribe({
      next: (saved) => {
        this.busy.set(false);
        this.grants.update((all) => {
          const rest = all.filter((x) => x.userId !== saved.userId);
          return [...rest, saved].sort((a, b) => a.grantedAt.localeCompare(b.grantedAt));
        });
        done?.();
        this.loadEvents();
        this.toast.success(this.translate.instant('adminServices.granted'));
      },
      error: (e) => {
        // The row's select already shows the refused role: redraw it from the list.
        this.grants.update((all) => all.map((x) => x.userId === userId ? { ...x } : x));
        this.failed(e);
      },
    });
  }

  protected async revoke(g: ServiceGrant): Promise<void> {
    const ok = await this.confirm.ask({
      message: this.translate.instant('adminServices.revokeConfirm', { name: g.name || g.userId, service: this.service()?.name }),
      confirmLabel: this.translate.instant('adminServices.revoke'),
      danger: true,
    });
    if (!ok) return;
    this.busy.set(true);
    this.store.revoke(this.id(), g.userId).subscribe({
      next: () => {
        this.busy.set(false);
        this.grants.update((all) => all.filter((x) => x.userId !== g.userId));
        this.loadEvents();
      },
      error: (e) => this.failed(e),
    });
  }

  protected copy(text: string): void {
    copyText(text).then((ok) => {
      if (ok) this.toast.success(this.translate.instant('adminServices.copied'));
    });
  }

  private failed(e: { error?: { code?: string; details?: { role?: string } } }): void {
    this.busy.set(false);
    const code = e?.error?.code ?? '';
    const known = ['invalid_client_id', 'client_id_taken', 'invalid_name', 'invalid_redirect_uri', 'invalid_roles', 'role_in_use', 'unknown_role'];
    const key = known.includes(code) ? 'adminServices.errors.' + code : 'adminServices.errors.generic';
    this.toast.danger(this.translate.instant(key, { role: e?.error?.details?.role ?? '' }));
  }
}
