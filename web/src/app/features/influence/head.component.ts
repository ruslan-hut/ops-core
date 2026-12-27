import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

/**
 * Marketing · the heading on a block, the way the MVP pult writes one: a mark,
 * the name in small bold upper-case, and under it the line that says what the
 * block is for.
 *
 * The mark is either one of the pult's own icons (`icon`, a file in
 * assets/influence) or an emoji (`mark`). Both are decoration and hidden from
 * assistive tech: the heading text alone names the block. Emoji are allowed
 * here and nowhere else in the app — that is the Z2 exception, and the CI
 * guard exempts this folder for it.
 */
@Component({
  selector: 'op-inf-head',
  standalone: true,
  imports: [TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ih">
      <div class="ih__main">
        <h2 class="ih__row">
          @if (icon()) {
            <img class="ih__icon" [src]="src()" alt="" aria-hidden="true" />
          } @else {
            <span class="ih__mark" aria-hidden="true">{{ mark() }}</span>
          }
          {{ label() | translate: labelArgs() }}
        </h2>
        @if (sub()) {
          <p class="ih__sub">{{ sub() | translate: subArgs() }}</p>
        }
      </div>
      <div class="ih__right"><ng-content /></div>
    </div>
  `,
  styles: [`
    /* The pult's band head: the mark sits on the same line as the name (its
       owner asked for that on 27.10.2026 — no icon tile above the title),
       the line under it says what the block is for, and the right-hand slot
       carries whatever that block reports — «last updated», a sort. */
    .ih {
      display: flex; align-items: flex-start; flex-wrap: nowrap; gap: 12px;
      margin: 0 2px 14px;
    }
    .ih__main { flex: 1 1 auto; min-width: 0; }
    .ih__right { flex: none; margin-left: auto; }
    .ih__right:empty { display: none; }
    .ih__row {
      margin: 0 0 2px;
      font-size: 14px; font-weight: 700;
      text-transform: uppercase; letter-spacing: 0.04em;
      color: var(--text-primary); text-wrap: balance;
    }
    .ih__mark {
      font-size: 17px; line-height: 1; margin-right: 6px;
      text-transform: none;
    }
    /* Tailwind's preflight makes every img a block; the pult's mark sits on
       the same line as the name, so this one goes back to inline. */
    .ih__icon {
      display: inline-block;
      width: 26px; height: 26px; vertical-align: -7px; margin-right: 8px;
    }
    .ih__sub { margin: 0; font-size: 12px; color: var(--text-secondary); }
  `]
})
export class InfluenceHeadComponent {
  /** An emoji, when the block has no icon of its own. */
  readonly mark = input<string>('');
  /** One of the pult's icons, by file name without the extension. */
  readonly icon = input<string>('');
  /** i18n key of the block's name. */
  readonly label = input.required<string>();
  /** Interpolation for the name — the month, the country. */
  readonly labelArgs = input<Record<string, unknown>>({});
  /** i18n key of the line under it, the pult's own wording. */
  readonly sub = input<string>('');
  /** Interpolation for that line. */
  readonly subArgs = input<Record<string, unknown>>({});

  protected readonly src = computed(() => `assets/influence/${this.icon()}.svg`);
}
