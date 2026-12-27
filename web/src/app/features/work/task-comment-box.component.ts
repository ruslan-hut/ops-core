import { ChangeDetectionStrategy, Component, ElementRef, ViewChild, computed, inject, input, output, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { TasksStore } from '../../state/tasks.store';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { CommentDraftsService } from './comment-drafts.service';
import { MentionPerson, MentionState, insertMention, mentionAt, mentionAudience, mentionMatches } from './task-mentions';

/**
 * <op-task-comment-box> — the comment composer a list row opens in place, so a
 * comment is left without opening the task. Typing `@` offers the people on
 * the task; a pick puts `@Name` in the text and the email in mentions[], which
 * is what notifies them. Ctrl/Cmd+Enter sends, Esc closes the picker first and
 * the box second. What was typed is kept for the task until it is sent or
 * cancelled with the button. Emits `done` when the box should close.
 */
@Component({
  selector: 'op-task-comment-box',
  standalone: true,
  imports: [TranslateModule, ButtonComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form class="cb" (submit)="$event.preventDefault(); send()">
      <div class="cb__wrap">
        <textarea #area class="cb__input" rows="2" [id]="'cb-' + task().id"
                  [value]="text()"
                  (input)="onInput($event)"
                  (keydown)="onKey($event)"
                  (blur)="picker.set(null)"
                  [attr.aria-label]="'taskInline.comment.placeholder' | translate"
                  [placeholder]="'taskInline.comment.placeholder' | translate"></textarea>
        @if (matches().length > 0) {
          <ul class="cb__picker" role="listbox" (mousedown)="$event.preventDefault()">
            @for (p of matches(); track p.email; let i = $index) {
              <li>
                <button type="button" class="cb__pick" [class.cb__pick--on]="i === active()"
                        (click)="pick(p)">
                  <span class="cb__pick-name">{{ p.name }}</span>
                  <span class="cb__pick-email">{{ p.email }}</span>
                </button>
              </li>
            }
          </ul>
        }
      </div>
      <div class="cb__actions">
        <span class="cb__tip ds-hint">{{ 'taskInline.comment.mentionTip' | translate }}</span>
        <ds-button variant="ghost" size="sm" (click)="cancel()">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="primary" size="sm" type="submit" [disabled]="!text().trim() || busy()" [loading]="busy()">
          {{ 'taskInline.comment.send' | translate }}
        </ds-button>
      </div>
    </form>
  `,
  styles: [`
    :host { display: block; }
    .cb { display: flex; flex-direction: column; gap: 0.5rem; padding-top: 0.625rem; }
    .cb__wrap { position: relative; }
    .cb__input {
      width: 100%; min-height: 3.5rem; resize: vertical;
      padding: 0.5rem 0.625rem; font: inherit; font-size: 0.875rem;
      color: var(--text-primary); background: var(--surface-raised);
      border: 1px solid var(--border-strong); border-radius: var(--radius-md);
    }
    .cb__input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .cb__picker {
      position: absolute; left: 0; top: calc(100% + 4px); z-index: var(--z-dropdown);
      min-width: 16rem; max-width: 100%; margin: 0; padding: 0.25rem; list-style: none;
      background: var(--surface-overlay); border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md); box-shadow: var(--shadow-3);
    }
    .cb__pick {
      display: flex; flex-direction: column; align-items: flex-start; gap: 0.0625rem;
      width: 100%; padding: 0.375rem 0.5rem; border: none; border-radius: var(--radius-sm);
      background: transparent; color: var(--text-primary); cursor: pointer; text-align: left; font: inherit;
    }
    .cb__pick:hover, .cb__pick--on { background: var(--surface-sunken); }
    .cb__pick-name { font-size: 0.875rem; font-weight: 500; }
    .cb__pick-email { font-size: 0.75rem; color: var(--text-muted); }
    .cb__actions { display: flex; align-items: center; justify-content: flex-end; gap: 0.5rem; flex-wrap: wrap; }
    .cb__tip { margin-right: auto; }
  `],
})
export class TaskCommentBoxComponent {
  readonly task = input.required<TaskSummary>();
  readonly done = output<void>();

  private readonly tasks = inject(TasksStore);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly drafts = inject(CommentDraftsService);
  @ViewChild('area') private area?: ElementRef<HTMLTextAreaElement>;

  protected readonly text = signal('');
  protected readonly busy = signal(false);
  protected readonly picker = signal<MentionState | null>(null);
  protected readonly active = signal(0);
  private mentions: string[] = [];

  private readonly audience = computed(() => mentionAudience(this.task()));
  protected readonly matches = computed<MentionPerson[]>(() => {
    const p = this.picker();
    return p ? mentionMatches(this.audience(), p.fragment) : [];
  });

  ngOnInit(): void {
    const draft = this.drafts.get(this.task().id);
    if (!draft) return;
    this.text.set(draft.text);
    this.mentions = [...draft.mentions];
  }

  ngAfterViewInit(): void {
    setTimeout(() => {
      const ta = this.area?.nativeElement;
      ta?.focus();
      ta?.setSelectionRange(ta.value.length, ta.value.length);
    });
  }

  private keep(): void { this.drafts.set(this.task().id, { text: this.text(), mentions: this.mentions }); }

  /** The button drops the text; Esc only closes the box. */
  protected cancel(): void {
    this.drafts.clear(this.task().id);
    this.done.emit();
  }

  protected onInput(ev: Event): void {
    const ta = ev.target as HTMLTextAreaElement;
    this.text.set(ta.value);
    this.keep();
    this.picker.set(mentionAt(ta.value, ta.selectionStart ?? 0));
    this.active.set(0);
  }

  protected onKey(e: KeyboardEvent): void {
    const m = this.matches();
    if (m.length > 0) {
      if (e.key === 'ArrowDown') { e.preventDefault(); this.active.set((this.active() + 1) % m.length); return; }
      if (e.key === 'ArrowUp') { e.preventDefault(); this.active.set((this.active() - 1 + m.length) % m.length); return; }
      if (e.key === 'Enter' || e.key === 'Tab') { e.preventDefault(); this.pick(m[this.active()]); return; }
    }
    if (e.key === 'Escape') {
      e.stopPropagation();
      if (this.picker()) this.picker.set(null); else this.done.emit();
      return;
    }
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); this.send(); }
  }

  protected pick(p: MentionPerson): void {
    const state = this.picker();
    if (!state) return;
    const next = insertMention(this.text(), state, p);
    this.text.set(next.text);
    if (!this.mentions.includes(p.email)) this.mentions = [...this.mentions, p.email];
    this.keep();
    this.picker.set(null);
    const ta = this.area?.nativeElement;
    if (ta) {
      ta.value = next.text;
      ta.focus();
      ta.setSelectionRange(next.cursor, next.cursor);
    }
  }

  protected send(): void {
    const text = this.text().trim();
    if (!text || this.busy()) return;
    // Only names still in the text count — a mention typed and then deleted
    // must not notify anyone.
    const mentions = this.mentions.filter((email) => {
      const p = this.audience().find((a) => a.email === email);
      return p ? text.includes('@' + (p.name || p.email).split(/\s+/)[0]) : false;
    });
    this.busy.set(true);
    // Out of the drafts while it is on its way: a box reopened meanwhile must
    // not offer the same comment again.
    this.drafts.clear(this.task().id);
    this.tasks.addComment(this.task().id, text, mentions).subscribe({
      next: () => {
        this.busy.set(false);
        this.text.set('');
        this.mentions = [];
        this.toasts.success(this.translate.instant('taskInline.comment.sent'));
        this.done.emit();
      },
      error: () => {
        this.busy.set(false);
        if (!this.drafts.get(this.task().id)) this.keep();
        this.toasts.danger(this.translate.instant('taskInline.comment.failed'));
      },
    });
  }
}
