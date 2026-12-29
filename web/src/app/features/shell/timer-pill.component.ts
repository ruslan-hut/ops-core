import { ChangeDetectionStrategy, Component, ElementRef, OnInit, computed, effect, inject, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { RunningTimer, TimerStore } from '../../state/timer.store';
import { TasksStore } from '../../state/tasks.store';
import { SessionStore } from '../../state/session.store';
import { formatElapsed, formatMinutes } from '../../shared/duration';
import { Task } from '../../shared/models';
import { justLoggedEntry } from '../../shared/time-entry';
import { timerLevel } from '../../shared/timer-level';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageFrameService } from '../../../ui/primitives/page-frame.service';
import { ToastService } from '../../../ui/primitives/toast.service';

/**
 * The running-stopwatch indicator: a small pill fixed above every screen,
 * rendered only while the caller's clock is running.
 *
 * It exists because the clock is started inside the task drawer and then the
 * user navigates away. Without a persistent marker the only evidence that time
 * is being recorded is a panel they closed — which is how a timer gets left
 * running overnight and the log stops being trusted.
 *
 * Two affordances, matching the two things a person wants from a clock they can
 * see: **which task** (the body deep-links to `/work/board?open=<id>`, the same
 * link the command palette and notifications use) and **stop**.
 *
 * Stop opens the same one-line note field the drawer shows, because the moment
 * you stop is the only moment you still remember what the span was — sending
 * people to the drawer to write it down meant the note never got written, and
 * an hour in the log with nothing attached to it is the entry nobody can audit
 * later. Enter saves, Escape backs out without stopping.
 *
 * Discard sits next to save, because the span you want to throw away is
 * almost always the one still running — a clock left going overnight — and
 * the pill is where you notice it. It asks first: discard is the only button
 * here that destroys something, and it is one pixel from the one that saves.
 *
 * What stays in the drawer is everything that isn't the span you just ran:
 * editing earlier entries, adding time by hand. That is log maintenance, it
 * needs the log in front of you, and folding it in here would make this a
 * second, competing tracker UI.
 *
 * Lives in the shell, so a navigation never loses a half-typed note, and
 * stands in the header row of a screen built on `<ds-page>`, beside its
 * actions. A screen not moved onto the frame yet has no such place: there it
 * floats at the top centre of the content column. On a phone it docks under
 * the top bar on every screen.
 *
 * --z-timer: above page content and the FAB, below drawers, the palette / quick-create
 * / modals, so an overlay's scrim covers it like everything else.
 */
@Component({
  selector: 'op-timer-pill',
  standalone: true,
  imports: [FormsModule, TranslateModule, IconComponent],
  template: `
    @if (running(); as r) {
      <!-- Deliberately not a live region: role="status" would make a screen
           reader announce the elapsed figure once a second. The clock is on
           the button's label instead, so it is read on focus, when asked
           for. -->
      <div class="tmp" [class.tmp--inline]="!!slot()" [class.tmp--warn]="level() === 'warn'" [class.tmp--alarm]="level() === 'alarm'">
        @if (stopOpen()) {
          <form class="tmp__form" (submit)="submitStop(r, $event)">
            <span class="tmp__dot" aria-hidden="true"></span>
            <span class="tmp__elapsed ds-tabular">{{ elapsed() }}</span>
            @if (!confirmDiscard()) {
            <input #note
                   class="tmp__note"
                   [(ngModel)]="comment" name="stopComment"
                   [placeholder]="'taskPanel.time.commentPlaceholder' | translate"
                   [attr.aria-label]="'taskPanel.time.commentPlaceholder' | translate"
                   [disabled]="busy()"
                   (keydown.escape)="cancelStop()" />
            }
            @if (confirmDiscard()) {
              <span class="tmp__confirm">{{ 'timerPill.discardConfirm' | translate }}</span>
              <button type="button" class="tmp__stop tmp__stop--danger" (click)="discard(r)"
                      [disabled]="busy()"
                      [attr.aria-label]="'taskPanel.time.discard' | translate"
                      [attr.title]="'taskPanel.time.discard' | translate">
                <ds-icon name="delete_forever" [size]="20" />
              </button>
              <button type="button" class="tmp__cancel" (click)="confirmDiscard.set(false)"
                      [disabled]="busy()"
                      [attr.aria-label]="'common.cancel' | translate"
                      [attr.title]="'common.cancel' | translate">
                <ds-icon name="close" [size]="18" />
              </button>
            } @else {
              <button type="submit" class="tmp__stop tmp__stop--save" [disabled]="busy()"
                      [attr.aria-label]="'taskPanel.time.stopAndSave' | translate"
                      [attr.title]="'taskPanel.time.stopAndSave' | translate">
                <ds-icon name="stop_circle" [size]="20" />
              </button>
              <button type="button" class="tmp__cancel tmp__cancel--danger"
                      (click)="confirmDiscard.set(true)" [disabled]="busy()"
                      [attr.aria-label]="'taskPanel.time.discard' | translate"
                      [attr.title]="'taskPanel.time.discard' | translate">
                <ds-icon name="delete" [size]="18" />
              </button>
              <button type="button" class="tmp__cancel" (click)="cancelStop()" [disabled]="busy()"
                      [attr.aria-label]="'common.cancel' | translate"
                      [attr.title]="'common.cancel' | translate">
                <ds-icon name="close" [size]="18" />
              </button>
            }
          </form>
        } @else {
          <button type="button" class="tmp__main" (click)="openTask(r)"
                  [attr.aria-label]="'timerPill.runningOn' | translate: { title: r.title, elapsed: elapsed() }"
                  [attr.title]="'timerPill.openTask' | translate">
            <span class="tmp__dot" aria-hidden="true"></span>
            <span class="tmp__elapsed ds-tabular">{{ elapsed() }}</span>
            <span class="tmp__title">{{ r.title }}</span>
          </button>
          <button type="button" class="tmp__stop" (click)="askStop()" [disabled]="busy()"
                  [attr.aria-label]="'taskPanel.time.stop' | translate"
                  [attr.title]="'taskPanel.time.stop' | translate">
            <ds-icon name="stop_circle" [size]="20" />
          </button>
        }
      </div>
    }
  `,
  styles: [`
    /* Top centre, floating over the page's own top padding.
       Horizontally it is centred on the *content column*, not the viewport:
       the 248px sidebar is part of the window but not part of what the user
       is reading, and centring on the viewport would leave the pill visibly
       left of the page it belongs to. Vertically it sits in the gap above
       the page header, between the two things a header puts at its edges —
       the title on the left, the page action on the right — so it lands in
       whitespace rather than on either of them.

       The bottom-left corner it used to occupy was the wrong end of the
       screen twice over: on mobile it crowded the FAB above the bottom nav,
       and on the board it sat on top of the bulk-actions bar. */
    .tmp {
      position: fixed;
      top: 0.5rem;
      left: calc(50% + 124px);
      transform: translateX(-50%);
      z-index: var(--z-timer);
      display: flex;
      align-items: center;
      max-width: calc(100vw - 248px - 2.5rem);
      background: var(--surface-raised);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-pill);
      box-shadow: var(--shadow-2);
      overflow: hidden;
    }

    /* In the header row it is one more item of the row. */
    .tmp--inline {
      position: static; transform: none; z-index: auto;
      height: 32px; max-width: 100%;
      border-color: transparent; box-shadow: var(--shadow-card);
    }

    /* Run long: the pill takes the warning, then the alarm surface, and the
       dot and the clock its ink — the change is the whole pill, not a badge
       on it, so it is caught out of the corner of an eye. */
    .tmp--warn  { background: var(--timer-warn-bg);  border-color: var(--timer-warn-border); }
    .tmp--alarm { background: var(--timer-alarm-bg); border-color: var(--timer-alarm-border); }
    .tmp--warn  .tmp__dot     { background: var(--timer-warn-fg); }
    .tmp--alarm .tmp__dot     { background: var(--timer-alarm-fg); }
    .tmp--warn  .tmp__elapsed { color: var(--timer-warn-fg); }
    .tmp--alarm .tmp__elapsed { color: var(--timer-alarm-fg); }
    .tmp--warn  .tmp__title,
    .tmp--alarm .tmp__title   { color: var(--text-secondary); }

    .tmp__main {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      min-width: 0;
      padding: 0.4375rem 0.5rem 0.4375rem 0.75rem;
      background: transparent;
      border: none;
      color: var(--text-primary);
      cursor: pointer;
      font-family: var(--font-compact);
      font-size: 0.8125rem;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .tmp__main:hover { background: var(--surface-sunken); }

    /* The one moving part: a clock that isn't visibly alive reads as a stale
       badge, and this is the signal the user is meant to catch out of the
       corner of their eye. */
    .tmp__dot {
      width: 8px; height: 8px;
      flex-shrink: 0;
      border-radius: 50%;
      background: var(--status-in-progress-fg);
      animation: tmp-pulse 2s var(--motion-ease) infinite;
    }
    @keyframes tmp-pulse {
      0%, 100% { opacity: 1; transform: scale(1); }
      50%      { opacity: 0.45; transform: scale(0.8); }
    }
    @media (prefers-reduced-motion: reduce) {
      .tmp__dot { animation: none; }
    }

    .tmp__elapsed {
      font-weight: 600;
      font-variant-numeric: tabular-nums;
      color: var(--text-primary);
    }
    /* The title is what gives up width: it is the one part a reader can do
       without, and keeping the pill narrow is what keeps it clear of the
       page header's title and action at the narrowest desktop width. */
    .tmp__title {
      min-width: 0;
      max-width: 10rem;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      color: var(--text-muted);
    }

    .tmp__stop {
      display: flex; align-items: center; justify-content: center;
      width: 36px;
      align-self: stretch;
      flex-shrink: 0;
      background: transparent;
      border: none;
      border-left: 1px solid var(--border-subtle);
      color: var(--text-secondary);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .tmp__stop:hover:not(:disabled) {
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
    }
    .tmp__stop:disabled { opacity: 0.5; cursor: not-allowed; }

    /* ── Stop form ──────────────────────────────────────────────────────
       Same shell as the resting pill, so stopping doesn't feel like a
       different control appearing: the dot and the clock stay exactly where
       they were and the title's width becomes the note field. */
    .tmp__form {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      min-width: 0;
      padding-left: 0.75rem;
    }
    .tmp__note {
      flex: 1;
      min-width: 0;
      width: 13rem;
      padding: 0.4375rem 0;
      background: transparent;
      border: none;
      color: var(--text-primary);
      font-family: var(--font-compact);
      font-size: 0.8125rem;
    }
    .tmp__note::placeholder { color: var(--text-muted); }
    /* The field has no border of its own — the pill is the border — so focus
       is drawn as an underline rather than as the browser's ring around a
       control that doesn't look like one. */
    .tmp__note:focus {
      outline: none;
      box-shadow: inset 0 -1px 0 0 var(--accent);
    }
    .tmp__note:disabled { opacity: 0.5; }

    /* Confirming is the primary act here, so it carries the accent rather
       than waiting for a hover to say it is the one that commits. */
    .tmp__stop--save { color: var(--accent); }
    /* The destructive confirm is the only red thing in the pill, and it is
       red before the hover, not after it. */
    .tmp__stop--danger { color: var(--status-blocked-fg); }
    .tmp__stop--danger:hover:not(:disabled) {
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
    }
    .tmp__cancel--danger:hover:not(:disabled) {
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
    }
    .tmp__confirm {
      padding: 0.4375rem 0;
      font-size: 0.8125rem;
      color: var(--text-primary);
      white-space: nowrap;
    }

    .tmp__cancel {
      display: flex; align-items: center; justify-content: center;
      width: 32px;
      align-self: stretch;
      flex-shrink: 0;
      background: transparent;
      border: none;
      border-left: 1px solid var(--border-subtle);
      color: var(--text-muted);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .tmp__cancel:hover:not(:disabled) {
      background: var(--surface-sunken);
      color: var(--text-primary);
    }
    .tmp__cancel:disabled { opacity: 0.5; cursor: not-allowed; }

    /* Mobile: no sidebar, so centre on the viewport — and sit just below the
       fixed top bar rather than under it, since that bar carries the search
       and the notification bell. A phone has no empty band above the page
       header to float in, so the shell pushes its content down by
       --timer-clearance while a clock runs (see .shell--timer) and the pill
       docks in the space that frees instead of covering the eyebrow and h1. */
    @media (max-width: 767.98px) {
      .tmp {
        top: calc(48px + env(safe-area-inset-top, 0) + 0.5rem);
        left: 50%;
        max-width: calc(100vw - 2rem);
      }
      .tmp__title { max-width: 7rem; }
      /* The note is the whole point of the form, so on a phone it takes the
         width the title gave up rather than being sized for a desktop pill. */
      .tmp__note { width: auto; }
      .tmp__form { gap: 0.375rem; padding-left: 0.625rem; }
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimerPillComponent implements OnInit {
  private readonly timers = inject(TimerStore);
  private readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly running = this.timers.running;
  protected readonly busy = signal(false);

  /** Whether the pill is showing its stop form rather than resting. */
  protected readonly stopOpen = signal(false);
  /** Second step of discard: the span is about to be thrown away, say so
   *  before doing it. The button sits beside the one that saves, and the two
   *  outcomes are not equally recoverable. */
  protected readonly confirmDiscard = signal(false);
  protected comment = '';

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly frame = inject(PageFrameService);
  protected readonly slot = computed(() => (this.running() ? this.frame.headerSlot() : null));
  private home: HTMLElement | null = null;

  /** The element itself moves, not a copy of it: the note being typed and the
   *  stop form go along. */
  private readonly place = effect(() => {
    const slot = this.slot();
    this.home ??= this.host.parentElement;
    const to = slot ?? this.home;
    if (!to || this.host.parentElement === to) return;
    const typing = this.host.contains(document.activeElement);
    to.append(this.host);
    if (typing) this.noteEl()?.nativeElement.focus();
  });

  private readonly noteEl = viewChild<ElementRef<HTMLInputElement>>('note');

  /** Put the cursor in the note the moment the form appears — the stop button
   *  was the click, so the next thing the user wants is to type. */
  private readonly focusNote = effect(() => {
    this.noteEl()?.nativeElement.focus();
  });

  /** A clock that stops somewhere else — another tab, the task drawer — takes
   *  the form down with it, so a stale note can't be submitted against a span
   *  that no longer exists. */
  private readonly closeOnTimerGone = effect(() => {
    if (!this.running()) this.resetStopForm();
  });

  ngOnInit(): void {
    // Cold read on first mount, so a reload on any screen — including the ones
    // that never fetch /tasks — still shows the clock. Silent on error.
    this.timers.refresh();
  }

  /** Ticks once a second, and only while a clock is actually running — an
   *  interval kept alive on every screen for a pill that isn't rendered is a
   *  battery drain for nothing. */
  private readonly now = signal(Date.now());
  private readonly driveTick = effect((onCleanup) => {
    if (!this.running()) return;
    const id = setInterval(() => this.now.set(Date.now()), 1000);
    onCleanup(() => clearInterval(id));
  });

  /** A clock that has run long looks different — past 2 hours a warning,
   *  past 8 an alarm — so twenty minutes and twenty hours don't read alike. */
  protected readonly level = computed(() => {
    const r = this.running();
    return r ? timerLevel(r.startedAt, this.now()) : 'normal';
  });

  protected readonly elapsed = computed(() => {
    const r = this.running();
    return r ? formatElapsed(r.startedAt, this.now()) : '';
  });

  /** The canonical task deep-link — same URL the command palette and the
   *  notification rows use, so the drawer opens over whichever board view the
   *  user had. */
  protected openTask(r: RunningTimer): void {
    void this.router.navigate(['/work', 'board'], { queryParams: { open: r.taskId } });
  }

  /** Opens the note field. Stopping is deliberately not immediate: the note is
   *  worth more at this moment than at any later one, and a one-line field is
   *  a cheaper thing to dismiss than a lost description is to reconstruct. */
  protected askStop(): void {
    this.stopOpen.set(true);
  }

  /** Backs out without stopping — the clock keeps running. */
  protected cancelStop(): void {
    if (this.busy()) return;
    this.resetStopForm();
  }

  private resetStopForm(): void {
    this.stopOpen.set(false);
    this.confirmDiscard.set(false);
    this.comment = '';
  }

  /** Throws the running span away without recording it — the escape hatch for
   *  a clock left going overnight, which is the case the pill exists to make
   *  visible in the first place. */
  protected discard(r: RunningTimer): void {
    if (this.busy()) return;
    this.busy.set(true);
    this.tasks.stopTimer(r.taskId, '', true).subscribe({
      next: () => {
        this.busy.set(false);
        this.resetStopForm();
        this.toasts.success(this.translate.instant('timerPill.discarded'));
      },
      error: (e) => {
        this.busy.set(false);
        // Already stopped elsewhere: there is nothing left to discard, and
        // that is the outcome the user asked for anyway.
        if (e?.error?.code === 'no_timer') {
          this.timers.refresh();
          this.resetStopForm();
          return;
        }
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  /** Stops and records the span, with the note if one was typed. The pill
   *  vanishes on success, so the toast is what confirms the amount that landed
   *  in the log. */
  protected submitStop(r: RunningTimer, ev: Event): void {
    ev.preventDefault();
    if (this.busy()) return;
    this.busy.set(true);
    this.tasks.stopTimer(r.taskId, this.comment.trim()).subscribe({
      next: (t) => {
        this.busy.set(false);
        this.resetStopForm();
        const e = justLoggedEntry(t, this.session.user()?.email ?? '');
        if (e?.truncated) {
          // Recorded less than the clock measured: say so, and how to add the rest.
          this.toasts.warning(this.translate.instant('timerPill.truncated', {
            amount: formatMinutes(e.minutes), measured: formatMinutes(e.measuredMinutes),
          }));
          return;
        }
        this.toasts.success(e === null
          ? this.translate.instant('timerPill.stopped')
          : this.translate.instant('timerPill.stoppedWith', { amount: formatMinutes(e.minutes) }));
      },
      error: (e) => {
        this.busy.set(false);
        // 409 no_timer means it was already stopped elsewhere (another tab, or
        // the drawer). Nothing went wrong — re-read and let the pill go.
        if (e?.error?.code === 'no_timer') {
          this.timers.refresh();
          this.resetStopForm();
          return;
        }
        // Anything else leaves the form open with the note still in it, so a
        // retry doesn't cost the user what they just typed.
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }


}
