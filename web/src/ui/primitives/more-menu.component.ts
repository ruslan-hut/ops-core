import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, ViewEncapsulation,
  afterNextRender, inject, input, output, signal, viewChild,
} from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { dialogOpen } from '../overlay';
import { IconComponent } from './icon.component';

let nextId = 0;

/** One action of `<ds-more-menu>`; `label` is already translated. */
export interface DsMenuAction {
  readonly key: string;
  readonly icon: string;
  readonly label: string;
  readonly danger?: boolean;
  readonly disabled?: boolean;
}

/**
 * The rest of a record's actions, behind one button at the end of its header:
 * the header shows a primary and a secondary, the others live here. Nothing
 * is drawn while there are no actions.
 *
 *   <ds-more-menu ds-page-actions [actions]="more()" (pick)="run($event)" />
 */
@Component({
  selector: 'ds-more-menu',
  imports: [IconComponent, TranslateModule],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    class: 'ds-more',
    '(document:pointerdown)': 'outside($event)',
    '(document:keydown.escape)': 'escape()',
    '(focusout)': 'blurred($event)',
  },
  template: `
    @if (actions().length) {
      <button #trigger type="button" class="ds-more__btn" aria-haspopup="menu"
              [attr.aria-expanded]="open()" [attr.aria-controls]="open() ? menuId : null"
              [attr.aria-label]="'ds.more' | translate" [title]="'ds.more' | translate" [attr.aria-busy]="busy() || null"
              (click)="toggle()" (keydown.arrowDown)="$event.preventDefault(); show()">
        <ds-icon [name]="busy() ? 'hourglass_top' : 'more_horiz'" [size]="20" />
      </button>
      @if (open()) {
        <div #menu class="ds-more__menu" role="menu" [id]="menuId" [attr.aria-label]="'ds.more' | translate"
             (keydown)="walk($event)">
          @for (a of actions(); track a.key) {
            <button type="button" role="menuitem" class="ds-more__item" tabindex="-1"
                    [class.ds-more__item--danger]="a.danger" [disabled]="a.disabled" (click)="choose(a)">
              <ds-icon [name]="a.icon" [size]="18" /><span>{{ a.label }}</span>
            </button>
          }
        </div>
      }
    }
  `,
  styles: [`
    .ds-more { position: relative; display: inline-flex; }
    .ds-more:empty { display: none; }
    .ds-more__btn {
      display: inline-flex; align-items: center; justify-content: center; width: 40px; height: 40px;
      background: none; border: none; border-radius: var(--radius-sm); color: var(--text-secondary); cursor: pointer;
    }
    .ds-more__btn:hover, .ds-more__btn[aria-expanded='true'] { background: var(--surface-sunken); color: var(--text-primary); }
    .ds-more__btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ds-more__menu {
      position: absolute; top: calc(100% + 0.25rem); right: 0; z-index: var(--z-dropdown);
      display: flex; flex-direction: column; width: max-content; min-width: 12rem; max-width: min(20rem, calc(100vw - 2rem)); padding: 0.25rem;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-2);
    }
    .ds-more__item {
      display: flex; align-items: center; gap: 0.5rem; min-height: 40px; padding: 0 0.625rem; text-align: left;
      background: none; border: none; border-radius: var(--radius-sm); cursor: pointer;
      font-family: var(--font-compact); font-size: 0.875rem; color: var(--text-primary);
    }
    .ds-more__item:hover:not(:disabled), .ds-more__item:focus-visible { background: var(--surface-sunken); }
    .ds-more__item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .ds-more__item:disabled { color: var(--text-muted); cursor: default; }
    .ds-more__item--danger { color: var(--status-blocked-fg); }
    @media (min-width: 768px) {
      .ds-more__btn { width: 32px; height: 32px; }
      .ds-more__item { min-height: 32px; }
    }
  `],
})
export class MoreMenuComponent {
  readonly actions = input.required<readonly DsMenuAction[]>();
  /** A picked action is under way: the menu is closed by then, so its button says so. */
  readonly busy = input(false);
  readonly pick = output<string>();

  protected readonly menuId = `ds-more-${nextId++}`;
  protected readonly open = signal(false);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  private readonly trigger = viewChild<ElementRef<HTMLButtonElement>>('trigger');
  private readonly menu = viewChild<ElementRef<HTMLElement>>('menu');

  protected toggle(): void {
    if (this.open()) this.open.set(false);
    else this.show();
  }

  protected show(): void {
    this.open.set(true);
    afterNextRender(() => this.items()[0]?.focus(), { injector: this.injector });
  }

  /** The focus goes back first: what the action opens takes it from there. */
  protected choose(a: DsMenuAction): void {
    this.close();
    this.pick.emit(a.key);
  }

  protected walk(e: KeyboardEvent): void {
    const items = this.items();
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    const to = e.key === 'ArrowDown' ? at + 1 : e.key === 'ArrowUp' ? at - 1
      : e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : null;
    if (to === null || !items.length) return;
    e.preventDefault();
    items[(to + items.length) % items.length].focus();
  }

  protected outside(e: Event): void {
    if (this.open() && !this.host.contains(e.target as Node)) this.open.set(false);
  }

  protected blurred(e: FocusEvent): void {
    const to = e.relatedTarget as Node | null;
    if (to && !this.host.contains(to)) this.open.set(false);
  }

  protected escape(): void {
    if (this.open() && !dialogOpen()) this.close();
  }

  private close(): void {
    this.open.set(false);
    this.trigger()?.nativeElement.focus({ preventScroll: true });
  }

  private items(): HTMLButtonElement[] {
    return Array.from(this.menu()?.nativeElement.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? []);
  }
}
