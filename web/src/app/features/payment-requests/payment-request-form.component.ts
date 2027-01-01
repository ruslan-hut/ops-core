import { DatePipe, Location } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, input, signal, untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { takeUntilDestroyed, toObservable, toSignal } from '@angular/core/rxjs-interop';
import {
  EMPTY, Observable, Subscription, catchError, debounceTime, distinctUntilChanged, exhaustMap, firstValueFrom, from, map, of,
  switchMap, timer,
} from 'rxjs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { PageComponent } from '../../../ui/primitives/page.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { DsFileMeta, FileDropComponent } from '../../../ui/primitives/file-drop.component';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { TranslationService } from '../../core/i18n/translation.service';
import {
  ChoiceItem, ChoiceKind, Draft, DraftFieldError, DraftFields, DraftOperation, DocumentRef, DuplicateRequests, FormContext,
  FormUnavailable, IbanCheck, NewSupplier, PayMethod, Pick, SimilarRequests, SupplierCheck, amountForSave, choiceQuery, draftLocked, draftPending, draftStatusToken,
  counterpartyCode, errorMessageKey, errorText, filesFieldErrors, fillFieldKey, paymentHref, fileLimitProblem, PAYMENT_FILE_ACCEPT, formUnavailable, groupErrors, liveErrors, mainFirst, normalizeAmount,
} from '../../shared/payment-request-draft';
import {
  Critical, FillKey, FillState, FormText, ParseResult, ParseSource, criticalOf, fillPlan, hasPayee, sameValue, unconfirmedOf,
} from '../../shared/payment-request-parse';
import { DRAFT_FILE_SCOPE, PaymentRequestDraftsStore } from '../../state/payment-request-drafts.store';
import { ExistingSupplier, PaymentRequestSupplierComponent } from './payment-request-supplier.component';
import { PaymentRequestArchiveComponent } from './payment-request-archive.component';
import { ArchiveView, ZIP_MIME, archiveHoldsSend, archivePending, hasArchive } from '../../shared/payment-request-archive';
import { SessionStore } from '../../state/session.store';

const POLL_MS = 15_000;
/** How long after the last upload settles the document is read on its own. */
const AUTO_PARSE_MS = 800;
/** How often the archives' reading is asked about while it runs. */
const ARCHIVE_POLL_MS = 2_000;
/** A pause in editing after which the draft is saved on its own. */
const AUTOSAVE_MS = 700;

/** A value read off the document as the panel shows it next to the form. */
interface ParsedRow {
  key: FillKey | 'name' | 'code' | 'iban';
  value: string;
  source: ParseSource;
  failed: boolean;
  state: FillState;
  current?: string;
  /** The author may put the document's value in place of the form's. */
  fix: boolean;
}

/** What became of the payee the document names. */
type PayeeNote = '' | 'matching' | 'linked' | 'addAccount' | 'newSupplier' | 'kept' | 'costArticle' | 'lookupFailed';
const PAYEE_NOTES: readonly PayeeNote[] = ['linked', 'addAccount', 'newSupplier', 'kept', 'costArticle', 'lookupFailed'];
const payeeNoteOf = (s: string | undefined): PayeeNote => PAYEE_NOTES.find((n) => n === s) ?? '';

/** An answer of a check together with the values it was asked for. */
interface KeyedCheck<T> {
  key: string;
  check: T | null;
  failed: boolean;
}
const SEARCH_DEBOUNCE_MS = 300;

type SearchState = 'idle' | 'searching' | 'done' | 'failed';

/** A 1C list searched as the author types: debounced, and a slow answer to an older query is dropped. */
class ChoiceSearch {
  readonly items = signal<ChoiceItem[]>([]);
  readonly state = signal<SearchState>('idle');
  readonly failure = signal('');
  private timer?: ReturnType<typeof setTimeout>;
  private seq = 0;

  constructor(
    private readonly kind: () => ChoiceKind | null,
    private readonly run: (kind: ChoiceKind, q: string) => Observable<ChoiceItem[]>,
    private readonly seen: (items: ChoiceItem[]) => void,
  ) {}

  /** The results of the previous text go at once, so Enter or a click can't take a stale row. */
  query(text: string): void {
    clearTimeout(this.timer);
    const seq = ++this.seq;
    const kind = this.kind();
    const q = kind ? choiceQuery(kind, text) : null;
    this.items.set([]);
    if (!kind || q === null) {
      this.state.set('idle');
      return;
    }
    this.state.set('searching');
    this.timer = setTimeout(() => {
      this.run(kind, q).subscribe({
        next: (items) => {
          if (seq !== this.seq) return;
          this.seen(items);
          this.items.set(items);
          this.state.set('done');
        },
        error: (err) => {
          if (seq !== this.seq) return;
          this.items.set([]);
          this.failure.set(errorText(err));
          this.state.set('failed');
        },
      });
    }, SEARCH_DEBOUNCE_MS);
  }

  dispose(): void {
    clearTimeout(this.timer);
    this.seq++;
  }

  reset(): void {
    clearTimeout(this.timer);
    this.seq++;
    this.items.set([]);
    this.state.set('idle');
  }
}

/** Options for a select, with the current pick kept in so its label shows. */
function withPick(options: DsSelectOption[], pick: Pick | null): DsSelectOption[] {
  if (!pick?.ref || options.some((o) => o.value === pick.ref)) return options;
  return [{ value: pick.ref, label: pick.name || pick.ref }, ...options];
}

function pickOf(item: ChoiceItem | undefined): Pick | null {
  return item?.ref ? { ref: item.ref, name: item.name, code: counterpartyCode(item) } : null;
}

/**
 * A payment request the employee prepares here and sends; 1C writes and posts
 * it. 1C's lists and rules drive every choice — the form only asks for them
 * in order and keeps the picks with their names in the draft.
 */
@Component({
  selector: 'op-payment-request-form',
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule, ButtonComponent, CardComponent, ChipComponent,
    FieldHelpDirective, FileDropComponent, HelpTipComponent, IconComponent, InputComponent, PageComponent,
    PaymentRequestArchiveComponent,
    SegComponent, SelectComponent, PaymentRequestSupplierComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="(draft() ? 'paymentRequests.form.titleDraft' : 'paymentRequests.form.titleNew') | translate"
             [back]="{ label: 'paymentRequests.title' | translate, link: '/payment-requests' }">
      @if (draft(); as d) {
        <ds-chip ngProjectAs="[ds-page-meta]" variant="status" size="md" [token]="statusToken(d)">
          {{ 'paymentRequests.draftStatus.' + d.status | translate }}
        </ds-chip>
      }

      @if (loading()) {
        <p class="prf__state">{{ 'common.loading' | translate }}</p>
      } @else if (missing()) {
        <ds-card padding="lg">
          <div class="prf__state">
            <ds-icon name="search_off" [size]="32" />
            <span>{{ 'paymentRequests.form.draftNotFound' | translate }}</span>
          </div>
        </ds-card>
      } @else if (blocked()) {
        <ds-card padding="lg">
          <div class="prf__state">
            <ds-icon [name]="noRight() ? 'lock' : 'cloud_off'" [size]="32" />
            <span>{{ 'paymentRequests.form.unavailable.' + blocked() | translate }}</span>
            @if (unavailableMessage()) { <span class="prf__onec">{{ unavailableMessage() }}</span> }
            @if (!noRight()) {
              <ds-button variant="secondary" size="sm" (click)="loadForm()">{{ 'common.retry' | translate }}</ds-button>
            }
          </div>
        </ds-card>
      } @else {
        <div class="ds-form">
        <div class="ds-form__main">
        @if (draft(); as d) {
          @if (d.status === 'sent') {
            <ds-card padding="md">
              <div class="prf__banner" [class.prf__banner--done]="!d.editsUnconfirmed" [class.prf__banner--wait]="d.editsUnconfirmed" role="status">
                <ds-icon [name]="d.editsUnconfirmed ? 'warning' : 'check_circle'" [size]="24" />
                <div class="prf__banner-text">
                  <strong>{{ 'paymentRequests.form.sent' | translate: { number: d.onecNumber || '' } }}</strong>
                  @if (d.editsUnconfirmed) {
                    <span>{{ 'paymentRequests.form.editsUnconfirmed' | translate }}</span>
                  }
                  @if (d.fill; as fill) {
                    @if (fill.filled?.length) {
                      <span>{{ 'paymentRequests.form.fill.filled' | translate: { fields: fillFields(fill.filled ?? []) } }}</span>
                    }
                    @for (m of fill.mismatches ?? []; track m.field) {
                      <span class="prf__muted">{{ 'paymentRequests.form.fill.mismatch' | translate: { field: fillFields([m.field]), card: m.card, sent: m.sent } }}</span>
                    }
                    @for (e of fill.errors ?? []; track $index) {
                      <span class="prf__error">{{ 'paymentRequests.form.fill.failed' | translate: { message: e.message } }}</span>
                    }
                  }
                  <span class="prf__muted">{{ 'paymentRequests.form.sentHint' | translate }}</span>
                  <span class="prf__banner-actions">
                    @if (d.onecRef) {
                      <ds-button variant="secondary" size="sm" [routerLink]="['/payment-requests', d.onecRef]">
                        {{ 'paymentRequests.form.openInMirror' | translate }}
                      </ds-button>
                    }
                    <ds-button variant="ghost" size="sm" routerLink="/payment-requests/new">
                      {{ 'paymentRequests.newRequest' | translate }}
                    </ds-button>
                  </span>
                </div>
              </div>
            </ds-card>
          } @else if (d.status === 'dispute') {
            <ds-card padding="md">
              <div class="prf__banner prf__banner--wait" role="status">
                <ds-icon name="gavel" [size]="24" />
                <div class="prf__banner-text">
                  <strong>{{ (d.dispute?.number ? 'paymentRequests.form.dispute.openNumber' : 'paymentRequests.form.dispute.open') | translate: { number: d.dispute?.number } }}</strong>
                  <span>{{ 'paymentRequests.form.dispute.reason.' + (d.dispute?.reason || 'unknown') | translate }}</span>
                  <span class="prf__muted">{{ 'paymentRequests.form.dispute.wait' | translate }}</span>
                  <span class="prf__banner-actions">
                    <ds-button variant="ghost" size="sm" [loading]="busy() === 'delete'" [disabled]="!!busy()" (click)="remove()">
                      <ds-icon ds-button-leading name="delete" [size]="18" />
                      {{ 'paymentRequests.form.delete' | translate }}
                    </ds-button>
                  </span>
                </div>
              </div>
            </ds-card>
          } @else if (d.status === 'draft' && d.dispute?.status === 'resolved') {
            <ds-card padding="md">
              <div class="prf__banner prf__banner--done" role="status">
                <ds-icon name="gavel" [size]="24" />
                <div class="prf__banner-text">
                  <strong>{{ (d.dispute?.number ? 'paymentRequests.form.dispute.resolvedNumber' : 'paymentRequests.form.dispute.resolved') | translate: { number: d.dispute?.number } }}</strong>
                  @if (d.dispute?.comment) { <span class="prf__onec">{{ d.dispute?.comment }}</span> }
                  <span class="prf__muted">{{ 'paymentRequests.form.dispute.sendAgain' | translate }}</span>
                </div>
              </div>
            </ds-card>
          } @else if (pending()) {
            <ds-card padding="md">
              <div class="prf__banner prf__banner--wait" role="status">
                <ds-icon name="schedule_send" [size]="24" />
                <div class="prf__banner-text">
                  <strong>{{ 'paymentRequests.form.queued' | translate }}</strong>
                  @if (d.lastError) { <span class="prf__onec">{{ lastErrorText(d.lastError) }}</span> }
                  @if (d.nextAttemptAt) {
                    <span class="prf__muted ds-tabular">
                      {{ 'paymentRequests.form.nextAttempt' | translate: { time: (d.nextAttemptAt | date: 'HH:mm') } }}
                    </span>
                  }
                  @if (d.status === 'queued') {
                    <span class="prf__banner-actions">
                      <ds-button variant="secondary" size="sm" [loading]="busy() === 'cancel'" [disabled]="!!busy()"
                                 (click)="cancelSending()">
                        {{ 'paymentRequests.form.cancelSending' | translate }}
                      </ds-button>
                    </span>
                  }
                </div>
              </div>
            </ds-card>
          }
        }

        @if (unavailable(); as why) {
          <ds-card padding="md">
            <div class="prf__banner prf__banner--error" role="alert">
              <ds-icon name="cloud_off" [size]="20" />
              <div class="prf__banner-text">
                <span>{{ 'paymentRequests.form.unavailable.' + why | translate }}</span>
                @if (unavailableMessage()) { <span class="prf__onec">{{ unavailableMessage() }}</span> }
              </div>
              <ds-button variant="secondary" size="sm" (click)="loadContext()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          </ds-card>
        } @else if (editable() && !canSubmit()) {
          <ds-card padding="md">
            <div class="prf__banner prf__banner--error" role="alert">
              <ds-icon name="block" [size]="20" />
              <div class="prf__banner-text">
                <strong>{{ 'paymentRequests.form.cannotSubmit' | translate }}</strong>
                <ul class="prf__list">
                  @for (r of context()?.reasons ?? []; track r.code) { <li class="prf__onec">{{ r.message }}</li> }
                </ul>
              </div>
            </div>
          </ds-card>
        }

        @if (generalErrors().length > 0) {
          <ds-card padding="md">
            <div class="prf__banner prf__banner--error" role="alert">
              <ds-icon name="error" [size]="20" />
              <div class="prf__banner-text">
                <strong>{{ 'paymentRequests.form.refused' | translate }}</strong>
                <ul class="prf__list">
                  @for (m of generalErrors(); track $index) { <li>{{ m }}</li> }
                </ul>
              </div>
            </div>
          </ds-card>
        }

        <ds-card padding="md">
          <div class="prf__form">
            <div class="prf__field" [dsFieldHelp]="'fieldHelp.paymentRequest.files' | translate">
              <span class="prf__label">{{ 'paymentRequests.form.field.files' | translate }}<ds-help-tip /></span>
              @if (filesState() === 'failed') {
                <div class="prf__banner">
                  <span class="prf__error" role="alert">{{ 'paymentRequests.form.filesFailed' | translate }}</span>
                  <ds-button variant="secondary" size="sm" [ariaLabel]="'paymentRequests.form.retryFiles' | translate"
                             (click)="loadFiles()">{{ 'common.retry' | translate }}</ds-button>
                </div>
              } @else if (filesState() === 'loading') {
                <span role="status">{{ 'common.loading' | translate }}</span>
              } @else {
                <ds-file-drop [scope]="fileScope" [scopeRef]="draft()?.id ?? ''" [files]="files()"
                            [currentUserEmail]="session.user()?.email || ''"
                            [disabled]="!editable()" [camera]="true" [accept]="fileAccept"
                            [hint]="'paymentRequests.form.filesHint' | translate"
                            [prepare]="prepareUpload"
                            (uploaded)="onUploaded($event)" (deleted)="onDeleted($event)"
                            (pendingChange)="uploading.set($event)" />
              }
              @if (filesProblem(); as p) { <p class="prf__error">{{ 'paymentRequests.form.filesLimit.' + p | translate }}</p> }
              @if (filesError(); as e) { <p class="prf__error">{{ e }}</p> }
            </div>

            @if (archiveShown(); as a) {
              <op-payment-request-archive [view]="a" [fileUrl]="archiveFileUrl" [editable]="editable()"
                                          [supplier]="operation() === 'supplier'" (retry)="retryArchive()" />
            }

            @if (editable() && docFiles().length > 0) {
              <div class="prf__parse" [attr.aria-busy]="parseState() === 'reading'">
                <div class="prf__parse-head">
                  <ds-button variant="secondary" [loading]="parseState() === 'reading'" [disabled]="!canParse()"
                             (click)="parseDocument()">
                    <ds-icon ds-button-leading name="document_scanner" [size]="18" />
                    {{ (parsed() ? 'paymentRequests.parse.again' : 'paymentRequests.parse.run') | translate }}
                  </ds-button>
                  @if (parseState() === 'reading') {
                    <span class="prf__muted" role="status">{{ 'paymentRequests.parse.reading' | translate }}</span>
                  }
                </div>
                @if (parseError()) { <p class="prf__error" role="alert">{{ parseError() }}</p> }
                <div class="prf__parse-result" aria-live="polite">
                @if (parsed(); as res) {
                  @if (res.multipleInvoices) { <p class="prf__warn">{{ 'paymentRequests.parse.multiple' | translate }}</p> }
                  @if (res.notInvoice) { <p class="prf__warn">{{ 'paymentRequests.parse.notInvoice' | translate }}</p> }
                  @if (res.modelSkipped) { <p class="prf__muted">{{ skippedText(res.modelSkipped) }}</p> }
                  @if (parsedRows().length === 0) {
                    <p class="prf__muted">{{ 'paymentRequests.parse.nothing' | translate }}</p>
                  } @else {
                    <dl class="prf__parsed">
                      @for (row of parsedRows(); track row.key) {
                        <div class="prf__parsed-row">
                          <dt class="prf__parsed-label">{{ 'paymentRequests.parse.field.' + row.key | translate }}</dt>
                          <dd class="prf__parsed-body">
                            <span class="prf__parsed-value" [class.ds-mono]="row.key === 'iban' || row.key === 'code'">{{ row.value }}</span>
                            @if (row.failed || row.state === 'differs') {
                              <ds-icon class="prf__parsed-mark prf__parsed-mark--bad" name="error" [size]="18" />
                            } @else if (row.state === 'same') {
                              <ds-icon class="prf__parsed-mark prf__parsed-mark--ok" name="check_circle" [size]="18"
                                       [ariaLabel]="'paymentRequests.parse.state.same' | translate"
                                       [title]="'paymentRequests.parse.state.same' | translate" />
                            }
                            <ds-chip variant="neutral" size="sm">{{ 'paymentRequests.parse.source.' + row.source | translate }}</ds-chip>
                            @if (row.failed) {
                              <span class="prf__parsed-state">{{ 'paymentRequests.parse.state.failed' | translate }}</span>
                            } @else if (row.state === 'differs') {
                              <span class="prf__parsed-state">
                                {{ (row.key === 'code' && !newSupplier() ? 'paymentRequests.parse.state.differs1C' : 'paymentRequests.parse.state.differs') | translate: { value: row.current } }}
                              </span>
                            }
                            @if (row.fix) {
                              <ds-button class="prf__parsed-fix" variant="link" (click)="useParsed(row)">
                                {{ (row.key === 'iban' ? 'paymentRequests.parse.useIban' : 'paymentRequests.parse.replace') | translate }}
                              </ds-button>
                            }
                          </dd>
                        </div>
                      }
                    </dl>
                  }
                  @if (payeeNote(); as note) {
                    <p class="prf__muted">{{ 'paymentRequests.parse.payee.' + note | translate: { name: analytics()?.name ?? '' } }}</p>
                  }
                }
                </div>
              </div>
            }

            <div class="prf__doc">
              <ds-input autocomplete="off" [label]="'paymentRequests.form.field.docNumber' | translate"
                        [help]="'fieldHelp.paymentRequest.docNumber' | translate"
                        [readonly]="!editable()" [ngModel]="docNumber()" (ngModelChange)="docNumber.set($event)" />
              <ds-input type="date" [label]="'paymentRequests.form.field.docDate' | translate"
                        [help]="'fieldHelp.paymentRequest.docDate' | translate"
                        [readonly]="!editable()" [ngModel]="docDate()" (ngModelChange)="docDate.set($event)" />
              @if (showDocCode()) {
                <ds-input inputmode="numeric" autocomplete="off" [label]="'paymentRequests.form.field.docCode' | translate"
                          [help]="'fieldHelp.paymentRequest.docCode' | translate"
                          [readonly]="!editable()" [ngModel]="docCode()" (ngModelChange)="docCode.set($event)" />
              }
            </div>

            @if (duplicates(); as dup) {
              <div class="prf__similar" role="status">
                <ds-icon name="content_copy" [size]="18" />
                <div class="prf__banner-text">
                  <strong>{{ 'paymentRequests.form.duplicate.title' | translate }}</strong>
                  @if (dup.matches.length > 0) {
                    <span class="prf__similar-links">
                      @for (m of dup.matches; track m.kind + m.id) {
                        @if (m.kind === 'request') {
                          <a class="ds-tabular" [routerLink]="['/payment-requests', m.id]" target="_blank" rel="noopener">
                            {{ 'paymentRequests.form.duplicate.item' | translate: { number: m.number, date: (m.date | date: 'd MMM y') } }}
                          </a>
                        } @else {
                          <a [routerLink]="['/payment-requests/drafts', m.id]" target="_blank" rel="noopener">
                            {{ 'paymentRequests.form.duplicate.draft' | translate: { status: ('paymentRequests.draftStatus.' + m.status | translate) } }}
                          </a>
                        }
                      }
                    </span>
                  }
                  @if (dup.hidden > 0) {
                    <span class="prf__muted">{{ 'paymentRequests.form.duplicate.hidden' | translate: { count: dup.hidden } }}</span>
                  }
                  <span class="prf__muted">{{ 'paymentRequests.form.duplicate.hint' | translate }}</span>
                </div>
              </div>
            }

            @if (useFirm()) {
              <div class="prf__field">
                <ds-select [label]="'paymentRequests.form.field.firm' | translate"
                           [help]="'fieldHelp.paymentRequest.firm' | translate"
                           [options]="firmOptions()" [disabled]="!editable()" [invalid]="!!err('firm')"
                           [placeholder]="'paymentRequests.form.pick' | translate"
                           [ngModel]="firm()?.ref ?? ''" (ngModelChange)="pickFirm($event)" />
                @if (err('firm'); as e) { <p class="prf__error">{{ e }}</p> }
              </div>
            } @else {
              <div class="prf__field">
                <ds-select [label]="'paymentRequests.form.field.cash' | translate"
                           [help]="'fieldHelp.paymentRequest.cash' | translate"
                           [options]="cashOptions()" [disabled]="!editable()" [invalid]="!!(err('cash') || err('firm'))"
                           [placeholder]="'paymentRequests.form.pick' | translate"
                           [ngModel]="cash()?.ref ?? ''" (ngModelChange)="pickCash($event)" />
                @if (err('cash') || err('firm'); as e) { <p class="prf__error">{{ e }}</p> }
              </div>
            }

            <div class="prf__field" [dsFieldHelp]="'fieldHelp.paymentRequest.operation' | translate">
              <span class="prf__label">{{ 'paymentRequests.form.field.operation' | translate }}<ds-help-tip /></span>
              @if (editable()) {
                <ds-seg [manual]="true" [options]="operationOptions()" [value]="operation()" [inline]="true"
                        [ariaLabel]="'paymentRequests.form.field.operation' | translate"
                        (change)="pickOperation($event)" />
              } @else {
                <span class="prf__value">{{ operationLabel() || '—' }}</span>
              }
              @if (err('operation'); as e) { <p class="prf__error">{{ e }}</p> }
            </div>

            @if (newSupplier(); as ns) {
              <op-payment-request-supplier [value]="ns" [editable]="editable()" [errors]="supplierErrors()"
                                           [check]="supplierCheck()" [checkFailed]="supplierCheckFailed()"
                                           (valueChange)="newSupplier.set($event)" (useExisting)="useExisting($event)"
                                           (cancel)="cancelNewSupplier()" />
              @if (err('supplier'); as e) { <p class="prf__error">{{ e }}</p> }
            } @else if (operation()) {
              <div class="prf__field">
                <ds-select [label]="(operation() === 'expense' ? 'paymentRequests.form.field.costArticle' : 'paymentRequests.form.field.counterparty') | translate"
                           [help]="(operation() === 'expense' ? 'fieldHelp.paymentRequest.costArticle' : 'fieldHelp.paymentRequest.counterparty') | translate"
                           [remote]="true" [options]="analyticsOptions()" [disabled]="!editable()" [invalid]="!!err('analytics')"
                           [placeholder]="(operation() === 'expense' ? 'paymentRequests.form.search.costArticle' : 'paymentRequests.form.search.counterparty') | translate"
                           [emptyText]="emptyText(analyticsSearch, operation() === 'expense' ? 'name' : 'counterparty')"
                           [ngModel]="analytics()?.ref ?? ''" (ngModelChange)="pickAnalytics($event)"
                           (queryChange)="analyticsSearch.query($event)" />
                @if (err('analytics'); as e) { <p class="prf__error">{{ e }}</p> }
                @if (operation() === 'supplier' && editable()) {
                  <ds-button class="prf__link" variant="link" size="sm" (click)="startNewSupplier()">
                    {{ 'paymentRequests.supplier.start' | translate }}
                  </ds-button>
                }
              </div>
            }

            @if (operation() === 'expense') {
              <div class="prf__field">
                <ds-select [label]="'paymentRequests.form.field.warehouse' | translate"
                           [help]="'fieldHelp.paymentRequest.warehouse' | translate"
                           [remote]="true" [clearable]="editable()" [options]="warehouseOptions()" [disabled]="!editable()"
                           [invalid]="!!err('warehouse')"
                           [placeholder]="'paymentRequests.form.search.warehouse' | translate"
                           [emptyText]="emptyText(warehouseSearch, 'name')"
                           [ngModel]="warehouse()?.ref ?? ''" (ngModelChange)="pickWarehouse($event)"
                           (queryChange)="warehouseSearch.query($event)" />
                @if (err('warehouse'); as e) { <p class="prf__error">{{ e }}</p> }
              </div>
            }

            @if (analytics()) {
              <div class="prf__field">
                <ds-select [label]="'paymentRequests.form.field.payMethod' | translate"
                           [help]="'fieldHelp.paymentRequest.payMethod' | translate"
                           [options]="payMethodOptions()" [disabled]="!editable()" [invalid]="!!err('payMethod')"
                           [placeholder]="(payMethodsLoading() ? 'common.loading' : 'paymentRequests.form.pick') | translate"
                           [ngModel]="payMethod()" (ngModelChange)="pickPayMethod($event)" />
                @if (err('payMethod'); as e) { <p class="prf__error">{{ e }}</p> }
                @if (payMethodsFailed()) {
                  <div class="prf__banner">
                    <span class="prf__error" role="alert">{{ payMethodsFailed() }}</span>
                    <ds-button variant="secondary" size="sm" [ariaLabel]="'paymentRequests.form.retryMethods' | translate"
                               (click)="loadPayMethods(false)">{{ 'common.retry' | translate }}</ds-button>
                  </div>
                }
              </div>
            }

            @if (payMethod() === 'account' && !newSupplier()) {
              <div class="prf__field">
                @if (typingAccount()) {
                  <ds-input autocomplete="off" [label]="'paymentRequests.form.field.newAccount' | translate"
                            [help]="'fieldHelp.paymentRequest.newAccount' | translate"
                            [readonly]="!editable()" [invalid]="!!accountError()" [error]="accountError()"
                            [placeholder]="'UA00 0000 0000 0000 0000 0000 0000 0'"
                            [ngModel]="newAccount()" (ngModelChange)="newAccount.set($event)" />
                  @switch (ibanCheck()?.owner) {
                    @case ('new') { <p class="prf__muted">{{ 'paymentRequests.form.newAccountNew' | translate }}</p> }
                    @case ('same') { <p class="prf__muted">{{ 'paymentRequests.form.newAccountSame' | translate }}</p> }
                  }
                  @if (editable()) {
                    <ds-button class="prf__link" variant="link" size="sm" (click)="typeAccount(false)">
                      {{ 'paymentRequests.form.pickAccount' | translate }}
                    </ds-button>
                  }
                } @else if (accountByIban()) {
                  <ds-select [label]="'paymentRequests.form.field.account' | translate"
                             [help]="'fieldHelp.paymentRequest.accountIban' | translate"
                             [remote]="true" [options]="accountOptions()" [disabled]="!editable()" [invalid]="!!err('account')"
                             [placeholder]="'paymentRequests.form.search.iban' | translate"
                             [emptyText]="emptyText(accountSearch, 'iban')"
                             [ngModel]="account()?.ref ?? ''" (ngModelChange)="pickAccount($event)"
                             (queryChange)="accountSearch.query($event)" />
                } @else {
                  <ds-select [label]="'paymentRequests.form.field.account' | translate"
                             [help]="'fieldHelp.paymentRequest.account' | translate"
                             [options]="accountOptions()" [disabled]="!editable()" [invalid]="!!err('account')"
                             [placeholder]="(ownedLoading() ? 'common.loading' : 'paymentRequests.form.pick') | translate"
                             [emptyText]="'paymentRequests.form.noAccounts' | translate"
                             [ngModel]="account()?.ref ?? ''" (ngModelChange)="pickAccount($event)" />
                  @if (editable() && draftAnalyticsType() === 'counterparty') {
                    <ds-button class="prf__link" variant="link" size="sm" (click)="typeAccount(true)">
                      {{ 'paymentRequests.form.typeAccount' | translate }}
                    </ds-button>
                  }
                }
                @if (!typingAccount() && err('account'); as e) { <p class="prf__error">{{ e }}</p> }
              </div>
            }

            @if (payMethod() === 'card') {
              <div class="prf__field">
                <ds-select [label]="'paymentRequests.form.field.card' | translate"
                           [help]="'fieldHelp.paymentRequest.card' | translate"
                           [options]="cardOptions()" [disabled]="!editable()" [invalid]="!!err('card')"
                           [placeholder]="(ownedLoading() ? 'common.loading' : 'paymentRequests.form.pick') | translate"
                           [emptyText]="'paymentRequests.form.noCards' | translate"
                           [ngModel]="card()?.ref ?? ''" (ngModelChange)="pickCard($event)" />
                @if (err('card'); as e) { <p class="prf__error">{{ e }}</p> }
              </div>
            }

            @if (payMethod() === 'link') {
              <div class="prf__field">
                <ds-input type="url" inputmode="url" autocomplete="off"
                          [label]="'paymentRequests.form.field.paymentUrl' | translate"
                          [help]="'fieldHelp.paymentRequest.paymentUrl' | translate"
                          [readonly]="!editable()" [invalid]="!!err('paymentUrl')" [error]="err('paymentUrl')"
                          [placeholder]="'https://'"
                          [ngModel]="paymentUrl()" (ngModelChange)="paymentUrl.set($event)" />
                @if (!editable() && paymentLink(); as href) {
                  <a class="prf__url" [href]="href" target="_blank" rel="noopener noreferrer">{{ href }}</a>
                }
              </div>
            }
            @if (ownedFailed()) { <p class="prf__error">{{ ownedFailed() }}</p> }

            <ds-input class="prf__amount" inputmode="decimal" autocomplete="off"
                      [label]="'paymentRequests.form.field.amount' | translate"
                      [help]="'fieldHelp.paymentRequest.amount' | translate"
                      [readonly]="!editable()" [invalid]="!!amountError()" [error]="amountError()"
                      [placeholder]="'0.00'"
                      [ngModel]="amountText()" (ngModelChange)="amountText.set($event)" (focusout)="tidyAmount()">
              @if (currency()) { <span ds-input-trailing class="prf__currency">{{ currency() }}</span> }
            </ds-input>

            @if (similar(); as s) {
              <div class="prf__similar" role="status">
                <ds-icon name="warning" [size]="18" />
                <div class="prf__banner-text">
                  <span>{{ 'paymentRequests.form.similar.title' | translate: { days: s.days } }}</span>
                  @if (s.matches.length > 0) {
                    <span class="prf__similar-links">
                      @for (m of s.matches; track m.ref) {
                        <a class="ds-tabular" [routerLink]="['/payment-requests', m.ref]" target="_blank" rel="noopener">
                          {{ 'paymentRequests.form.similar.item' | translate: { number: m.number, date: (m.date | date: 'd MMM y') } }}
                        </a>
                      }
                    </span>
                  }
                  @if (s.hidden > 0) {
                    <span class="prf__muted">{{ 'paymentRequests.form.similar.hidden' | translate: { count: s.hidden } }}</span>
                  }
                  <span class="prf__muted">{{ 'paymentRequests.form.similar.hint' | translate }}</span>
                </div>
              </div>
            }

            <ds-input [label]="'paymentRequests.form.field.purpose' | translate"
                      [help]="'fieldHelp.paymentRequest.purpose' | translate"
                      [readonly]="!editable()" [maxlength]="purposeMax" [invalid]="!!err('purpose')"
                      [error]="err('purpose')"
                      [hint]="'paymentRequests.form.counter' | translate: { n: purpose().length, max: purposeMax }"
                      [ngModel]="purpose()" (ngModelChange)="purpose.set($event)" />

            <ds-input [multiline]="true" [rows]="3"
                      [label]="'paymentRequests.form.field.comment' | translate"
                      [help]="'fieldHelp.paymentRequest.comment' | translate"
                      [readonly]="!editable()" [invalid]="!!err('comment')" [error]="err('comment')"
                      [ngModel]="comment()" (ngModelChange)="comment.set($event)" />

            @if (fromDocument() && editable()) {
              <div class="prf__confirm" role="group" aria-labelledby="prf-confirm-title" aria-describedby="prf-confirm-hint">
                <span class="prf__label" id="prf-confirm-title">{{ 'paymentRequests.confirm.title' | translate }}</span>
                <span class="prf__muted" id="prf-confirm-hint">{{ 'paymentRequests.confirm.hint' | translate }}</span>
                @for (k of confirmKeys(); track k) {
                  <label class="prf__confirm-row">
                    <input type="checkbox" [checked]="!unconfirmed().includes(k)" [disabled]="!critical()[k]"
                           [attr.aria-invalid]="err('confirm.' + k) ? true : null"
                           (change)="setConfirmed(k, $any($event.target).checked)" />
                    <span class="prf__confirm-label">{{ 'paymentRequests.confirm.' + k | translate }}</span>
                    <span class="prf__confirm-value ds-tabular" [class.ds-mono]="k !== 'amount'">{{ critical()[k] || '—' }}</span>
                  </label>
                  @if (err('confirm.' + k); as e) { <p class="prf__error" role="alert">{{ e }}</p> }
                }
              </div>
            }

          </div>
        </ds-card>

        </div>

        @if (editable()) {
          <div class="ds-form__side">
          <div class="ds-form__bar">
            @if (saveFailed()) {
              <div class="prf__retry">
                <span class="prf__error" role="alert">{{ 'paymentRequests.form.saveFailed' | translate }}</span>
                <ds-button variant="secondary" size="sm" [ariaLabel]="'paymentRequests.form.retrySave' | translate"
                           [disabled]="!!busy() || autosaving()" (click)="autosave()">{{ 'common.retry' | translate }}</ds-button>
              </div>
            }
            @if (draft()) {
              <ds-button variant="ghost" [loading]="busy() === 'delete'" [disabled]="!!busy() || autosaving()" (click)="remove()">
                <ds-icon ds-button-leading name="delete" [size]="18" />
                {{ 'paymentRequests.form.delete' | translate }}
              </ds-button>
            }
            <ds-button variant="primary" [loading]="busy() === 'send'"
                       [disabled]="!!busy() || !canSubmit() || uploading() > 0 || parseState() === 'reading' || !!sendBlock()"
                       [disabledReason]="!canSubmit() ? ('paymentRequests.form.cannotSubmit' | translate)
                         : sendBlock() ? (sendBlock() | translate)
                         : uploading() > 0 ? ('paymentRequests.form.uploading' | translate)
                         : parseState() === 'reading' ? ('paymentRequests.parse.reading' | translate) : null"
                       (click)="send()">
              <ds-icon ds-button-leading name="send" [size]="18" />
              {{ 'paymentRequests.form.send' | translate }}
            </ds-button>
          </div>
          </div>
        }
        </div>
      }
    </ds-page>
  `,
  styles: [`
    .prf__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .prf__form { display: flex; flex-direction: column; gap: 1.125rem; }
    .prf__field { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .prf__label { font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .prf__value { font-size: 0.875rem; color: var(--text-primary); }
    .prf__amount { max-width: 16rem; }
    .prf__currency { font-size: 0.8125rem; color: var(--text-muted); white-space: nowrap; }
    .prf__error { margin: 0; font-size: 0.8125rem; color: var(--status-blocked-fg); overflow-wrap: anywhere; }
    .prf__link { align-self: flex-start; }
    .prf__muted { font-size: 0.8125rem; color: var(--text-secondary); }
    .prf__url { font-size: 0.8125rem; color: var(--accent); overflow-wrap: anywhere; }
    .prf__onec { font-size: 0.8125rem; color: var(--text-primary); overflow-wrap: anywhere; }
    .prf__list { margin: 0.25rem 0 0; padding-left: 1.125rem; display: flex; flex-direction: column; gap: 0.25rem; }
    .prf__banner { display: flex; align-items: flex-start; gap: 0.75rem; }
    .prf__retry { display: flex; flex: 1 0 100%; align-items: center; justify-content: space-between; gap: 0.5rem; }
    .prf__banner-text { display: flex; flex-direction: column; gap: 0.25rem; flex: 1; min-width: 0; font-size: 0.875rem; }
    .prf__banner-actions { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-top: 0.5rem; }
    .prf__banner--done > ds-icon { color: var(--status-done-fg); }
    .prf__banner--wait > ds-icon { color: var(--status-review-fg); }
    .prf__banner--error > ds-icon { color: var(--status-blocked-fg); }
    .prf__similar {
      display: flex; align-items: flex-start; gap: 0.625rem; padding: 0.75rem 0.875rem;
      background: var(--status-review-bg); border: 1px solid var(--status-review-border); border-radius: var(--radius-md);
    }
    .prf__similar > ds-icon { color: var(--status-review-fg); }
    .prf__similar-links { display: flex; flex-wrap: wrap; gap: 0.25rem 0.75rem; }
    .prf__similar-links a { color: var(--accent); text-decoration: none; }
    .prf__similar-links a:hover { text-decoration: underline; }
    .prf__parse { display: flex; flex-direction: column; gap: 0.5rem; padding: 0.75rem 0.875rem; background: var(--surface-sunken); border-radius: var(--radius-md); }
    .prf__parse-head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .prf__warn { margin: 0; font-size: 0.8125rem; color: var(--status-review-fg); }
    .prf__parsed { margin: 0; display: flex; flex-direction: column; gap: 0.5rem; }
    .prf__parsed-row { display: grid; grid-template-columns: 1fr; gap: 0.125rem; }
    @media (min-width: 768px) { .prf__parsed-row { grid-template-columns: 10rem minmax(0, 1fr); gap: 0.75rem; } }
    .prf__parse-result { display: flex; flex-direction: column; gap: 0.5rem; }
    .prf__parsed-label { font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .prf__parsed-body { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; min-width: 0; }
    .prf__parsed-value { font-size: 0.875rem; color: var(--text-primary); overflow-wrap: anywhere; }
    .prf__parsed-mark { flex-shrink: 0; }
    .prf__parsed-mark--ok { color: var(--status-done-fg); }
    .prf__parsed-mark--bad { color: var(--status-blocked-fg); }
    /* What is wrong goes on a line of its own under the value and its mark. */
    .prf__parsed-state { flex-basis: 100%; font-size: 0.8125rem; color: var(--status-blocked-fg); }
    @media (max-width: 767.98px) {
      .prf__parsed { gap: 0.75rem; }
    }
    .prf__confirm { display: flex; flex-direction: column; gap: 0.375rem; padding: 0.75rem 0.875rem; background: var(--surface-sunken); border-radius: var(--radius-md); }
    .prf__confirm-row {
      display: grid; grid-template-columns: auto 1fr; grid-template-areas: "box label" "box value";
      align-items: center; column-gap: 0.625rem; min-height: 40px; cursor: pointer;
    }
    @media (min-width: 768px) { .prf__confirm-row { grid-template-columns: auto 10rem minmax(0, 1fr); grid-template-areas: "box label value"; } }
    .prf__confirm-row input { grid-area: box; width: 20px; height: 20px; margin: 0; accent-color: var(--accent); }
    .prf__confirm-row input:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
    .prf__confirm-label { grid-area: label; font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .prf__confirm-value { grid-area: value; font-size: 0.875rem; color: var(--text-primary); overflow-wrap: anywhere; }
    .prf__doc { display: grid; grid-template-columns: 1fr; gap: 1.125rem 0.75rem; }
    @media (min-width: 768px) { .prf__doc { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
  `],
})
export class PaymentRequestFormComponent implements OnInit {
  private readonly store = inject(PaymentRequestDraftsStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly toasts = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly destroyRef = inject(DestroyRef);
  protected readonly session = inject(SessionStore);

  /** Bound from the route: absent on /payment-requests/new. */
  readonly id = input<string>();

  protected readonly fileScope = DRAFT_FILE_SCOPE;
  protected readonly purposeMax = 200;

  protected readonly draft = signal<Draft | null>(null);
  protected readonly loading = signal(true);
  protected readonly missing = signal(false);
  protected readonly context = signal<FormContext | null>(null);
  protected readonly unavailable = signal<FormUnavailable | null>(null);
  protected readonly unavailableMessage = signal('');
  protected readonly errors = signal<DraftFieldError[]>([]);
  /** Each field's value when the errors came; a field edited since loses its error. */
  private readonly errorsAt = signal<Record<string, string>>({});
  protected readonly busy = signal<'send' | 'delete' | 'cancel' | null>(null);
  /** Files still on their way up; Send waits for them. */
  protected readonly uploading = signal(0);
  protected readonly files = signal<DsFileMeta[]>([]);
  protected readonly filesState = signal<'loading' | 'failed' | 'ready'>('ready');
  /** What the draft's files, its ZIP archives' included, were read into. */
  protected readonly archive = signal<ArchiveView | null>(null);
  protected readonly archiveShown = computed(() => {
    const a = this.archive();
    return hasArchive(a) ? a : null;
  });
  protected readonly archiveFileUrl = (sha: string): string => this.store.archiveFileUrl(this.draft()?.id ?? '', sha);
  private archivePoll?: Subscription;
  /** The amount the archives last put into the field: one typed over it stays. */
  private archiveAmount: string | null = null;

  protected readonly cash = signal<Pick | null>(null);
  protected readonly firm = signal<Pick | null>(null);
  protected readonly operation = signal<DraftOperation | ''>('');
  protected readonly analytics = signal<Pick | null>(null);
  protected readonly warehouse = signal<Pick | null>(null);
  protected readonly payMethod = signal<PayMethod | ''>('');
  protected readonly account = signal<Pick | null>(null);
  protected readonly card = signal<Pick | null>(null);
  protected readonly paymentUrl = signal('');
  protected readonly paymentLink = computed(() => paymentHref(this.paymentUrl()));
  protected readonly amountText = signal('');
  protected readonly purpose = signal('');
  protected readonly comment = signal('');
  /** A recipient not in 1C yet; replaces the counterparty pick. */
  protected readonly newSupplier = signal<NewSupplier | null>(null);
  /** An IBAN typed for a counterparty from 1C, while typingAccount is on. */
  protected readonly newAccount = signal('');
  protected readonly typingAccount = signal(false);
  /** The supplier's document: number, date (YYYY-MM-DD) and the payee's code as printed. */
  protected readonly docNumber = signal('');
  protected readonly docDate = signal('');
  protected readonly docCode = signal('');
  /** The parsed document filled this draft: amount, IBAN and code are confirmed before Send. */
  protected readonly fromDocument = signal(false);
  protected readonly confirmed = signal<Partial<Critical>>({});
  protected readonly parseState = signal<'idle' | 'reading' | 'done' | 'failed'>('idle');
  protected readonly parsed = signal<ParseResult | null>(null);
  protected readonly parseError = signal('');
  protected readonly payeeNote = signal<PayeeNote>('');

  protected readonly payMethods = signal<ChoiceItem[]>([]);
  protected readonly payMethodsLoading = signal(false);
  protected readonly payMethodsFailed = signal('');
  /** The recipient's own accounts or cards, for the method picked. */
  protected readonly owned = signal<ChoiceItem[]>([]);
  protected readonly ownedLoading = signal(false);
  protected readonly ownedFailed = signal('');

  /** Every 1C row seen in this form by ref, so a pick resolves even after its list moved on. */
  private readonly seenItems = new Map<string, ChoiceItem>();
  private readonly remember = (items: ChoiceItem[]): void => {
    for (const i of items) if (i.ref) this.seenItems.set(i.ref, i);
  };
  private readonly choices = (kind: ChoiceKind, q: string) => this.store.choices(kind, { q });
  protected readonly analyticsSearch = new ChoiceSearch(
    () => (this.operation() === 'expense' ? 'cost_article' : this.operation() === 'supplier' ? 'counterparty' : null),
    this.choices, this.remember,
  );
  protected readonly warehouseSearch = new ChoiceSearch(() => 'warehouse', this.choices, this.remember);
  protected readonly accountSearch = new ChoiceSearch(() => 'account', this.choices, this.remember);

  /** Which state hides the form: no right, or nothing to show yet. */
  protected readonly blocked = computed<FormUnavailable | null>(() => {
    const why = this.unavailable();
    if (!why) return null;
    return why === 'forbidden' || why === 'noEmployee' || !this.draft() ? why : null;
  });
  protected readonly noRight = computed(() => this.unavailable() === 'forbidden' || this.unavailable() === 'noEmployee');
  protected readonly locked = computed(() => draftLocked(this.draft()?.status));
  protected readonly pending = computed(() => draftPending(this.draft()?.status));
  protected readonly editable = computed(() => !this.locked() && !!this.context() && !this.unavailable());
  protected readonly canSubmit = computed(() => this.context()?.can_submit === true);
  protected readonly useFirm = computed(() => (this.context()?.cash ?? []).length === 0 && !this.cash());
  protected readonly accountByIban = computed(() => this.draftAnalyticsType() === 'cost_article');

  protected readonly draftAnalyticsType = computed(() =>
    this.operation() === 'expense' ? 'cost_article' : this.operation() === 'supplier' ? 'counterparty' : '');

  /**
   * What to look for: a counterparty and an amount being edited. A cost
   * article repeats by nature (a monthly fee), so it is not compared.
   */
  private readonly similarQuery = computed(() => {
    const name = this.analytics()?.name?.trim();
    const amount = amountForSave(this.amountText());
    if (!this.editable() || this.draftAnalyticsType() !== 'counterparty' || !name || !normalizeAmount(amount)) return '';
    return JSON.stringify([name, amount, this.draft()?.onecRef ?? '']);
  });

  private readonly supplierKey = computed(() => {
    const s = this.newSupplier();
    if (!s || !this.editable()) return '';
    const key = [s.code, s.iban, s.name, s.phone].map((v) => (v ?? '').trim());
    return key.some(Boolean) ? JSON.stringify(key) : '';
  });

  /**
   * Where the typed supplier stands in 1C, by finance's cases. Each answer
   * carries the values it was asked for: an answer for older values is not
   * shown and does not let Send through.
   */
  private readonly supplierResult = toSignal(
    toObservable(this.supplierKey).pipe(
      debounceTime(500),
      switchMap((key) => {
        if (!key) return of({ key, check: null, failed: false });
        const [code, iban, name, phone] = JSON.parse(key) as string[];
        return this.store.supplierCheck({ code, iban, name, phone }).pipe(
          map((check): KeyedCheck<SupplierCheck> => ({ key, check, failed: false })),
          catchError(() => of({ key, check: null, failed: true })),
        );
      }),
    ),
    { initialValue: { key: '', check: null, failed: false } as KeyedCheck<SupplierCheck> },
  );
  private readonly supplierCurrent = computed(() => this.supplierResult().key === this.supplierKey());
  protected readonly supplierCheck = computed(() => (this.supplierCurrent() ? this.supplierResult().check : null));
  protected readonly supplierCheckFailed = computed(() => this.supplierCurrent() && this.supplierResult().failed);

  private readonly ibanKey = computed(() => {
    const iban = this.newAccount().trim();
    const a = this.analytics();
    return this.editable() && this.typingAccount() && iban && a ? JSON.stringify([iban, a.ref]) : '';
  });

  /** Where an IBAN typed for a counterparty from 1C stands; keyed like the supplier check. */
  private readonly ibanResult = toSignal(
    toObservable(this.ibanKey).pipe(
      debounceTime(500),
      switchMap((key) => {
        if (!key) return of({ key, check: null, failed: false });
        const [iban, ref] = JSON.parse(key) as [string, string];
        return this.store.ibanCheck(iban, ref).pipe(
          map((check): KeyedCheck<IbanCheck> => ({ key, check, failed: false })),
          catchError(() => of({ key, check: null, failed: true })),
        );
      }),
    ),
    { initialValue: { key: '', check: null, failed: false } as KeyedCheck<IbanCheck> },
  );
  private readonly ibanCurrent = computed(() => this.ibanResult().key === this.ibanKey());
  protected readonly ibanCheck = computed(() => (this.ibanCurrent() ? this.ibanResult().check : null));

  /**
   * Why Send is off for a typed supplier or account: finance decides (case 4),
   * or a typed value cannot be right. 1C checks again on send.
   */
  protected readonly sendBlock = computed(() => {
    if (this.autosaving() || this.filesState() === 'loading') return 'common.loading';
    if (this.filesState() === 'failed') return 'paymentRequests.form.filesFailed';
    // Typed values not checked yet: wait for the answer rather than trust an old one.
    if ((this.supplierKey() && !this.supplierCurrent()) || (this.ibanKey() && !this.ibanCurrent())) {
      return 'paymentRequests.supplier.checking';
    }
    if (this.newSupplier()) {
      const c = this.supplierCheck();
      if (c?.outcome === 'conflict') return 'paymentRequests.supplier.blockConflict';
      if (c?.code === 'failed' || c?.iban === 'failed') return 'paymentRequests.supplier.blockChecksum';
    }
    if (this.typingAccount()) {
      const c = this.ibanCheck();
      if (c?.owner === 'other') return 'paymentRequests.form.blockIbanOther';
      if (c?.checksum === 'failed') return 'paymentRequests.supplier.blockChecksum';
    }
    if (this.unconfirmed().length > 0) return 'paymentRequests.confirm.needed';
    if (archiveHoldsSend(this.archive(), this.files())) return 'paymentRequests.archive.wait';
    return '';
  });

  protected readonly supplierErrors = computed(() => {
    const out: Record<string, string> = {};
    for (const f of ['type', 'kind', 'name', 'full_name', 'code', 'inn', 'phone', 'iban']) {
      const e = this.err('supplier.' + f);
      if (e) out['supplier.' + f] = e;
    }
    return out;
  });

  protected readonly accountError = computed(() => {
    this.i18n.lang();
    const c = this.ibanCheck();
    if (c?.owner === 'other') return this.translate.instant('paymentRequests.form.blockIbanOther');
    if (c?.checksum === 'failed') return this.translate.instant('paymentRequests.form.error.checksum');
    return this.err('account');
  });

  /**
   * The payee's code is asked for only where nothing else gives it: a cost
   * article is no payee, and a counterparty from 1C may have no code there. A
   * typed supplier has its own code field.
   */
  protected readonly showDocCode = computed(() => {
    if (this.newSupplier()) return false;
    const a = this.analytics();
    return !!this.docCode().trim() || !(this.draftAnalyticsType() === 'counterparty' && a?.code);
  });

  private readonly formText = computed<FormText>(() => ({
    docNumber: this.docNumber(), docDate: this.docDate(), docCode: this.docCode(),
    amount: this.amountText(), purpose: this.purpose(),
  }));

  /** The values Send waits on once a document filled the draft (DraftFields.critical on the server). */
  protected readonly critical = computed(() => criticalOf(this.fields()));
  protected readonly unconfirmed = computed(() => (this.fromDocument() ? unconfirmedOf(this.critical(), this.confirmed()) : []));
  protected readonly confirmKeys = computed(() => {
    const c = this.critical();
    return (['amount', 'iban', 'code'] as const).filter((k) => k === 'amount' || !!c[k]);
  });
  /** The files the invoice reading takes: an archive is laid out and read by the server. */
  protected readonly docFiles = computed(() => this.files().filter((f) => f.mimeType !== ZIP_MIME));
  protected readonly canParse = computed(() =>
    this.editable() && !!this.draft()?.id && this.docFiles().length > 0 && this.uploading() === 0 && this.parseState() !== 'reading');

  /**
   * The read values beside the form, live: the document's number, date,
   * amount and purpose against their fields; the payee's name, code and IBAN
   * against the payee the form holds (the code against 1C's for a counterparty).
   */
  protected readonly parsedRows = computed<ParsedRow[]>(() => {
    const res = this.parsed();
    if (!res) return [];
    const editable = this.editable();
    const rows: ParsedRow[] = fillPlan(res, this.formText(), this.purposeMax).rows
      .filter((r) => r.key !== 'docCode')
      .map((r) => ({ ...r, failed: r.check === 'failed', fix: editable && r.state === 'differs' && r.check !== 'failed' }));
    const s = this.newSupplier();
    const a = this.draftAnalyticsType() === 'counterparty' ? this.analytics() : null;
    const payee = (key: 'name' | 'code' | 'iban', current: string, fixable: boolean): void => {
      const f = key === 'name' ? res.recipientName : key === 'code' ? res.recipientCode : res.iban;
      if (!f?.value) return;
      const state: FillState = !current ? 'empty' : sameValue(key === 'name' ? 'purpose' : 'iban', current, f.value) ? 'same' : 'differs';
      rows.push({
        key, value: f.value, source: f.source, failed: f.check === 'failed', state,
        current: state === 'differs' ? current : undefined,
        fix: editable && fixable && state !== 'same' && f.check !== 'failed',
      });
    };
    payee('name', s?.name ?? a?.name ?? '', !!s);
    payee('code', s ? s.code ?? '' : a?.code ?? this.docCode(), !!s);
    const typedAccountPossible = !s && !!a && this.payMethod() === 'account';
    payee('iban', this.critical().iban, !!s || typedAccountPossible);
    return rows;
  });

  private readonly duplicateQuery = computed(() => {
    const number = this.docNumber().trim();
    const date = this.docDate().trim();
    if (!this.editable() || !number || !date) return '';
    const s = this.newSupplier();
    const a = this.draftAnalyticsType() === 'counterparty' ? this.analytics() : null;
    const code = (s ? '' : this.docCode().replace(/\s+/g, '')) || s?.code || a?.code || '';
    const name = s?.name?.trim() || a?.name || '';
    if (!code && !a?.ref && !name) return '';
    return JSON.stringify([number, date, code, s ? '' : a?.ref ?? '', name, this.draft()?.id ?? '']);
  });

  /** Earlier requests for the same document: a warning, the author decides. */
  protected readonly duplicates = toSignal(
    toObservable(this.duplicateQuery).pipe(
      debounceTime(400),
      distinctUntilChanged(),
      switchMap((key) => {
        if (!key) return of(null);
        const [number, date, code, counterparty, name, draft] = JSON.parse(key) as string[];
        return this.store.duplicates({ number, date, code, counterparty, name, draft }).pipe(
          map((r): DuplicateRequests | null => (r.matches.length > 0 || r.hidden > 0 ? r : null)),
          catchError(() => of(null)),
        );
      }),
    ),
    { initialValue: null },
  );

  /** Requests to the same recipient for the same amount: a warning only, never a block. */
  protected readonly similar = toSignal(
    toObservable(this.similarQuery).pipe(
      debounceTime(400),
      distinctUntilChanged(),
      switchMap((key) => {
        if (!key) return of(null);
        const [name, amount, exclude] = JSON.parse(key) as [string, string, string];
        return this.store.similar(name, amount, exclude).pipe(
          map((r): SimilarRequests | null => (r.matches.length > 0 || r.hidden > 0 ? r : null)),
          catchError(() => of(null)),
        );
      }),
    ),
    { initialValue: null },
  );

  protected readonly cashOptions = computed(() => withPick(
    (this.context()?.cash ?? []).map((c) => ({
      value: c.ref, label: c.name,
      hint: [c.firm?.name, c.currency?.name].filter(Boolean).join(' · ') || undefined,
    })), this.cash()));
  protected readonly firmOptions = computed(() => withPick(
    (this.context()?.firms ?? []).map((f) => ({ value: f.ref, label: f.name || f.ref })), this.firm()));

  protected readonly operationOptions = computed<DsSegOption<DraftOperation | ''>[]>(() => {
    this.i18n.lang();
    const ops = this.context()?.operations ?? [];
    return (['supplier', 'expense'] as const).map((code) => ({
      value: code,
      label: ops.find((o) => o.code === code)?.name || this.translate.instant('paymentRequests.form.operation.' + code),
    }));
  });
  protected readonly operationLabel = computed(() =>
    this.operationOptions().find((o) => o.value === this.operation())?.label ?? '');

  protected readonly analyticsOptions = computed(() => {
    this.i18n.lang();
    return withPick(this.analyticsSearch.items().map((i) => this.analyticsOption(i)), this.analytics());
  });
  protected readonly warehouseOptions = computed(() =>
    withPick(this.warehouseSearch.items().map((i) => ({ value: i.ref ?? '', label: i.name })), this.warehouse()));
  protected readonly payMethodOptions = computed(() => {
    const opts = this.payMethods().map((m) => ({ value: m.code ?? '', label: m.name }));
    const current = this.payMethod();
    if (current && !opts.some((o) => o.value === current)) {
      opts.unshift({ value: current, label: this.translate.instant('paymentRequests.form.payMethod.' + current) });
    }
    return opts;
  });
  protected readonly accountOptions = computed(() => {
    const items = this.accountByIban() ? this.accountSearch.items() : this.owned();
    return withPick(mainFirst(items).map((a) => ({
      value: a.ref ?? '', label: a.iban || a.name,
      hint: [a.iban ? a.name : '', a.bank, a.owner?.name].filter(Boolean).join(' · ') || undefined,
    })), this.account());
  });
  protected readonly cardOptions = computed(() =>
    withPick(mainFirst(this.owned()).map((c) => ({ value: c.ref ?? '', label: c.name })), this.card()));

  protected readonly currency = computed(() => {
    const cashRef = this.cash()?.ref;
    const c = (this.context()?.cash ?? []).find((x) => x.ref === cashRef);
    return c?.currency?.name || this.context()?.base_currency?.name || '';
  });

  /** A key per field that can carry an error, so an edit is seen as a changed key. */
  private readonly fieldValues = computed<Record<string, string>>(() => {
    const k = (v: unknown): string => JSON.stringify(v ?? null);
    const s = this.newSupplier();
    const c = this.confirmed();
    return {
      cash: k(this.cash()?.ref),
      firm: k([this.cash()?.ref, this.firm()?.ref]),
      operation: k(this.operation()),
      analytics: k([this.analytics()?.ref, !!s]),
      warehouse: k(this.warehouse()?.ref),
      payMethod: k([this.payMethod(), !!s]),
      account: k([this.account()?.ref, this.typingAccount(), this.newAccount().trim(), !!s]),
      card: k(this.card()?.ref),
      paymentUrl: k(this.paymentUrl().trim()),
      purpose: k(this.purpose()),
      amount: k(this.amountText()),
      comment: k(this.comment()),
      files: k(this.files().map((f) => f.id)),
      supplier: k(s),
      'supplier.type': k(s?.type?.ref),
      'supplier.kind': k(s?.kind?.ref),
      'supplier.name': k(s?.name),
      'supplier.full_name': k(s?.fullName),
      'supplier.code': k(s?.code),
      'supplier.inn': k(s?.inn),
      'supplier.phone': k(s?.phone),
      'supplier.iban': k(s?.iban),
      'confirm.amount': k(!!c.amount),
      'confirm.iban': k(!!c.iban),
      'confirm.code': k(!!c.code),
    };
  });
  private readonly shownErrors = computed(() => liveErrors(this.errors(), this.errorsAt(), this.fieldValues()));
  private readonly grouped = computed(() => groupErrors(this.shownErrors()));
  protected readonly generalErrors = computed(() => {
    this.i18n.lang();
    return (this.grouped()[''] ?? []).map((m) => this.message(m));
  });
  protected readonly amountError = computed(() => {
    this.i18n.lang();
    const text = this.amountText().trim();
    if (text && normalizeAmount(text) === null) return this.translate.instant('paymentRequests.form.error.amount');
    return this.err('amount');
  });
  protected readonly filesProblem = computed(() => fileLimitProblem(this.files()));
  protected readonly fileAccept = PAYMENT_FILE_ACCEPT;

  private poll?: Subscription;
  private autoParse?: ReturnType<typeof setTimeout>;
  private parseSub?: Subscription;
  /** Bumped by every payee lookup and cancelled read; an older lookup's answer is dropped. */
  private payeeSeq = 0;
  private creating?: Promise<Draft>;
  private destroyed = false;
  /** The fields as last saved or loaded; null until the form has settled, so loading is no edit. */
  private settled: string | null = null;
  protected readonly autosaving = signal(false);
  protected readonly saveFailed = signal(false);
  private readonly fieldsKey = computed(() => JSON.stringify(this.fields()));
  private readonly autosaveSub = toObservable(this.fieldsKey).pipe(
    debounceTime(AUTOSAVE_MS),
    takeUntilDestroyed(),
  ).subscribe(() => this.autosave());
  /** Bumped by every pay-method / owned-list load and reset; older answers are dropped. */
  private payMethodsSeq = 0;
  private ownedSeq = 0;

  ngOnInit(): void {
    const flush = () => this.autosave(true);
    window.addEventListener('pagehide', flush);
    this.destroyRef.onDestroy(() => {
      window.removeEventListener('pagehide', flush);
      // Leaving within the pause still keeps what was typed.
      this.autosave(true);
      this.destroyed = true;
      clearTimeout(this.autoParse);
      this.stopPolling();
      this.analyticsSearch.dispose();
      this.warehouseSearch.dispose();
      this.accountSearch.dispose();
    });
    this.loadForm();
  }

  protected loadForm(): void {
    const id = this.id();
    if (id && !this.draft()) {
      this.loading.set(true);
      this.store.get(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
        next: (d) => {
          this.hydrate(d);
          this.settled = this.fieldsKey();
          this.loadContext();
          this.loadFiles();
        },
        error: (err: HttpErrorResponse) => {
          if (err.status === 404) {
            this.missing.set(true);
            this.loading.set(false);
          } else {
            this.unavailable.set(formUnavailable(err));
            this.loading.set(false);
          }
        },
      });
    } else {
      this.loadContext();
    }
  }

  protected loadContext(): void {
    this.loading.set(!this.draft() && !this.context());
    this.store.context().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (ctx) => {
        this.context.set(ctx);
        this.unavailable.set(null);
        this.unavailableMessage.set('');
        this.loading.set(false);
        if (!this.draft()) this.preselectCash();
        // A new form opened with the default desk is not a draft yet: the
        // first thing the author does makes it one.
        if (this.settled === null) this.settled = this.fieldsKey();
      },
      error: (err) => {
        const why = formUnavailable(err);
        this.unavailable.set(why);
        this.unavailableMessage.set(why === 'onec' ? errorText(err) : '');
        this.loading.set(false);
      },
    });
  }

  /** The cash desk 1C marks default, or the only one, for a draft that has neither desk nor firm. */
  private preselectCash(): void {
    if (this.locked() || this.cash() || this.firm()) return;
    const desks = this.context()?.cash ?? [];
    const pick = desks.find((c) => c.default) ?? (desks.length === 1 ? desks[0] : undefined);
    if (pick) this.cash.set({ ref: pick.ref, name: pick.name });
  }

  /** Fills the form from a draft read from the server. */
  private hydrate(d: Draft): void {
    this.apply(d);
    this.cash.set(d.cash ?? null);
    this.firm.set(d.firm ?? null);
    this.operation.set(d.operation ?? '');
    this.analytics.set(d.analytics ?? null);
    this.warehouse.set(d.warehouse ?? null);
    this.payMethod.set(d.payMethod ?? '');
    this.account.set(d.account ?? null);
    this.card.set(d.card ?? null);
    this.paymentUrl.set(d.paymentUrl ?? '');
    this.amountText.set(d.amount ?? '');
    this.purpose.set(d.purpose ?? '');
    this.comment.set(d.comment ?? '');
    this.newSupplier.set(d.newSupplier ?? null);
    this.newAccount.set(d.newAccount ?? '');
    this.typingAccount.set(!!d.newAccount);
    this.docNumber.set(d.document?.number ?? '');
    this.docDate.set(d.document?.date ?? '');
    this.docCode.set(d.document?.recipientCode ?? '');
    this.fromDocument.set(!!d.fromDocument);
    this.confirmed.set(d.confirmed ?? {});
    this.parsed.set(d.parse ?? null);
    this.parseState.set(d.parse ? 'done' : 'idle');
    this.payeeNote.set(d.parse ? payeeNoteOf(d.parseNote) : '');
    this.markErrorsSeen();
    if (!draftLocked(d.status) && d.analytics) {
      this.loadPayMethods(false);
      this.loadOwned(false);
    }
  }

  /** Takes the server's state of the draft without touching what is typed. */
  private apply(d: Draft): void {
    this.draft.set(d);
    this.setErrors(d.errors ?? []);
    if (draftPending(d.status)) this.startPolling();
    else this.stopPolling();
  }

  private setErrors(errs: DraftFieldError[]): void {
    this.errors.set(errs);
    this.markErrorsSeen();
  }

  private markErrorsSeen(): void {
    this.errorsAt.set(untracked(this.fieldValues));
  }

  /** The draft's files arrive after its fields: they are what its errors were about. */
  protected loadFiles(): void {
    const id = this.draft()?.id;
    if (!id || this.filesState() === 'loading') return;
    this.filesState.set('loading');
    this.store.files(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (fs) => this.loadedFiles(fs ?? []),
      error: () => this.filesState.set('failed'),
    });
  }

  private loadedFiles(fs: DsFileMeta[]): void {
    this.filesState.set('ready');
    this.files.set(fs);
    const files = untracked(this.fieldValues)['files'];
    this.errorsAt.update((at) => ({ ...at, files }));
    this.loadArchive(true);
  }

  /**
   * Reads the files' list, every 2 s while an archive is being laid out or a
   * file read. The amount follows the archives' total while the draft is
   * edited and the author has not typed over it (owner, 2026-12-21).
   */
  private loadArchive(first = false): void {
    const id = this.draft()?.id;
    if (!id || this.destroyed) return;
    this.archivePoll?.unsubscribe();
    this.archivePoll = timer(first ? 0 : ARCHIVE_POLL_MS, ARCHIVE_POLL_MS).pipe(
      exhaustMap(() => this.store.archive(id, this.currency()).pipe(catchError(() => EMPTY))),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe((v) => {
      this.archive.set(v);
      this.takeArchiveAmount(v, first);
      first = false;
      if (!archivePending(v, this.files())) {
        this.archivePoll?.unsubscribe();
        this.archivePoll = undefined;
      }
    });
  }

  private takeArchiveAmount(v: ArchiveView, first: boolean): void {
    if (!this.editable() || !v.amount || v.amount === this.archiveAmount) return;
    const now = normalizeAmount(this.amountText());
    // On opening, a draft whose amount differs from the archives' was set by hand.
    if (first && now && now !== v.amount) {
      this.archiveAmount = v.amount;
      return;
    }
    if (now && this.archiveAmount !== null && now !== this.archiveAmount) return;
    this.archiveAmount = v.amount;
    this.amountText.set(v.amount);
  }

  protected retryArchive(): void {
    const id = this.draft()?.id;
    if (!id) return;
    this.store.retryArchive(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (v) => {
        this.archive.set(v);
        this.loadArchive();
      },
      error: (err: HttpErrorResponse) => this.failed(err, 'paymentRequests.archive.retryFailed'),
    });
  }

  protected pickCash(ref: string): void {
    const c = (this.context()?.cash ?? []).find((x) => x.ref === ref);
    this.cash.set(c ? { ref: c.ref, name: c.name } : null);
  }

  protected pickFirm(ref: string): void {
    const f = (this.context()?.firms ?? []).find((x) => x.ref === ref);
    this.firm.set(f ? { ref: f.ref, name: f.name } : null);
  }

  protected pickOperation(op: DraftOperation | ''): void {
    if (op === this.operation()) return;
    this.operation.set(op);
    this.analytics.set(null);
    this.newSupplier.set(null);
    this.warehouse.set(null);
    this.analyticsSearch.reset();
    this.warehouseSearch.reset();
    this.resetPayment();
  }

  protected pickAnalytics(ref: string): void {
    if (ref === this.analytics()?.ref) return;
    this.analytics.set(pickOf(this.seenItems.get(ref)));
    this.resetPayment();
    if (this.analytics()) this.loadPayMethods(true);
  }

  protected pickWarehouse(ref: string): void {
    this.warehouse.set(ref ? pickOf(this.seenItems.get(ref)) : null);
  }

  protected pickPayMethod(code: string): void {
    if (code === this.payMethod()) return;
    this.payMethod.set((code || '') as PayMethod | '');
    this.account.set(null);
    this.card.set(null);
    this.paymentUrl.set('');
    this.typingAccount.set(false);
    this.newAccount.set('');
    this.accountSearch.reset();
    this.loadOwned(true);
  }

  protected pickAccount(ref: string): void {
    const a = this.seenItems.get(ref);
    this.account.set(a?.ref ? { ref: a.ref, name: a.iban || a.name } : null);
  }

  protected pickCard(ref: string): void {
    this.card.set(pickOf(this.seenItems.get(ref)));
  }

  private resetPayment(): void {
    this.payMethod.set('');
    this.account.set(null);
    this.card.set(null);
    this.paymentUrl.set('');
    this.typingAccount.set(false);
    this.newAccount.set('');
    this.payMethods.set([]);
    this.payMethodsFailed.set('');
    this.payMethodsLoading.set(false);
    this.payMethodsSeq++;
    this.owned.set([]);
    this.ownedFailed.set('');
    this.ownedLoading.set(false);
    this.ownedSeq++;
    this.accountSearch.reset();
  }

  /** 1C's pay methods for the recipient; one only is picked for the author. */
  protected loadPayMethods(autoPick: boolean): void {
    const a = this.analytics();
    const ownerType = this.draftAnalyticsType();
    if (!a || !ownerType) return;
    const seq = ++this.payMethodsSeq;
    this.payMethodsLoading.set(true);
    this.payMethodsFailed.set('');
    this.store.choices('pay_method', { owner: a.ref, ownerType }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (items) => {
        if (seq !== this.payMethodsSeq) return;
        this.payMethods.set(items);
        this.payMethodsLoading.set(false);
        if (autoPick && items.length === 1 && items[0].code && !this.payMethod()) {
          this.pickPayMethod(items[0].code);
        }
      },
      error: (err) => {
        if (seq !== this.payMethodsSeq) return;
        this.payMethodsLoading.set(false);
        this.payMethodsFailed.set(errorText(err) || this.translate.instant('paymentRequests.form.listFailed'));
      },
    });
  }

  /** The counterparty's accounts or cards; the main one is picked for the author. */
  private loadOwned(autoPick: boolean, preferIban = ''): void {
    const a = this.analytics();
    const method = this.payMethod();
    const seq = ++this.ownedSeq;
    this.owned.set([]);
    this.ownedFailed.set('');
    this.ownedLoading.set(false);
    if (!a || (method !== 'account' && method !== 'card') || (method === 'account' && this.accountByIban())) return;
    this.ownedLoading.set(true);
    this.store.choices(method, { owner: a.ref }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (items) => {
        if (seq !== this.ownedSeq) return;
        this.remember(items);
        this.owned.set(items);
        this.ownedLoading.set(false);
        if (!autoPick) return;
        const byIban = preferIban ? items.find((i) => i.iban && sameValue('iban', i.iban, preferIban)) : undefined;
        const main = byIban ?? items.find((i) => i.main) ?? (items.length === 1 ? items[0] : undefined);
        if (main?.ref && method === 'account') this.pickAccount(main.ref);
        if (main?.ref && method === 'card') this.pickCard(main.ref);
      },
      error: (err) => {
        if (seq !== this.ownedSeq) return;
        this.ownedLoading.set(false);
        this.ownedFailed.set(errorText(err) || this.translate.instant('paymentRequests.form.listFailed'));
      },
    });
  }

  /** The recipient is not in 1C: 1C creates it on send. A new supplier is paid to an account. */
  protected startNewSupplier(): void {
    this.analytics.set(null);
    this.resetPayment();
    this.newSupplier.set({});
    this.payMethod.set('account');
  }

  protected cancelNewSupplier(): void {
    this.newSupplier.set(null);
    this.resetPayment();
  }

  /** The author took the counterparty 1C has (cases 1, 2, 5); a new IBAN goes along as a new account. */
  protected useExisting(e: ExistingSupplier): void {
    this.newSupplier.set(null);
    this.resetPayment();
    this.analytics.set(e.counterparty);
    if (e.iban) {
      this.payMethod.set('account');
      this.typingAccount.set(true);
      this.newAccount.set(e.iban);
    }
    this.loadPayMethods(true);
  }

  protected typeAccount(on: boolean): void {
    this.typingAccount.set(on);
    this.account.set(null);
    this.newAccount.set('');
    if (!on) this.loadOwned(true);
  }

  protected tidyAmount(): void {
    const n = normalizeAmount(this.amountText());
    if (n) this.amountText.set(n);
  }

  private fields(): DraftFields {
    const op = this.operation();
    const method = this.payMethod();
    return {
      cash: this.cash() ?? undefined,
      firm: this.cash() ? undefined : this.firm() ?? undefined,
      operation: op || undefined,
      analyticsType: this.draftAnalyticsType() || undefined,
      analytics: this.newSupplier() ? undefined : this.analytics() ?? undefined,
      warehouse: op === 'expense' ? this.warehouse() ?? undefined : undefined,
      payMethod: method || undefined,
      account: method === 'account' && !this.typingAccount() ? this.account() ?? undefined : undefined,
      card: method === 'card' ? this.card() ?? undefined : undefined,
      paymentUrl: method === 'link' ? this.paymentUrl().trim() || undefined : undefined,
      purpose: this.purpose().trim() || undefined,
      amount: amountForSave(this.amountText()) || undefined,
      comment: this.comment().trim() || undefined,
      newSupplier: this.newSupplier() ?? undefined,
      newAccount: method === 'account' && this.typingAccount() ? this.newAccount().trim() || undefined : undefined,
      document: this.documentRef(),
      fromDocument: this.fromDocument() || undefined,
      confirmed: this.fromDocument() ? this.confirmed() : undefined,
      // A lookup still running is no note yet: its answer saves it.
      parseNote: (this.payeeNote() !== 'matching' && this.payeeNote()) || undefined,
    };
  }

  private documentRef(): DocumentRef | undefined {
    const doc: DocumentRef = {
      number: this.docNumber().trim() || undefined,
      date: this.docDate().trim() || undefined,
      recipientCode: (!this.newSupplier() && this.docCode().replace(/\s+/g, '')) || undefined,
    };
    return doc.number || doc.date || doc.recipientCode ? doc : undefined;
  }

  /**
   * Saves the draft on its own after a pause in editing, so the author can
   * leave at any moment and come back to the same form. One save at a time:
   * what changed while it ran is saved after it. `now` skips the pause — the
   * author is leaving.
   */
  protected autosave(now = false): void {
    if (this.settled === null || this.autosaving() || this.busy() || !untracked(this.editable)) return;
    const key = untracked(this.fieldsKey);
    if (key === this.settled) {
      this.saveFailed.set(false);
      return;
    }
    if (!now && this.destroyed) return;
    this.autosaving.set(true);
    const done = (d?: Draft) => {
      this.autosaving.set(false);
      // The draft as saved, but the errors of a refused Send stay on screen
      // until their own field is edited (liveErrors), not until any edit.
      if (d && !this.destroyed) this.draft.set(d);
      if (key !== this.fieldsKey()) this.autosave(this.destroyed);
    };
    // Not tied to the component: a save started on the way out still lands.
    this.persist().subscribe({
      next: (d) => {
        this.settled = key;
        this.saveFailed.set(false);
        done(d);
      },
      error: (err: HttpErrorResponse) => {
        // Not retried in a loop: the next edit tries again.
        this.saveFailed.set(true);
        if (!this.destroyed) this.failed(err, 'paymentRequests.form.saveFailed');
        done();
      },
    });
  }

  /**
   * Saves what is on screen. The first save creates the draft, and every
   * create goes through one shared promise: an autosave, a Send and a dropped file
   * arriving together make one draft, the later ones saving into it.
   */
  private persist(): Observable<Draft> {
    const id = this.draft()?.id;
    if (id) return this.store.save(id, this.fields());
    if (this.creating) {
      return from(this.creating).pipe(switchMap((d) => this.store.save(d.id, this.fields())));
    }
    const creating = firstValueFrom(this.store.create(this.fields())).then((d) => {
      if (!this.destroyed) this.location.replaceState(`/payment-requests/drafts/${encodeURIComponent(d.id)}`);
      this.apply(d);
      return d;
    });
    this.creating = creating;
    creating.then(() => (this.creating = undefined), () => (this.creating = undefined));
    return from(creating);
  }

  /** For ds-file-drop: the draft must exist before a file can hang off it. */
  protected readonly prepareUpload = (): Promise<string | null> => {
    const id = this.draft()?.id;
    if (id) return Promise.resolve(id);
    return firstValueFrom(this.persist())
      .then((d) => d.id)
      .catch((err) => {
        this.failed(err, 'paymentRequests.form.saveFailed');
        return null;
      });
  };

  /** Saves what is on screen, then sends it. */
  protected send(): void {
    if (this.busy() || !this.canSubmit() || this.uploading() > 0 || this.parseState() === 'reading' || this.sendBlock()) return;
    this.busy.set('send');
    const key = this.fieldsKey();
    this.persist().pipe(
      switchMap((d) => {
        this.settled = key;
        this.saveFailed.set(false);
        this.apply(d);
        return this.store.send(d.id);
      }),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: (d) => {
        this.apply(d);
        this.busy.set(null);
        if (d.status === 'dispute') {
          this.toasts.show(this.translate.instant('paymentRequests.form.dispute.sentToFinance'));
        } else if (d.status === 'sent') {
          this.toasts.success(this.translate.instant('paymentRequests.form.sent', { number: d.onecNumber || '' }));
        } else if (d.status === 'draft' && (d.errors?.length ?? 0) > 0) {
          this.toasts.warning(this.translate.instant('paymentRequests.form.refused'));
        }
      },
      error: (err: HttpErrorResponse) => {
        if (err.status === 422 && err.error?.code === 'finance_review') {
          this.busy.set(null);
          const details = err.error?.details as { reason?: string; comment?: string } | undefined;
          const reason = details?.reason ?? 'supplier_conflict';
          this.toasts.warning(details?.comment
            ? this.translate.instant('paymentRequests.form.dispute.decided', { comment: details.comment })
            : this.translate.instant('paymentRequests.form.financeReview.' + reason));
          // The server noted finance's earlier decision on the draft: show it.
          const id = this.draft()?.id;
          if (id) {
            this.store.get(id).pipe(catchError(() => EMPTY), takeUntilDestroyed(this.destroyRef)).subscribe((d) => this.apply(d));
          }
          return;
        }
        if (err.status === 400 && err.error?.code === 'invalid') {
          this.setErrors((err.error?.details as DraftFieldError[]) ?? []);
          this.busy.set(null);
          this.toasts.warning(this.translate.instant('paymentRequests.form.incomplete'));
          return;
        }
        if (err.status === 409 && err.error?.code === 'archive_busy') {
          this.busy.set(null);
          this.toasts.warning(this.translate.instant('paymentRequests.archive.wait'));
          this.loadArchive();
          return;
        }
        this.failed(err, 'paymentRequests.form.sendFailed');
      },
    });
  }

  /** Takes a queued draft back from the sender, to edit it again. */
  protected cancelSending(): void {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.busy.set('cancel');
    this.store.cancel(d.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (back) => {
        this.apply(back);
        this.busy.set(null);
      },
      error: (err) => this.failed(err, 'paymentRequests.form.cancelFailed'),
    });
  }

  protected async remove(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy() || this.autosaving()) return;
    const ok = await this.dialogs.ask({
      message: this.translate.instant(d.status === 'dispute' ? 'paymentRequests.form.dispute.deleteConfirm' : 'paymentRequests.form.deleteConfirm'),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok || this.destroyed || this.autosaving()) return;
    this.busy.set('delete');
    this.store.remove(d.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busy.set(null);
        this.toasts.success(this.translate.instant('paymentRequests.form.deleted'));
        void this.router.navigateByUrl('/payment-requests');
      },
      error: (err) => this.failed(err, 'paymentRequests.form.deleteFailed'),
    });
  }

  /** A locked draft moved on elsewhere (another tab, the sender): show it as it is now. */
  private failed(err: HttpErrorResponse, key: string): void {
    this.busy.set(null);
    if (this.destroyed) return;
    const id = this.draft()?.id;
    if (err.status === 409 && id) {
      this.toasts.warning(this.translate.instant('paymentRequests.form.locked'));
      this.store.get(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
        next: (d) => this.apply(d),
        error: () => undefined,
      });
      return;
    }
    const why = formUnavailable(err);
    const text = why === 'onec' ? errorText(err) : '';
    this.toasts.danger(text || this.translate.instant(why === 'failed' ? key : 'paymentRequests.form.unavailable.' + why));
  }

  /** Re-reads a waiting draft every 15 s, one request at a time; a failed read waits for the next tick. */
  private startPolling(): void {
    if (this.poll || this.destroyed) return;
    this.poll = timer(POLL_MS, POLL_MS).pipe(
      exhaustMap(() => {
        const id = this.draft()?.id;
        return id ? this.store.get(id).pipe(catchError(() => EMPTY)) : EMPTY;
      }),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe((d) => this.apply(d));
  }

  private stopPolling(): void {
    this.poll?.unsubscribe();
    this.poll = undefined;
  }

  protected onUploaded(f: DsFileMeta): void {
    this.files.update((fs) => [...fs, f]);
    this.loadArchive();
    if (f.mimeType === ZIP_MIME) return;
    if (!this.editable()) return;
    // A read in flight was asked for fewer files: start over with all of them.
    const restart = this.parseState() === 'reading';
    if (restart) this.cancelParse();
    // Photo first, then the form: the first document is read on its own.
    if (restart || (!this.parsed() && this.parseState() !== 'failed')) this.scheduleParse();
  }

  private scheduleParse(): void {
    clearTimeout(this.autoParse);
    this.autoParse = setTimeout(() => {
      if (this.destroyed) return;
      if (this.uploading() > 0) this.scheduleParse();
      else if (this.canParse()) this.parseDocument();
    }, AUTO_PARSE_MS);
  }

  /** Reads the attached document and proposes what it says; only empty fields are filled. */
  protected parseDocument(): void {
    const id = this.draft()?.id;
    if (!id || !this.canParse()) return;
    this.parseState.set('reading');
    this.parseError.set('');
    // What the form held when reading began: a field the author typed into
    // meanwhile is theirs, not the document's.
    const before = this.formText();
    const ids = this.docFiles().length < this.files().length ? this.docFiles().map((f) => f.id) : undefined;
    this.parseSub = this.store.parse(id, ids).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (res) => {
        this.parsed.set(res);
        this.parseState.set('done');
        if (this.editable()) this.applyParse(res, before);
      },
      error: (err: HttpErrorResponse) => {
        this.parseState.set('failed');
        const code = err.error?.code as string | undefined;
        const key = 'paymentRequests.parse.error.' + (code ?? '');
        const text = code ? this.translate.instant(key) : key;
        this.parseError.set(text !== key ? text : errorText(err) || this.translate.instant('paymentRequests.parse.error.failed'));
      },
    });
  }

  private applyParse(res: ParseResult, before: FormText): void {
    const now = this.formText();
    const { fill } = fillPlan(res, before, this.purposeMax);
    const untouched = (k: FillKey) => fill[k] !== undefined && now[k] === before[k];
    if (untouched('docNumber')) this.docNumber.set(fill.docNumber!);
    if (untouched('docDate')) this.docDate.set(fill.docDate!);
    if (untouched('docCode')) this.docCode.set(fill.docCode!);
    if (untouched('amount')) this.amountText.set(fill.amount!);
    if (untouched('purpose')) this.purpose.set(fill.purpose!);
    // The server marks the draft the same way: only a parse that read something.
    if (res.methods.length > 0) this.fromDocument.set(true);
    this.applyPayee(res);
  }

  /** Drops a read in flight: the files it was asked for are no longer the draft's. */
  private cancelParse(): void {
    this.parseSub?.unsubscribe();
    this.parseSub = undefined;
    this.payeeSeq++;
    if (this.parseState() === 'reading') this.parseState.set('idle');
  }

  /**
   * Finds the document's payee in 1C by finance's cases: code and IBAN of one
   * counterparty — it is taken (1), its IBAN new — taken with a new account
   * (2); anything else goes into a new supplier, where the same check shows
   * the conflict (4, finance decides), the candidates (5) or nothing (6). A
   * cost article is no payee; a payee the author already chose is kept.
   */
  private applyPayee(res: ParseResult): void {
    const ok = (f: ParseResult['iban']) => (f && f.check !== 'failed' ? f.value : '');
    const code = ok(res.recipientCode);
    const iban = ok(res.iban);
    const name = res.recipientName?.value ?? '';
    if (!this.operation()) {
      if (!hasPayee(res)) return;
      this.pickOperation('supplier');
    }
    if (this.operation() === 'expense') {
      this.payeeNote.set(hasPayee(res) ? 'costArticle' : '');
      return;
    }
    const s = this.newSupplier();
    if (s) {
      this.newSupplier.set({ ...s, name: s.name || name || undefined, fullName: s.fullName || name || undefined,
        code: s.code || code || undefined, iban: s.iban || iban || undefined });
      this.payeeNote.set('newSupplier');
      return;
    }
    const seq = ++this.payeeSeq;
    if (this.analytics()) {
      // Linked by an earlier read of this document: its note stands.
      if (this.payeeNote() !== 'linked' && this.payeeNote() !== 'addAccount') this.payeeNote.set('kept');
      return;
    }
    if (!code && !iban && !name) return;
    this.payeeNote.set('matching');
    this.store.supplierCheck({ code, iban, name, phone: '' }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (c) => {
        if (seq !== this.payeeSeq) return;
        // The author picked something meanwhile: theirs wins.
        if (this.analytics() || this.newSupplier() || this.operation() !== 'supplier') {
          this.payeeNote.set('kept');
          return;
        }
        if ((c.outcome === 'existing' || c.outcome === 'add_account') && c.counterparty) {
          // 1C's pick as 1C gave it: the document's code stays in docCode, so
          // a difference between the two still shows.
          this.analytics.set(c.counterparty);
          this.resetPayment();
          if (iban) {
            this.payMethod.set('account');
            if (c.outcome === 'add_account') {
              this.typingAccount.set(true);
              this.newAccount.set(iban);
            } else {
              this.loadOwned(true, iban);
            }
          }
          this.loadPayMethods(!iban);
          this.payeeNote.set(c.outcome === 'existing' ? 'linked' : 'addAccount');
          return;
        }
        this.startNewSupplier();
        this.newSupplier.set({ name: name || undefined, fullName: name || undefined, code: code || undefined, iban: iban || undefined });
        this.payeeNote.set('newSupplier');
      },
      error: () => {
        if (seq === this.payeeSeq) this.payeeNote.set('lookupFailed');
      },
    });
  }

  /** Puts the document's value in place of the form's, for a row that differs. */
  protected useParsed(row: ParsedRow): void {
    switch (row.key) {
      case 'docNumber': this.docNumber.set(row.value); break;
      case 'docDate': this.docDate.set(row.value); break;
      case 'amount': this.amountText.set(row.value); this.tidyAmount(); break;
      case 'purpose': this.purpose.set(row.value.slice(0, this.purposeMax)); break;
      case 'name':
      case 'code':
      case 'iban': {
        const s = this.newSupplier();
        if (s) {
          this.newSupplier.set({ ...s, [row.key]: row.value });
        } else if (row.key === 'iban') {
          this.typingAccount.set(true);
          this.account.set(null);
          this.newAccount.set(row.value);
        }
        break;
      }
    }
  }

  protected setConfirmed(k: keyof Critical, on: boolean): void {
    this.confirmed.update((c) => ({ ...c, [k]: on ? this.critical()[k] : undefined }));
  }

  protected skippedText(code: string): string {
    this.i18n.lang();
    const key = 'paymentRequests.parse.skipped.' + code;
    const text = this.translate.instant(key);
    return text === key ? this.translate.instant('paymentRequests.parse.skipped.other') : text;
  }

  /** A file went: the server dropped the reading with it, since it may have been read off that file. */
  protected onDeleted(id: string): void {
    const zip = this.files().some((f) => f.id === id && f.mimeType === ZIP_MIME);
    this.files.update((fs) => fs.filter((f) => f.id !== id));
    this.loadArchive(zip);
    this.cancelParse();
    clearTimeout(this.autoParse);
    this.parsed.set(null);
    this.parseState.set('idle');
    this.parseError.set('');
    this.payeeNote.set('');
  }

  /** Why the last attempt did not reach 1C: a code the server sets, or older free text as is. */
  protected lastErrorText(code: string): string {
    this.i18n.lang();
    const key = 'paymentRequests.form.lastError.' + code;
    const text = this.translate.instant(key);
    return text === key ? code : text;
  }

  /** The error text next to a field, or '' when there is none. */
  protected err(field: string): string {
    this.i18n.lang();
    return (this.grouped()[field] ?? []).map((m) => this.message(m)).join(' ');
  }

  protected filesError(): string {
    this.i18n.lang();
    return filesFieldErrors(this.grouped()['files'] ?? [], !!this.archiveShown()).map((m) => this.message(m)).join(' ');
  }

  private message(m: string): string {
    const key = errorMessageKey(m);
    return key ? this.translate.instant(key) : m;
  }

  /** Card fields named for the author, in their language. */
  protected fillFields(fields: readonly string[]): string {
    this.i18n.lang();
    return fields.map((f) => {
      const key = fillFieldKey(f);
      return key ? this.translate.instant(key) : f;
    }).join(', ');
  }

  protected emptyText(search: ChoiceSearch, rule: 'counterparty' | 'name' | 'iban'): string {
    this.i18n.lang();
    switch (search.state()) {
      case 'searching': return this.translate.instant('paymentRequests.form.search.searching');
      case 'failed': return search.failure() || this.translate.instant('paymentRequests.form.listFailed');
      case 'done': return this.translate.instant('paymentRequests.form.search.nothing');
      default: return this.translate.instant('paymentRequests.form.search.min.' + rule);
    }
  }

  private analyticsOption(i: ChoiceItem): DsSelectOption {
    const codes = [
      i.edrpou ? this.translate.instant('paymentRequests.form.edrpou', { code: i.edrpou }) : '',
      i.inn ? this.translate.instant('paymentRequests.form.inn', { code: i.inn }) : '',
      i.group?.name ?? '',
    ].filter(Boolean);
    return { value: i.ref ?? '', label: i.name, hint: codes.join(' · ') || undefined };
  }

  protected statusToken(d: Draft): string {
    return draftStatusToken(d.status);
  }
}
