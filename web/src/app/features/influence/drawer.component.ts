import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, afterNextRender, inject, input, output, signal, viewChild,
} from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { dialogOpen } from '../../../ui/overlay';
import { focusQuietly } from '../../../ui/primitives/tooltip.directive';

/** The red bar the pult puts at the top of the drawer's foot: unsaved changes
 *  on the way out, or a delete to confirm. */
interface Bar {
  text: string;
  yes: string;
  no: string;
  answer: (ok: boolean) => void;
}

/** The first field the pult focuses when a drawer opens. */
const FIRST_FIELD = 'input:not([readonly]):not([disabled]):not([type="hidden"]), select, textarea';

/**
 * Marketing · the pult's side drawer (openDrawer): a white panel at the
 * right, min(600px, 100%) wide, over a dimmed page; the heading and the
 * close circle stay at the top while the card scrolls, the actions at the
 * bottom. Both cards of the section open in it — an ad from the «who does
 * the ad» table, a blogger from the list — so the table under it never moves.
 *
 * As in the pult it opens on its first field, and a way out — the circle, a
 * click on the shade, Esc — with something typed asks first in a red bar at
 * the foot: save, or leave without saving. A delete asks in the same bar
 * (`ask`). Esc belongs to a dialog above it while one is open (ui/overlay.ts).
 */
@Component({
  selector: 'op-inf-drawer',
  imports: [TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'onEsc()' },
  template: `
    <div class="idr__shade" (click)="tryClose()"></div>
    <aside #panel class="idr" role="dialog" aria-modal="true" [attr.aria-label]="heading()"
           (input)="dirty = true" (change)="dirty = true">
      <div class="idr__head">
        <h2 class="idr__title">{{ heading() }}</h2>
        <button type="button" class="idr__x" [attr.aria-label]="'common.close' | translate"
                [title]="'common.close' | translate" (click)="tryClose()">
          <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
            <path d="M3 3l10 10M13 3L3 13" stroke="currentColor" stroke-width="3" stroke-linecap="round" />
          </svg>
        </button>
      </div>
      <div class="idr__body"><ng-content /></div>
      <div #foot class="idr__foot">
        @if (bar(); as b) {
          <div class="idr__confirm" role="alert">
            <span>{{ b.text }}</span>
            <span class="idr__grow"></span>
            <button type="button" class="inf-btn inf-btn--solid" (click)="b.answer(true)">{{ b.yes }}</button>
            <button type="button" class="inf-btn inf-btn--ghost" (click)="b.answer(false)">{{ b.no }}</button>
          </div>
        }
        <ng-content select="[drawerFoot]" />
      </div>
    </aside>
  `,
  styles: [`
    :host { display: contents; }
    .idr__shade {
      position: fixed; inset: 0; z-index: var(--z-drawer);
      background: rgba(0, 0, 0, 0.28);
    }
    /* The pult's .drawer.glass: a white panel with the glass's hairline,
       rim and lift — not a cast shadow. A block, not a flex column: a short
       card keeps its foot right under it, as the pult's does. */
    .idr {
      position: fixed; top: 0; right: 0; bottom: 0; z-index: calc(var(--z-drawer) + 1);
      width: min(600px, 100%); overflow-y: auto; scrollbar-width: thin;
      background: #FFFFFF; border: 1px solid rgba(0, 0, 0, 0.08); border-radius: 26px 0 0 26px;
      box-shadow: var(--mk-rim), var(--mk-lift);
      padding: 0 20px 0 22px; color: #000000; text-align: left; cursor: default;
    }
    .idr__head {
      position: sticky; top: 0; z-index: 6; display: flex; align-items: center; gap: 10px;
      margin: 0 -20px 12px -22px; padding: 16px 20px 10px 22px;
      background: #FFFFFF; border-bottom: 1px solid rgba(0, 0, 0, 0.08); border-radius: 26px 0 0 0;
    }
    .idr__title {
      flex: 1; min-width: 0; margin: 0; overflow-wrap: anywhere;
      font: 800 15px var(--font-sans); text-transform: uppercase; letter-spacing: 0.02em;
    }
    .idr__x {
      flex: none; display: inline-flex; align-items: center; justify-content: center;
      width: 36px; height: 36px; padding: 0 0 2px; border-radius: 50%; cursor: pointer;
      border: 2px solid #000000; background: #E3F0FF; color: #000000;
    }
    .idr__x:hover { background: #CFE4FB; }
    /* Without a foot the card ends 24px above the panel's edge. */
    .idr__body:has(+ .idr__foot:empty) { margin-bottom: 24px; }
    .idr__foot {
      position: sticky; bottom: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 8px;
      margin: 16px -20px 0 -22px; padding: 12px 20px 14px 22px;
      background: #FFFFFF; border-top: 1px solid rgba(0, 0, 0, 0.1);
    }
    .idr__foot:empty { display: none; }
    .idr__confirm {
      display: flex; flex-wrap: wrap; align-items: center; gap: 8px; width: 100%;
      padding: 8px 12px; border-radius: 14px;
      background: rgba(167, 31, 31, 0.1); color: #A71F1F; font-weight: 800;
    }
    .idr__grow { flex: 1; }
  `],
})
export class InfluenceDrawerComponent {
  readonly heading = input('');
  readonly closed = output<void>();
  /** «Save» in the unsaved-changes bar: the card saves as its own button does. */
  readonly save = output<void>();

  protected readonly bar = signal<Bar | null>(null);
  /** Something was typed or picked since the drawer opened. */
  protected dirty = false;

  private readonly host = inject(ElementRef<HTMLElement>);
  private readonly panel = viewChild.required<ElementRef<HTMLElement>>('panel');
  private readonly foot = viewChild.required<ElementRef<HTMLElement>>('foot');
  private readonly i18n = inject(TranslateService);

  constructor() {
    const destroyRef = inject(DestroyRef);
    // The pult focuses the first field the card has. A card that loads its
    // record draws its fields a moment later, so wait for them — briefly.
    afterNextRender(() => {
      const panel = this.panel().nativeElement;
      const focus = (): boolean => {
        if (panel.contains(document.activeElement)) return true;
        const f = panel.querySelector<HTMLElement>(FIRST_FIELD);
        // Quietly: the field's help would cover the heading (tooltip.directive).
        if (f) focusQuietly(f);
        return !!f;
      };
      if (focus()) return;
      const watch = new MutationObserver(() => { if (focus()) stop(); });
      const timer = setTimeout(() => stop(), 3000);
      const stop = (): void => { watch.disconnect(); clearTimeout(timer); };
      watch.observe(panel, { childList: true, subtree: true });
      destroyRef.onDestroy(stop);
    });
  }

  /** The way out, as the pult's tryClose: straight out when nothing changed
   *  or there is no foot to ask in, otherwise the unsaved-changes bar. */
  tryClose(): void {
    if (!this.dirty || !this.hasActions()) {
      this.closed.emit();
      return;
    }
    if (this.bar()) return;
    this.bar.set({
      text: this.translate('influence.drawer.unsaved'),
      yes: this.translate('common.save'),
      no: this.translate('influence.drawer.discard'),
      answer: (ok) => {
        this.bar.set(null);
        if (ok) this.save.emit();
        else this.closed.emit();
      },
    });
  }

  /** A delete confirmed in the foot's red bar, as the pult's delConfirm. */
  ask(text: string, yes: string): Promise<boolean> {
    if (this.bar()) return Promise.resolve(false);
    return new Promise((resolve) => {
      this.bar.set({
        text, yes, no: this.translate('common.cancel'),
        answer: (ok) => { this.bar.set(null); resolve(ok); },
      });
    });
  }

  protected onEsc(): void {
    if (dialogOpen() || !this.host.nativeElement.isConnected) return;
    this.tryClose();
  }

  private hasActions(): boolean {
    return this.foot().nativeElement.querySelector('button') !== null;
  }

  private translate(key: string): string {
    return this.i18n.instant(key);
  }

}
