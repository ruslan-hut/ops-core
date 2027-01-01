import { BreakpointObserver } from '@angular/cdk/layout';
import { toSignal } from '@angular/core/rxjs-interop';
import { AdminDraft } from '../admin/admin-draft';
import { AdminRead, AdminReadComponent } from '../admin/admin-read';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { UsersStore, PatchUserInput } from '../../state/users.store';
import { SessionStore } from '../../state/session.store';
import { TelegramStore } from '../../state/telegram.store';
import { AccessCell, AdminStore } from '../../state/admin.store';
import { map, Observable } from 'rxjs';
import { AuthUser, PaymentRequestAccess, SystemRole, WikiEditorAccess } from '../../shared/models';
import { copyText } from '../../shared/clipboard';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { UserServicesComponent } from '../admin/user-services.component';

type RevealDialog = { email: string; password: string; kind: 'created' | 'reset' };

/**
 * User detail / edit screen at /users/new and /users/:id.
 *
 * Holds every editable concern for one user:
 *   - Identity (name, email)
 *   - Access (system role, org role, process roles)
 *   - Security (reset password)
 *   - Telegram (link state, pause/unlink, the bot link to hand over)
 *   - Danger (delete)
 *
 * Route is gated by systemAdminGuard; the page also fails closed if
 * isSystemAdmin() flips during the session.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-user-detail',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    AdminReadComponent, FormsModule, TranslateModule, DatePipe, RouterLink,
    CardComponent, ButtonComponent, ChipComponent, IconComponent,
    ModalComponent, PageComponent, SectionComponent, FieldHelpDirective, HelpTipComponent, UserServicesComponent
  ],
  template: `
    <ds-page [heading]="isNew() ? ('users.detail.titleNew' | translate) : (form.name || ('users.detail.fallback' | translate))"
             [back]="{ label: 'users.title' | translate, link: '/admin/users', query: listQuery }">

      <op-admin-read [read]="userRead" source="users.title" />

      @if (notFound()) {
        <ds-card padding="md">
          <p class="ud__error">
            <ds-icon name="error" [size]="20" />
            {{ 'users.detail.notFound' | translate }}
          </p>
        </ds-card>
      }

      @if (isNew() && phone()) {
        <p>{{ 'adminRead.desktop' | translate }}</p>
      } @else if (isNew() || (userRead.state() === 'ready' && !notFound())) {
        <div class="ds-form" [attr.inert]="busy() ? '' : null">
        <div class="ds-form__main">
        <!-- Identity -->
        <ds-section [heading]="'users.detail.sections.identity' | translate">
          <ds-card padding="md">
            <div class="ud__field">
              <label class="ud__label">{{ 'team.fields.name' | translate }}</label>
              <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.name" name="nm" />
              <p class="ud__hint">{{ 'users.detail.nameHint' | translate }}</p>
            </div>
            <div class="ud__field">
              <label class="ud__label">{{ 'users.col.email' | translate }}</label>
              <input class="ud__input ds-mono" [value]="form.email" [readonly]="!isNew()"
                     [class.ud__input--readonly]="!isNew()" (input)="onEmailInput($any($event.target).value)" />
              @if (!isNew()) {
                <p class="ud__hint">{{ 'users.detail.emailLocked' | translate }}</p>
              } @else {
                <p class="ud__hint">{{ 'users.detail.emailHint' | translate }}</p>
              }
            </div>
          </ds-card>
        </ds-section>

        <!-- Access -->
        <ds-section [heading]="'users.detail.sections.access' | translate">
          <ds-card padding="md">
            <!-- What the person can open right now, every source counted — the
                 switches below are only part of it. -->
            <op-admin-read [read]="effectiveRead" source="users.detail.effective.label" />
            @if (effective(); as eff) {
              <div class="ud__field">
                <label class="ud__label">{{ 'users.detail.effective.label' | translate }}</label>
                @if (eff.length === 0) {
                  <p class="ud__hint">{{ 'users.detail.effective.none' | translate }}</p>
                } @else {
                  <ul class="ud__eff">
                    @for (e of eff; track e.col) {
                      <li><span class="ud__eff-name">{{ columnName(e.col) }}</span> <span class="ud__eff-via">{{ viaText(e.cell) }}</span></li>
                    }
                  </ul>
                }
                <a class="ud__eff-link" routerLink="/admin/access" [queryParams]="{ view: 'people', q: form.email }">
                  {{ 'users.detail.effective.all' | translate }}
                </a>
              </div>
              <div class="ud__divider"></div>
            }
            <div class="ud__field" [dsFieldHelp]="'fieldHelp.users.systemRole' | translate">
              <label class="ud__label">{{ 'users.col.systemRole' | translate }}<ds-help-tip /></label>
              <div class="ud__radio-row">
                @for (opt of systemRoles; track opt) {
                  <label class="ud__radio">
                    <input [disabled]="phone()" type="radio" name="sys"
                           [value]="opt"
                           [checked]="form.systemRole === opt"
                           (change)="form.systemRole = opt" />
                    <span>{{ ('role.system.' + opt) | translate }}</span>
                  </label>
                }
              </div>
              <p class="ud__hint">{{ 'users.detail.systemRoleHint' | translate }}</p>
            </div>

            <p class="ud__hint">{{ 'users.detail.orgFromOneC' | translate }}</p>

            <div class="ud__divider"></div>

            <!-- Knowledge-graph write grant: who may rewire document / task
                 links, concepts and defects. Explicit by name, never derived
                 from heading a department. -->
            <div class="ud__field" [dsFieldHelp]="'fieldHelp.users.graphEditor' | translate">
              <label class="ud__chip-toggle" [class.ud__chip-toggle--on]="form.graphEditor">
                <input [disabled]="phone()" type="checkbox" class="ud__chip-input"
                       [checked]="form.graphEditor"
                       (change)="form.graphEditor = !form.graphEditor" />
                <ds-icon class="ud__chip-mark" [name]="form.graphEditor ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                <span>{{ 'users.detail.graphEditor.label' | translate }}</span>
                <ds-help-tip />
              </label>
              <p class="ud__hint">{{ 'users.detail.graphEditor.hint' | translate }}</p>
            </div>

            <!-- Process-catalog / responsibility-matrix write grant: import
                 the sheets and edit the catalog and the matrix without being
                 a system admin. -->
            <div class="ud__field" [dsFieldHelp]="'fieldHelp.users.matrixEditor' | translate">
              <label class="ud__chip-toggle" [class.ud__chip-toggle--on]="form.matrixEditor">
                <input [disabled]="phone()" type="checkbox" class="ud__chip-input"
                       [checked]="form.matrixEditor"
                       (change)="form.matrixEditor = !form.matrixEditor" />
                <ds-icon class="ud__chip-mark" [name]="form.matrixEditor ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                <span>{{ 'users.detail.matrixEditor.label' | translate }}</span>
                <ds-help-tip />
              </label>
              <p class="ud__hint">{{ 'users.detail.matrixEditor.hint' | translate }}</p>
            </div>

            <div class="ud__divider"></div>

            <!-- Extra departments. 1C's departments are flat siblings, so
                 nothing in the structure can express "also oversees Sales" or
                 "the CEO sees everything" — it has to be granted here. -->
            <div class="ud__field">
              <label class="ud__label">{{ 'users.detail.extraUnits.label' | translate }}</label>
              <p class="ud__hint">{{ 'users.detail.extraUnits.hint' | translate }}</p>
              <op-admin-read [read]="unitsRead" source="users.detail.extraUnits.label" />
              @if (unitsRead.state() === 'ready' && departments().length === 0) {
                <p class="ud__hint">{{ 'users.detail.extraUnits.noTree' | translate }}</p>
              } @else if (unitsRead.state() === 'ready') {
                <div class="ud__chip-grid">
                  @for (u of departments(); track u.id) {
                    <label class="ud__chip-toggle"
                           [class.ud__chip-toggle--on]="hasExtraUnit(u.id)">
                      <input [disabled]="phone()" type="checkbox" class="ud__chip-input"
                             [checked]="hasExtraUnit(u.id)"
                             (change)="toggleExtraUnit(u.id)" />
                      <ds-icon class="ud__chip-mark" [name]="(hasExtraUnit(u.id)) ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                      <span>{{ u.name }}</span>
                    </label>
                  }
                </div>
                <div class="ud__row ds-hide-phone">
                  <ds-button variant="ghost" size="sm" (click)="grantAllDepartments()">
                    {{ 'users.detail.extraUnits.selectAll' | translate }}
                  </ds-button>
                  @if (form.extraUnits.length > 0) {
                    <ds-button variant="ghost" size="sm" (click)="form.extraUnits = []">
                      {{ 'users.detail.extraUnits.clear' | translate }}
                    </ds-button>
                  }
                </div>
              }
            </div>

            <!-- Payment requests. Applied at once, not with the form: the right
                 has two sources and only the admin's grant can be switched here. -->
            <op-admin-read [read]="paymentRead" source="users.detail.paymentAccess.label" />
            @if (paymentAccess(); as access) {
              <div class="ud__divider"></div>
              <div class="ud__field">
                <label class="ud__label">{{ 'users.detail.paymentAccess.label' | translate }}</label>
                <p class="ud__hint">{{ 'users.detail.paymentAccess.hint' | translate }}</p>
                @if (isSelf()) {
                  <p class="ud__hint">{{ 'users.detail.paymentAccess.selfHint' | translate }}</p>
                }
                <div class="ud__chip-grid">
                  <label class="ud__chip-toggle" [class.ud__chip-toggle--on]="access.granted">
                    <input type="checkbox" class="ud__chip-input"
                           [checked]="access.granted"
                           [disabled]="phone() || paymentAccessBusy() || isSelf()"
                           (change)="togglePaymentGrant($event)" />
                    <ds-icon class="ud__chip-mark" [name]="(access.granted) ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                    <span>{{ (access.granted ? 'users.detail.paymentAccess.granted' : 'users.detail.paymentAccess.grant') | translate }}</span>
                  </label>
                  <label class="ud__chip-toggle" [class.ud__chip-toggle--on]="access.viewAll">
                    <input type="checkbox" class="ud__chip-input"
                           [checked]="access.viewAll"
                           [disabled]="phone() || paymentAccessBusy() || isSelf()"
                           (change)="togglePaymentViewAll($event)" />
                    <ds-icon class="ud__chip-mark" [name]="(access.viewAll) ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                    <span>{{ 'users.detail.paymentAccess.viewAll' | translate }}</span>
                  </label>
                </div>
                @if (access.viewAll) {
                  <p class="ud__hint">{{ 'users.detail.paymentAccess.viewAllHint' | translate }}</p>
                }
                @if (access.fromOneC) {
                  <p class="ud__hint">{{ 'users.detail.paymentAccess.fromOneC' | translate }}</p>
                }
                @if (access.byPosition) {
                  <p class="ud__hint">{{ 'users.detail.paymentAccess.byPosition' | translate }}</p>
                }
                @if (access.grantedBy) {
                  <p class="ud__hint">
                    {{ 'users.detail.paymentAccess.changedBy' | translate: { who: access.grantedBy } }}
                  </p>
                }
                @if (access.log?.length) {
                  <ul class="ud__hint">
                    @for (row of access.log; track row.at) {
                      <li>
                        {{ row.at | date: 'dd.MM.yyyy HH:mm' }} · {{ row.actor }}
                        @if (row.granted !== undefined) {
                          · {{ 'users.detail.paymentAccess.' + (row.granted ? 'logGrantOn' : 'logGrantOff') | translate }}
                        }
                        @if (row.viewAll !== undefined) {
                          · {{ 'users.detail.paymentAccess.' + (row.viewAll ? 'logViewAllOn' : 'logViewAllOff') | translate }}
                        }
                      </li>
                    }
                  </ul>
                }
              </div>
            }

            <!-- Wiki sections: applied at once, like the payment grant. A post
                 never gives it — only this switch. -->
            <op-admin-read [read]="wikiRead" source="users.detail.wikiEditor.label" />
            @if (wikiEditor(); as wiki) {
              <div class="ud__divider"></div>
              <div class="ud__field">
                <label class="ud__label">{{ 'users.detail.wikiEditor.label' | translate }}</label>
                <p class="ud__hint">{{ 'users.detail.wikiEditor.hint' | translate }}</p>
                <div class="ud__chip-grid">
                  <label class="ud__chip-toggle" [class.ud__chip-toggle--on]="wiki.granted">
                    <input type="checkbox" class="ud__chip-input"
                           [checked]="wiki.granted"
                           [disabled]="phone() || wikiEditorBusy()"
                           (change)="toggleWikiEditor($event)" />
                    <ds-icon class="ud__chip-mark" [name]="wiki.granted ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                    <span>{{ (wiki.granted ? 'users.detail.wikiEditor.granted' : 'users.detail.wikiEditor.grant') | translate }}</span>
                  </label>
                </div>
                @if (wiki.grantedBy) {
                  <p class="ud__hint">
                    {{ 'users.detail.wikiEditor.changedBy' | translate: { who: wiki.grantedBy } }}
                    @if (wiki.grantedAt) { · {{ wiki.grantedAt | date: 'dd.MM.yyyy HH:mm' }} }
                  </p>
                }
              </div>
            }
          </ds-card>
        </ds-section>

        <!-- 1C link + merge -->
        @if (!isNew()) {
          <ds-section [heading]="'users.detail.onec.title' | translate">
            <ds-card padding="md">
              <op-admin-read [read]="mergeRead" source="users.title" />
              @if (onecRef()) {
                <div class="ud__row">
                  <ds-chip variant="status" token="done" size="sm">
                    {{ 'users.detail.onec.linked' | translate }}
                  </ds-chip>
                  <span class="ds-mono ud__ref">{{ onecRef() }}</span>
                  <ds-help-tip [text]="'fieldHelp.users.onecRef' | translate" />
                </div>
              } @else {
                <p class="ud__hint">{{ 'users.detail.onec.notLinked' | translate }}</p>

                @if (!phone() && mergeCandidates().length > 0) {
                  <div class="ud__field">
                    <label class="ud__label">{{ 'users.detail.onec.mergeLabel' | translate }}</label>
                    <p class="ud__hint">{{ 'users.detail.onec.mergeHint' | translate }}</p>
                    <select class="ud__select" [(ngModel)]="mergeFromId" name="mergeFrom">
                      <option value="">{{ 'users.detail.onec.pick' | translate }}</option>
                      @for (c of mergeCandidates(); track c.id) {
                        <option [value]="c.id">{{ c.name }} — {{ c.email }}</option>
                      }
                    </select>
                    <div class="ud__row">
                      <ds-button variant="secondary" size="sm"
                                 [disabled]="!mergeFromId || mergeBusy()"
                                 [disabledReason]="!mergeFromId ? ('disabledReason.pickUserFirst' | translate) : null"
                                 (click)="mergeConfirmOpen.set(true)">
                        <ds-icon ds-button-leading name="merge" [size]="18" />
                        {{ 'users.detail.onec.merge' | translate }}
                      </ds-button>
                    </div>
                  </div>
                } @else if (!phone()) {
                  <p class="ud__hint">{{ 'users.detail.onec.noCandidates' | translate }}</p>
                }
              }
            </ds-card>
          </ds-section>
        }

        @if (userId) {
          <op-user-services [userId]="userId" />
        }

        <!-- HR card (Phase H1 + H2). Hidden on /users/new — fill HR
             after the user exists. -->
        @if (!isNew()) {
          <ds-section [heading]="'users.detail.sections.hr' | translate">
            <ds-card padding="md">
              <p class="ud__hint">{{ 'users.detail.hr.intro' | translate }}</p>

              <!-- Personal -->
              <div class="ud__hr-row">
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.birthDate' | translate }}</label>
                  <input class="ud__input" [readonly]="phone()" type="date" [(ngModel)]="form.birthDate" name="bd" />
                  <p class="ud__hint">{{ 'users.detail.hr.birthDateHint' | translate }}</p>
                </div>
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.hireDate' | translate }}</label>
                  <input class="ud__input" [readonly]="phone()" type="date" [(ngModel)]="form.hireDate" name="hd" />
                  <p class="ud__hint">{{ 'users.detail.hr.hireDateHint' | translate }}</p>
                </div>
              </div>

              <!-- Job. Once 1C owns this person, position and department come
                   from the staffing schedule and there is no endpoint that
                   would let this screen change them — so they render as facts,
                   not inputs. The free-text fields stay editable only for
                   accounts 1C doesn't know, which is the one case where nobody
                   else can supply a value. -->
              @if (onecRef()) {
                <dl class="ud__facts">
                  <dt>{{ 'users.detail.hr.position' | translate }}<ds-help-tip [text]="'fieldHelp.users.onecPosition' | translate" /></dt>
                  <dd class="ud__fact-strong">
                    @if (orgPosition()) { {{ orgPosition() }} }
                    @else { <span class="ud__muted">{{ 'users.detail.onec.noPosition' | translate }}</span> }
                  </dd>
                  <dt>{{ 'users.detail.hr.department' | translate }}</dt>
                  <dd class="ud__fact-strong">
                    @if (orgDepartment()) { {{ orgDepartment() }} }
                    @else { <span class="ud__muted">{{ 'users.detail.onec.noPosition' | translate }}</span> }
                  </dd>
                  <!-- Replaces the hand-set "direct manager": the tree already
                       knows who is accountable, and it's what routes a leave
                       request now. -->
                  <dt>{{ 'users.detail.hr.chief' | translate }}<ds-help-tip [text]="'fieldHelp.users.chief' | translate" /></dt>
                  <dd class="ud__fact-strong">
                    @if (chiefName()) { {{ chiefName() }} }
                    @else { <span class="ud__muted">{{ 'users.detail.hr.chiefNone' | translate }}</span> }
                  </dd>
                </dl>

                <!-- Secondary posts. Only rendered when there's more than
                     one, since a single post is already shown above. -->
                @if (secondaryPosts().length > 0) {
                  <div class="ud__field">
                    <label class="ud__label">{{ 'users.detail.hr.secondaryRoles' | translate }}</label>
                    <div class="ud__posts">
                      @for (p of secondaryPosts(); track p.positionId) {
                        <ds-chip variant="neutral" size="sm">
                          {{ p.positionName }}
                          @if (p.departmentName) {
                            <span class="ud__muted"> · {{ p.departmentName }}</span>
                          }
                        </ds-chip>
                      }
                    </div>
                    <p class="ud__hint">{{ 'users.detail.hr.secondaryRolesHint' | translate }}</p>
                  </div>
                }
                <p class="ud__hint">{{ 'users.detail.onec.orgHint' | translate }}</p>
              } @else {
                <div class="ud__hr-row">
                  <div class="ud__field">
                    <label class="ud__label">{{ 'users.detail.hr.position' | translate }}</label>
                    <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.position" name="pos"
                           [placeholder]="'users.detail.hr.positionPlaceholder' | translate" />
                    <p class="ud__hint">{{ 'users.detail.hr.positionHint' | translate }}</p>
                  </div>
                  <div class="ud__field">
                    <label class="ud__label">{{ 'users.detail.hr.department' | translate }}</label>
                    <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.department" name="dept"
                           [placeholder]="'users.detail.hr.departmentPlaceholder' | translate" />
                    <p class="ud__hint">{{ 'users.detail.hr.departmentHint' | translate }}</p>
                  </div>
                </div>
              }


              <div class="ud__field">
                <label class="ud__label">{{ 'users.detail.hr.contractType' | translate }}</label>
                <select [disabled]="phone()" class="ud__input" [(ngModel)]="form.contractType" name="ct">
                  @for (opt of contractTypes; track opt.code) {
                    <option [value]="opt.code">{{ opt.labelKey | translate }}</option>
                  }
                </select>
                <p class="ud__hint">{{ 'users.detail.hr.contractHint' | translate }}</p>
              </div>

              <!-- Contact -->
              <div class="ud__hr-row">
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.phone' | translate }}</label>
                  <input class="ud__input ds-mono" [readonly]="phone()" [(ngModel)]="form.phone" name="ph"
                         [placeholder]="'users.detail.hr.phonePlaceholder' | translate" />
                  <p class="ud__hint">{{ 'users.detail.hr.phoneHint' | translate }}</p>
                </div>
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.address' | translate }}</label>
                  <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.address" name="addr"
                         [placeholder]="'users.detail.hr.addressPlaceholder' | translate" />
                  <p class="ud__hint">{{ 'users.detail.hr.addressHint' | translate }}</p>
                </div>
              </div>

              <!-- Emergency contact -->
              <div class="ud__hr-eyebrow ds-caption">{{ 'users.detail.hr.emergency' | translate }}</div>
              <p class="ud__hint">{{ 'users.detail.hr.emergencyHint' | translate }}</p>
              <div class="ud__hr-row">
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.emergencyName' | translate }}</label>
                  <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.emergencyName" name="ename" />
                </div>
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.emergencyPhone' | translate }}</label>
                  <input class="ud__input ds-mono" [readonly]="phone()" [(ngModel)]="form.emergencyPhone" name="ephone"
                         [placeholder]="'users.detail.hr.emergencyPhonePlaceholder' | translate" />
                </div>
                <div class="ud__field">
                  <label class="ud__label">{{ 'users.detail.hr.emergencyRelation' | translate }}</label>
                  <input class="ud__input" [readonly]="phone()" [(ngModel)]="form.emergencyRelation" name="erel"
                         [placeholder]="'users.detail.hr.emergencyRelationPlaceholder' | translate" />
                </div>
              </div>

            </ds-card>
          </ds-section>
        }

        </div>

        <div class="ds-form__side">
        <!-- Security -->
        <ds-section class="ds-hide-phone" [heading]="'users.detail.sections.security' | translate">
          <ds-card padding="md">
            @if (isNew()) {
              <div class="ud__field">
                <label class="ud__label">{{ 'users.detail.initialPassword' | translate }}</label>
                <input class="ud__input"
                       type="text"
                       autocomplete="new-password"
                       [(ngModel)]="form.password"
                       name="pw"
                       [placeholder]="'users.passwordPlaceholder' | translate" />
                <p class="ud__hint">{{ 'users.passwordHint' | translate }}</p>
              </div>
            } @else {
              <p class="ud__copy">{{ 'users.detail.resetExplain' | translate }}</p>
              <ds-button variant="secondary" size="sm" (click)="askResetPassword()">
                <ds-icon ds-button-leading name="lock_reset" [size]="16" />
                {{ 'users.resetPassword' | translate }}
              </ds-button>
              <p class="ud__copy">{{ 'users.detail.revokeExplain' | translate }}</p>
              <ds-button variant="secondary" size="sm" (click)="revokeSessions()">
                <ds-icon ds-button-leading name="logout" [size]="16" />
                {{ 'users.revokeSessions' | translate }}
              </ds-button>
            }
          </ds-card>
        </ds-section>

        <!-- Telegram -->
        @if (!isNew()) {
          <ds-section [heading]="'users.detail.sections.telegram' | translate">
            <ds-card padding="md">
              @if (!telegramChatId()) {
                <p class="ud__copy ud__muted">
                  <ds-icon name="link_off" [size]="18" />
                  {{ 'users.detail.telegram.notLinked' | translate }}
                </p>
                @if (tg.data()?.enabled) {
                  <p class="ud__hint">{{ 'users.detail.telegram.howToLinkBot' | translate }}</p>
                  <div class="ud__tg-row">
                    <code class="ud__tg-id ds-mono">{{ tg.data()?.link }}</code>
                    <ds-button variant="secondary" size="sm" (click)="copyBotLink()">
                      <ds-icon ds-button-leading name="content_copy" [size]="16" />
                      {{ 'users.detail.telegram.copyLink' | translate }}
                    </ds-button>
                  </div>
                } @else {
                  <p class="ud__hint">{{ 'users.detail.telegram.botDisabled' | translate }}</p>
                }
              } @else {
                <div class="ud__field" [dsFieldHelp]="'fieldHelp.users.telegramChatId' | translate">
                  <label class="ud__label">{{ 'users.detail.telegram.chatId' | translate }}<ds-help-tip /></label>
                  <div class="ud__tg-row">
                    <code class="ud__tg-id ds-mono">{{ telegramChatId() }}</code>
                    @if (telegramUsername()) {
                      <code class="ud__tg-id ds-mono">&#64;{{ telegramUsername() }}</code>
                    }
                    <span class="ud__tg-state"
                          [class.ud__tg-state--paused]="telegramPaused()">
                      <ds-icon
                        [name]="telegramPaused() ? 'pause_circle' : 'check_circle'"
                        [size]="16" />
                      {{ (telegramPaused() ? 'users.detail.telegram.paused' : 'users.detail.telegram.active') | translate }}
                    </span>
                  </div>
                  <p class="ud__hint">
                    {{ (telegramPaused()
                          ? 'users.detail.telegram.pausedHint'
                          : 'users.detail.telegram.activeHint') | translate }}
                  </p>
                </div>
                <div class="ud__tg-actions ds-hide-phone">
                  @if (telegramPaused()) {
                    <ds-button variant="secondary" size="sm"
                               (click)="setTelegramPaused(false)" [loading]="tgBusy()">
                      <ds-icon ds-button-leading name="play_arrow" [size]="16" />
                      {{ 'users.detail.telegram.resume' | translate }}
                    </ds-button>
                  } @else {
                    <ds-button variant="secondary" size="sm"
                               (click)="setTelegramPaused(true)" [loading]="tgBusy()">
                      <ds-icon ds-button-leading name="pause" [size]="16" />
                      {{ 'users.detail.telegram.pause' | translate }}
                    </ds-button>
                  }
                  <ds-button variant="danger" size="sm"
                             (click)="askUnlinkTelegram()" [disabled]="tgBusy()">
                    <ds-icon ds-button-leading name="link_off" [size]="16" />
                    {{ 'users.detail.telegram.unlink' | translate }}
                  </ds-button>
                </div>
              }
            </ds-card>
          </ds-section>
        }

        <!-- Danger zone -->
        @if (!isNew() && !phone()) {
          <ds-section [heading]="'users.detail.sections.danger' | translate">
            <ds-card padding="md">
              <p class="ud__copy ud__muted">{{ 'users.detail.deleteExplain' | translate }}</p>
              <ds-button variant="danger" size="sm" [disabled]="writing()" (click)="askDelete()">
                <ds-icon ds-button-leading name="delete" [size]="16" />
                {{ 'users.detail.delete' | translate }}
              </ds-button>
            </ds-card>
          </ds-section>
        }

        <div class="ds-form__bar ds-hide-phone">
          <ds-button variant="ghost" (click)="back()" [disabled]="busy()">
            {{ 'common.cancel' | translate }}
          </ds-button>
          <ds-button variant="primary" (click)="save()" [loading]="busy()" [disabled]="!canSave()" [disabledReason]="('disabledReason.nameEmailRequired' | translate)">
            <ds-icon ds-button-leading name="save" [size]="18" />
            @if (isNew()) { {{ 'users.detail.create' | translate }} }
            @else         { {{ 'users.detail.save' | translate }} }
          </ds-button>
        </div>
        </div>
        </div>
      }
    </ds-page>

    <!-- Reset-password reveal modal -->
    <ds-modal [open]="!!revealDialog()" size="sm" [closeOnScrim]="false" (closed)="dismissReveal()">
      @if (revealDialog(); as d) {
        <div class="ds-modal__header">
          <div>
            <div class="ds-caption">{{ 'users.reveal.eyebrow' | translate }}</div>
            <h2 class="ds-h2" style="margin: 0.125rem 0 0;">
              {{ (d.kind === 'created' ? 'users.reveal.titleCreated' : 'users.reveal.titleReset') | translate }}
            </h2>
          </div>
          <ds-button variant="ghost" size="sm" [ariaLabel]="'common.close' | translate" (click)="dismissReveal()">
            <ds-icon name="close" [size]="18" />
          </ds-button>
        </div>
        <div class="ds-modal__body">
          <p class="ds-body" style="margin: 0 0 0.75rem; color: var(--text-secondary);">
            {{ 'users.reveal.body' | translate: { email: d.email } }}
          </p>
          <div class="ud__reveal-row">
            <code class="ud__reveal-pw ds-mono">{{ d.password }}</code>
            <ds-button variant="secondary" size="sm" (click)="copy(d.password)">
              <ds-icon ds-button-leading name="content_copy" [size]="16" />
              {{ 'common.copy' | translate }}
            </ds-button>
          </div>
          <p class="ud__hint">
            <ds-icon name="warning" [size]="14" />
            {{ 'users.reveal.warning' | translate }}
          </p>
        </div>
        <div class="ds-modal__footer">
          <ds-button variant="primary" size="sm" (click)="dismissReveal()">
            {{ 'common.close' | translate }}
          </ds-button>
        </div>
      }
    </ds-modal>

    <!-- Reset confirm modal -->
    <!-- Merge is not reversible by a button, so it gets a deliberate step. -->
    <ds-modal [open]="mergeConfirmOpen()" size="sm"
              [ariaLabel]="'users.detail.onec.merge' | translate"
              (closed)="mergeConfirmOpen.set(false)">
      <div class="ud__modal">
        <h2 class="ds-h3">{{ 'users.detail.onec.confirmTitle' | translate }}</h2>
        <p class="ud__modal-body">{{ 'users.detail.onec.confirmBody' | translate }}</p>
        <div class="ud__modal-actions">
          <ds-button variant="ghost" size="sm" (click)="mergeConfirmOpen.set(false)">
            {{ 'common.cancel' | translate }}
          </ds-button>
          <ds-button variant="primary" size="sm" [disabled]="mergeBusy()" (click)="confirmMerge()">
            {{ 'users.detail.onec.merge' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>

    <ds-modal [open]="resetConfirmOpen()" size="sm" (closed)="resetConfirmOpen.set(false)">
      <div class="ds-modal__header">
        <h2 class="ds-h3" style="margin: 0;">
          {{ 'users.resetConfirm.title' | translate: { email: form.email } }}
        </h2>
      </div>
      <div class="ds-modal__body">
        <p class="ud__hint">
          <ds-icon name="warning" [size]="14" />
          {{ 'users.resetConfirm.warning' | translate }}
        </p>
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" size="sm" (click)="resetConfirmOpen.set(false)" [disabled]="resetBusy()">
          {{ 'common.cancel' | translate }}
        </ds-button>
        <ds-button variant="danger" size="sm" (click)="confirmResetPassword()" [loading]="resetBusy()">
          <ds-icon ds-button-leading name="lock_reset" [size]="16" />
          {{ 'users.resetConfirm.submit' | translate }}
        </ds-button>
      </div>
    </ds-modal>

    <!-- Unlink Telegram confirm modal -->
    <ds-modal [open]="unlinkConfirmOpen()" size="sm" (closed)="unlinkConfirmOpen.set(false)">
      <div class="ds-modal__header">
        <h2 class="ds-h3" style="margin: 0;">
          {{ 'users.detail.telegram.unlinkConfirmTitle' | translate: { email: form.email } }}
        </h2>
      </div>
      <div class="ds-modal__body">
        <p class="ud__copy">{{ 'users.detail.telegram.unlinkConfirmBody' | translate }}</p>
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" size="sm" (click)="unlinkConfirmOpen.set(false)" [disabled]="tgBusy()">
          {{ 'common.cancel' | translate }}
        </ds-button>
        <ds-button variant="danger" size="sm" (click)="confirmUnlinkTelegram()" [loading]="tgBusy()">
          <ds-icon ds-button-leading name="link_off" [size]="16" />
          {{ 'users.detail.telegram.unlink' | translate }}
        </ds-button>
      </div>
    </ds-modal>

    <!-- Delete confirm modal -->
    <ds-modal [open]="deleteConfirmOpen()" size="sm" (closed)="deleteConfirmOpen.set(false)">
      <div class="ds-modal__header">
        <h2 class="ds-h3" style="margin: 0;">
          {{ 'users.detail.deleteConfirmTitle' | translate: { email: form.email } }}
        </h2>
      </div>
      <div class="ds-modal__body">
        <p class="ud__copy">{{ 'users.detail.deleteConfirmBody' | translate }}</p>
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" size="sm" (click)="deleteConfirmOpen.set(false)" [disabled]="busy()">
          {{ 'common.cancel' | translate }}
        </ds-button>
        <ds-button variant="danger" size="sm" (click)="confirmDelete()" [loading]="busy()">
          <ds-icon ds-button-leading name="delete" [size]="16" />
          {{ 'users.detail.delete' | translate }}
        </ds-button>
      </div>
    </ds-modal>
  `,
  styles: [`
    .ud__muted { color: var(--text-muted); }
    /* Read-only fact pairs. These carry the answers a reader opens the HR card
       for, so the value is set heavier than the label rather than the usual
       muted-metadata treatment. */
    .ud__facts {
      display: grid; grid-template-columns: auto 1fr;
      gap: 0.5rem 1rem; margin: 0.75rem 0 0; font-size: 0.875rem;
      align-items: baseline;
    }
    .ud__facts dt { color: var(--text-secondary); }
    .ud__facts dd { margin: 0; color: var(--text-primary); }
    .ud__fact-strong {
      font-family: var(--font-display);
      font-weight: 600; font-size: 1rem;
    }
    .ud__posts { display: flex; flex-wrap: wrap; gap: 0.375rem; }
    .ud__error {
      display: flex; align-items: center; gap: 0.5rem;
      color: var(--status-blocked-fg); margin: 0;
    }

    .ud__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .ud__field + .ud__field { margin-top: 1rem; }
    .ud__label { font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .ud__input {
      height: 38px;
      padding: 0 0.625rem;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      color: var(--text-primary);
      font: inherit; font-size: 0.875rem;
    }
    .ud__input:focus { outline: 2px solid var(--accent); outline-offset: 0; }
    .ud__input--readonly { background: var(--surface-sunken); color: var(--text-muted); }
    .ud__eff { list-style: none; margin: 0.25rem 0 0.5rem; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; font-size: 0.8125rem; }
    .ud__eff-name { font-weight: 600; color: var(--text-primary); }
    .ud__eff-via { margin-left: 0.375rem; color: var(--text-muted); }
    .ud__eff-link { display: inline-block; color: var(--accent); font-size: 0.8125rem; }
    .ud__hint {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-size: 0.75rem; color: var(--text-muted); margin: 0;
    }
    .ud__copy { font-size: 0.875rem; color: var(--text-secondary); margin: 0 0 0.625rem; }
    ds-button + .ud__copy { margin-top: 1rem; }
    .ud__divider { height: 1.25rem; }

    /* HR card layout — multi-column grid for paired fields, eyebrow
       caption to break up the section into Personal / Contact /
       Emergency / Banking sub-blocks. */
    .ud__hr-row {
      display: grid; gap: 0.625rem;
      grid-template-columns: 1fr;
    }
    @media (min-width: 640px) {
      .ud__hr-row { grid-template-columns: repeat(2, 1fr); }
    }
    .ud__hr-row:has(> .ud__field:nth-child(3)) { grid-template-columns: repeat(auto-fit, minmax(min(12rem, 100%), 1fr)); }
    .ud__hr-row .ud__field { margin-top: 0; }
    .ud__hr-row + .ud__hr-row,
    .ud__hr-row + .ud__field,
    .ud__field + .ud__hr-row {
      margin-top: 1rem;
    }
    .ud__hr-eyebrow {
      margin-top: 1.25rem;
      padding-top: 0.875rem;
      border-top: 1px solid var(--border-subtle);
      color: var(--text-muted);
    }
    .ud__hr-eyebrow + .ud__hint { margin-top: 0.25rem; margin-bottom: 0.25rem; }

    .ud__radio-row { display: flex; gap: 1rem; flex-wrap: wrap; }
    .ud__radio {
      display: inline-flex; align-items: center; gap: 0.375rem;
      cursor: pointer; font-size: 0.875rem; color: var(--text-primary);
    }
    .ud__radio input { accent-color: var(--accent); }

    .ud__chip-grid {
      display: flex; flex-wrap: wrap; gap: 0.375rem;
    }
    /* A chip toggle is a checkbox: the box icon says on or off, and "on" is
       a solid fill, so a card never reads as granted when it is not. */
    .ud__chip-toggle {
      position: relative;
      display: inline-flex; align-items: center; gap: 0.375rem;
      align-self: flex-start;
      min-height: 32px;
      padding: 0.25rem 0.75rem 0.25rem 0.5rem;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-pill);
      background: var(--surface-raised);
      cursor: pointer;
      font-size: 0.8125rem;
      color: var(--text-primary);
      transition: all var(--motion-fast) var(--motion-ease);
    }
    .ud__chip-toggle:hover { border-color: var(--accent); }
    .ud__chip-mark { color: var(--text-muted); flex: none; }
    .ud__chip-toggle--on {
      background: var(--accent);
      border-color: var(--accent);
      color: var(--accent-fg);
      font-weight: 500;
    }
    .ud__chip-toggle--on .ud__chip-mark { color: inherit; }
    .ud__chip-toggle:focus-within {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    /* Disabled and granted keeps its fill — dimming accent-on-accent loses
       contrast; the cursor and the steady border say it can't be changed. */
    .ud__chip-toggle:has(.ud__chip-input:disabled) { cursor: not-allowed; }
    .ud__chip-toggle:not(.ud__chip-toggle--on):has(.ud__chip-input:disabled) { opacity: 0.6; }
    .ud__chip-toggle:has(.ud__chip-input:disabled):hover { border-color: var(--border-strong); }
    .ud__chip-toggle--on:has(.ud__chip-input:disabled):hover { border-color: var(--accent); }
    .ud__chip-input { position: absolute; opacity: 0; pointer-events: none; }

    .ud__reveal-row {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--surface-sunken);
      border: 1px dashed var(--border-strong);
      border-radius: var(--radius-md);
    }
    .ud__reveal-pw {
      flex: 1;
      font-size: 1rem; letter-spacing: 0.04em;
      color: var(--text-primary); word-break: break-all; user-select: all;
    }

    .ud__tg-row {
      display: flex; align-items: center; gap: 0.625rem; flex-wrap: wrap;
    }
    .ud__tg-id {
      padding: 0.25rem 0.5rem;
      background: var(--surface-sunken);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      font-size: 0.875rem; color: var(--text-primary); user-select: all;
    }
    .ud__tg-state {
      display: inline-flex; align-items: center; gap: 0.25rem;
      font-size: 0.8125rem; color: var(--status-done-fg);
    }
    .ud__tg-state--paused { color: var(--text-muted); }
    .ud__tg-actions {
      display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap;
      margin-top: 0.875rem;
    }
  `]
})
export class UserDetailComponent implements OnInit {
  private readonly users = inject(UsersStore);
  private readonly session = inject(SessionStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);
  protected readonly tg = inject(TelegramStore);
  private readonly translate = inject(TranslateService);

  readonly systemRoles: SystemRole[] = ['admin', 'user', 'agent'];

  protected readonly phone = toSignal(inject(BreakpointObserver).observe('(max-width: 767.98px)').pipe(map((v) => v.matches)), { initialValue: true });
  protected readonly listQuery = Object.fromEntries(['q', 'show', 'sort', 'dir']
    .map((key) => [key, this.route.snapshot.queryParamMap.get(key)]).filter(([, value]) => value !== null));
  protected readonly mergeRead = new AdminRead();
  protected readonly userRead = new AdminRead();
  protected readonly unitsRead = new AdminRead();
  protected readonly effectiveRead = new AdminRead();
  protected readonly paymentRead = new AdminRead();
  protected readonly wikiRead = new AdminRead();
  protected readonly busy = signal(false);
  protected readonly resetBusy = signal(false);
  protected readonly notFound = signal(false);
  protected readonly resetConfirmOpen = signal(false);
  protected readonly deleteConfirmOpen = signal(false);
  protected readonly unlinkConfirmOpen = signal(false);
  protected readonly tgBusy = signal(false);
  protected readonly paymentAccess = signal<PaymentRequestAccess | null>(null);
  protected readonly paymentAccessBusy = signal(false);
  protected readonly wikiEditor = signal<WikiEditorAccess | null>(null);
  /** The person's row of the access matrix, in column order; null hides it. */
  protected readonly effective = signal<{ col: string; cell: AccessCell }[] | null>(null);
  private readonly adminStore = inject(AdminStore);
  protected readonly wikiEditorBusy = signal(false);
  protected readonly telegramChatId = signal<string>('');
  protected readonly telegramPaused = signal<boolean>(false);
  protected readonly telegramUsername = signal<string>('');
  protected readonly revealDialog = signal<RevealDialog | null>(null);
  protected readonly mergeConfirmOpen = signal(false);
  protected readonly mergeBusy = signal(false);
  protected mergeFromId = '';

  /** Only departments are grantable. Granting a single position would give
   *  authority over one post rather than a team, which isn't a thing anyone
   *  needs — and each grant expands to its subtree anyway, so picking the
   *  department already covers its positions. */
  protected readonly departments = computed(() =>
    this.users.orgUnits().filter((u) => u.kind === 'department'));

  protected readonly onecRef = computed(() =>
    this.users.users().find((u) => u.id === this.userId)?.onecRef ?? '');

  /** Position and department as 1C has them. Read-only by design: the org tree
   *  is 1C-owned, so there is no endpoint that would let this screen change
   *  them. Empty means the person has no actual assignment — see the
   *  `unassigned_employee` row on the integrations screen. */
  protected readonly orgPosition = computed(() =>
    this.users.users().find((u) => u.id === this.userId)?.positionName ?? '');

  protected readonly orgDepartment = computed(() =>
    this.users.users().find((u) => u.id === this.userId)?.departmentName ?? '');

  /** Who the tree holds accountable for this person. Read-only, and the reason
   *  the hand-set "direct manager" field is gone: vacation routing reads the
   *  tree now, so a second, divergent answer was worse than none. */
  protected readonly chiefName = computed(() =>
    this.users.users().find((u) => u.id === this.userId)?.chiefName ?? '');

  /** Secondary posts — roles held alongside the primary one. */
  protected readonly secondaryPosts = computed(() =>
    (this.users.users().find((u) => u.id === this.userId)?.posts ?? [])
      .filter((p) => p.secondary));

  /** Accounts 1C created that could be this person under another address.
   *  Only 1C-linked rows qualify — merging an unlinked account would move
   *  nothing. Self is excluded. */
  protected readonly mergeCandidates = computed(() =>
    this.users.users().filter((u) => u.id !== this.userId && !!u.onecRef));

  protected hasExtraUnit(id: string): boolean {
    return this.form.extraUnits.includes(id);
  }

  protected toggleExtraUnit(id: string): void {
    this.form.extraUnits = this.hasExtraUnit(id)
      ? this.form.extraUnits.filter((u) => u !== id)
      : [...this.form.extraUnits, id];
  }

  /** The CEO case: every department at once. */
  protected grantAllDepartments(): void {
    this.form.extraUnits = this.departments().map((u) => u.id);
  }

  protected confirmMerge(): void {
    if (!this.userId || !this.mergeFromId) return;
    this.mergeBusy.set(true);
    this.users.merge(this.userId, this.mergeFromId).subscribe({
      next: () => {
        this.mergeBusy.set(false);
        this.mergeConfirmOpen.set(false);
        this.mergeFromId = '';
        this.toast.success(this.translate.instant('users.detail.onec.merged'));
        this.mergeRead.load(() => this.users.load(), () => {
          if (this.userId) this.loadEffective(this.userId);
        });
      },
      error: (err) => {
        this.mergeBusy.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }

  // Mutable form state. ngModel-bound; signals only used for UI flags.
  protected userId: string | null = null;
  protected form = {
    email: '',
    name: '',
    systemRole: 'user' as SystemRole,
    extraUnits: [] as string[],
    graphEditor: false,
    matrixEditor: false,
    password: '',
    // HR card (Phase H1 + H2)
    birthDate: '',
    hireDate: '',
    position: '',
    department: '',
    phone: '',
    contractType: '',
    address: '',
    emergencyName: '',
    emergencyPhone: '',
    emergencyRelation: '',
  };

  private baseline = JSON.stringify(this.form);
  protected readonly writing = computed(() => this.busy() || this.resetBusy() || this.mergeBusy() ||
    this.tgBusy() || this.paymentAccessBusy() || this.wikiEditorBusy());
  protected readonly guard = new AdminDraft(
    () => JSON.stringify(this.form) !== this.baseline,
    this.writing,
  );

  /** Contract-type select options. Codes are stored as-is in the DB;
   *  the i18n keys are resolved at render time so adding a new code
   *  only needs the en/uk pair plus an entry here. */
  protected readonly contractTypes = [
    { code: '', labelKey: 'users.detail.hr.contract.empty' },
    { code: 'fop_3', labelKey: 'users.detail.hr.contract.fop3' },
    { code: 'fop_2', labelKey: 'users.detail.hr.contract.fop2' },
    { code: 'gpa', labelKey: 'users.detail.hr.contract.gpa' },
    { code: 'employment', labelKey: 'users.detail.hr.contract.employment' },
    { code: 'other', labelKey: 'users.detail.hr.contract.other' },
  ];

  protected isNew(): boolean { return this.userId === null; }
  /** One's own access to payment requests is switched by another admin. */
  protected isSelf(): boolean { return !!this.userId && this.userId === this.session.user()?.id; }

  /** The t.me link an admin can paste to someone who hasn't linked yet. */
  protected copyBotLink(): void {
    const link = this.tg.data()?.link;
    if (!link) return;
    copyText(link).then((ok) => {
      if (ok) this.toast.success(this.translate.instant('telegram.connect.copied'));
    });
  }

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  ngOnInit(): void {
    this.unitsRead.load(() => this.users.loadOrgUnits(), () => {});
    this.tg.ensureLoaded();

    const id = this.route.snapshot.paramMap.get('id');
    if (id == null) {
      // /users/new
      this.userId = null;
      return;
    }
    this.userId = id;
    this.userRead.load(() => this.users.load(), () => {
      const u = this.users.byId(id);
      if (!u) {
        this.notFound.set(true);
        return;
      }
      this.hydrateForm(u);
      this.baseline = JSON.stringify(this.form);
      this.paymentRead.load(() => this.users.paymentRequestAccess(id), (access) => this.paymentAccess.set(access));
      this.wikiRead.load(() => this.users.wikiEditor(id), (wiki) => this.wikiEditor.set(wiki));
      this.loadEffective(id);
    });
  }

  private loadEffective(id: string): void {
    this.effective.set(null);
    this.effectiveRead.load(() => this.adminStore.loadAccess(), (m) => {
      const row = m.people.find((p) => p.id === id);
      this.effective.set(row ? m.columns.filter((c) => row.access[c]).map((c) => ({ col: c, cell: row.access[c] })) : []);
    });
  }

  protected columnName(col: string): string {
    const key = 'accessSections.names.' + col;
    const name = this.translate.instant(key);
    return name === key ? this.translate.instant('adminAccess.names.' + col) : name;
  }

  protected viaText(cell: AccessCell): string {
    return cell.via.map((v) => {
      const label = this.translate.instant('adminAccess.via.' + v);
      if (v !== 'unit' || !cell.unit) return label;
      return label + ': ' + (this.users.orgUnits().find((u) => u.id === cell.unit)?.name ?? cell.unit);
    }).join(', ');
  }

  protected toggleWikiEditor(event: Event): void {
    const id = this.userId;
    if (!id || this.phone()) return;
    const input = event.target as HTMLInputElement;
    this.wikiEditorBusy.set(true);
    this.users.setWikiEditor(id, input.checked).subscribe({
      next: (w) => {
        this.wikiEditor.set(w);
        this.loadEffective(id);
        this.wikiEditorBusy.set(false);
      },
      error: () => {
        this.wikiEditorBusy.set(false);
        input.checked = !input.checked;
        this.toast.danger(this.translate.instant('users.detail.wikiEditor.saveFailed'));
      },
    });
  }

  protected togglePaymentGrant(event: Event): void {
    const id = this.userId;
    if (!id || this.phone()) return;
    const input = event.target as HTMLInputElement;
    this.applyPaymentAccess(input, this.users.setPaymentRequestGrant(id, input.checked));
  }

  protected togglePaymentViewAll(event: Event): void {
    const id = this.userId;
    if (!id || this.phone()) return;
    const input = event.target as HTMLInputElement;
    this.applyPaymentAccess(input, this.users.setPaymentRequestViewAll(id, input.checked));
  }

  private applyPaymentAccess(input: HTMLInputElement, change: Observable<PaymentRequestAccess>): void {
    this.paymentAccessBusy.set(true);
    change.subscribe({
      next: (access) => {
        this.paymentAccess.set(access);
        if (this.userId) this.loadEffective(this.userId);
        this.paymentAccessBusy.set(false);
      },
      error: () => {
        this.paymentAccessBusy.set(false);
        // The browser already flipped the box and the signal did not change, so
        // no render would put it back.
        input.checked = !input.checked;
        this.toast.danger(this.translate.instant('users.detail.paymentAccess.saveFailed'));
      },
    });
  }

  private hydrateForm(u: AuthUser): void {
    this.form = {
      email: u.email,
      name: u.name,
      systemRole: u.systemRole,
      extraUnits: [...(u.extraUnits ?? [])],
      graphEditor: u.graphEditor === true,
      matrixEditor: u.matrixEditor === true,
      password: '',
      birthDate: this.toInputDate(u.birthDate),
      hireDate: this.toInputDate(u.hireDate),
      position: u.position ?? '',
      department: u.department ?? '',
      phone: u.phone ?? '',
      contractType: u.contractType ?? '',
      address: u.address ?? '',
      emergencyName: u.emergencyName ?? '',
      emergencyPhone: u.emergencyPhone ?? '',
      emergencyRelation: u.emergencyRelation ?? '',
    };
    this.telegramChatId.set(u.telegramChatId ?? '');
    this.telegramUsername.set(u.telegramUsername ?? '');
    this.telegramPaused.set(!!u.telegramPaused);
  }

  /** Backend dates can come back as either YYYY-MM-DD or full RFC3339;
   *  HTML <input type="date"> expects YYYY-MM-DD. Normalise here so
   *  ngModel binding always shows the date even if a value originally
   *  arrived with a TZ. */
  private toInputDate(s?: string): string {
    if (!s) return '';
    // Take just the calendar part — works for both shapes.
    return s.length >= 10 ? s.slice(0, 10) : s;
  }

  protected onEmailInput(v: string): void {
    if (this.isNew()) this.form.email = v.trim();
  }

  protected canSave(): boolean {
    if (!this.form.name.trim()) return false;
    if (this.isNew() && !this.form.email.trim()) return false;
    return true;
  }

  protected back(): void { this.router.navigate(['/admin/users'], { queryParams: this.listQuery }); }

  protected save(): void {
    if (this.phone() || this.busy() || !this.canSave()) return;
    this.busy.set(true);
    if (this.isNew()) {
      this.users.create({
        email: this.form.email.trim().toLowerCase(),
        name: this.form.name.trim(),
        systemRole: this.form.systemRole,
        password: this.form.password.trim() || undefined,
        department: this.form.department.trim(),
      }).subscribe({
        next: (u) => {
          this.busy.set(false);
          this.baseline = JSON.stringify(this.form);
          if (u.generatedPassword) {
            this.revealDialog.set({ email: u.email, password: u.generatedPassword, kind: 'created' });
          } else {
            this.toast.success(this.translate.instant('users.created'));
            this.back();
          }
          // Deliberately not adopting u.id here: that would flip isNew(),
          // re-render /users/new as an edit form behind the reveal modal and
          // make the next save a PATCH. dismissReveal() leaves the page.
        },
        error: (err) => {
          this.busy.set(false);
          this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
        }
      });
      return;
    }
    if (!this.userId) { this.busy.set(false); return; }
    const patch: PatchUserInput = {
      name: this.form.name.trim(),
      systemRole: this.form.systemRole,
      extraUnits: this.form.extraUnits,
      graphEditor: this.form.graphEditor,
      matrixEditor: this.form.matrixEditor,
      // HR fields. We always send these — backend treats omitted vs.
      // empty string differently (omitted = no-op, empty = clear), so
      // sending the full set lets the user "clear" any field by
      // deleting its value in the form. The server is the authority
      // on permission: non-admin callers will be rejected upstream.
      birthDate: this.form.birthDate || '',
      hireDate: this.form.hireDate || '',
      phone: this.form.phone.trim(),
      contractType: this.form.contractType,
      address: this.form.address.trim(),
      emergencyName: this.form.emergencyName.trim(),
      emergencyPhone: this.form.emergencyPhone.trim(),
      emergencyRelation: this.form.emergencyRelation.trim(),
    };
    // Position and department are 1C-owned once the person is linked, and the
    // form shows no inputs for them in that case — so they're omitted rather
    // than echoed back. Omitted and empty string mean different things to the
    // handler (no-op vs. clear), which is exactly why this can't just send "".
    if (!this.onecRef()) {
      patch.position = this.form.position.trim();
      patch.department = this.form.department.trim();
    }
    this.users.patch(this.userId, patch).subscribe({
      next: (u) => {
        this.busy.set(false);
        this.baseline = JSON.stringify(this.form);
        this.loadEffective(u.id);
        // If the user just edited themselves, refresh the session so the
        // new claims take effect on the next API call without a re-login.
        if (this.session.user()?.id === u.id) this.session.updateUser(u);
        this.toast.success(this.translate.instant('users.detail.saved'));
      },
      error: (err) => {
        this.busy.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }

  protected askResetPassword(): void {
    if (!this.userId) return;
    this.resetConfirmOpen.set(true);
  }

  protected confirmResetPassword(): void {
    if (!this.userId || this.resetBusy()) return;
    this.resetBusy.set(true);
    this.users.resetPassword(this.userId).subscribe({
      next: (r) => {
        this.resetBusy.set(false);
        this.resetConfirmOpen.set(false);
        if (r.generatedPassword) {
          this.revealDialog.set({ email: this.form.email, password: r.generatedPassword, kind: 'reset' });
        } else {
          this.toast.success(this.translate.instant('users.resetPasswordDone'));
        }
      },
      error: (err) => {
        this.resetBusy.set(false);
        this.resetConfirmOpen.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }

  protected async revokeSessions(): Promise<void> {
    if (!this.userId) return;
    const ok = await this.dialogs.ask({
      title: this.translate.instant('users.revokeSessions'),
      message: this.translate.instant('users.detail.revokeExplain'),
      confirmLabel: this.translate.instant('users.revokeSessions'),
      danger: true,
    });
    if (!ok) return;
    this.users.revokeSessions(this.userId).subscribe({
      next: () => this.toast.success(this.translate.instant('users.revokeSessionsDone')),
      error: (err) => this.toast.danger(err?.error?.error ?? this.translate.instant('common.error')),
    });
  }

  protected askDelete(): void { this.deleteConfirmOpen.set(true); }

  protected confirmDelete(): void {
    if (!this.userId || this.writing() || this.phone()) return;
    this.busy.set(true);
    this.users.delete(this.userId).subscribe({
      next: () => {
        this.busy.set(false);
        this.deleteConfirmOpen.set(false);
        this.baseline = JSON.stringify(this.form);
        this.toast.success(this.translate.instant('users.detail.deleted'));
        this.back();
      },
      error: (err) => {
        this.busy.set(false);
        this.deleteConfirmOpen.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }

  protected setTelegramPaused(paused: boolean): void {
    if (!this.userId || this.tgBusy()) return;
    this.tgBusy.set(true);
    this.users.setTelegramPaused(this.userId, paused).subscribe({
      next: (u) => {
        this.tgBusy.set(false);
        this.telegramPaused.set(!!u.telegramPaused);
        this.telegramChatId.set(u.telegramChatId ?? '');
    this.telegramUsername.set(u.telegramUsername ?? '');
        this.toast.success(this.translate.instant(
          paused ? 'users.detail.telegram.pausedToast' : 'users.detail.telegram.resumedToast',
        ));
      },
      error: (err) => {
        this.tgBusy.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }

  protected askUnlinkTelegram(): void {
    if (!this.userId) return;
    this.unlinkConfirmOpen.set(true);
  }

  protected confirmUnlinkTelegram(): void {
    if (!this.userId || this.tgBusy()) return;
    this.tgBusy.set(true);
    this.users.unlinkTelegram(this.userId).subscribe({
      next: (u) => {
        this.tgBusy.set(false);
        this.unlinkConfirmOpen.set(false);
        this.telegramChatId.set(u.telegramChatId ?? '');
    this.telegramUsername.set(u.telegramUsername ?? '');
        this.telegramPaused.set(!!u.telegramPaused);
        this.toast.success(this.translate.instant('users.detail.telegram.unlinkedToast'));
      },
      error: (err) => {
        this.tgBusy.set(false);
        this.unlinkConfirmOpen.set(false);
        this.toast.danger(err?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }

  protected dismissReveal(): void {
    const d = this.revealDialog();
    this.revealDialog.set(null);
    if (d?.kind === 'created') this.back();
  }

  protected copy(v: string): void {
    copyText(v).then((ok) => ok
      ? this.toast.success(this.translate.instant('users.reveal.copied'))
      : this.toast.danger(this.translate.instant('users.reveal.copyFailed')));
  }
}
