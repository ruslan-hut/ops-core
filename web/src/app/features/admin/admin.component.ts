import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, ElementRef, afterNextRender, inject } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import { TranslateModule } from '@ngx-translate/core';

import { ADMIN_PAGES } from '../../core/nav.model';
import { IconComponent } from '../../../ui';

/**
 * Administration — one sidebar entry, its own sub-menu. The host owns only the
 * menu; each page keeps its own header, toolbar and body as a lazily-loaded
 * child route, the way it did as a top-level screen.
 *
 * The menu is a column beside the page from 1024px, and a strip above it
 * below that — navigation inside the screen, like the board's lane strip.
 *
 * The host also sets the section's type: Fira Sans for text and figures,
 * tabular digits throughout (see the styles).
 */
@Component({
  selector: 'op-admin',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslateModule, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="adm">
      <nav class="adm__nav" [attr.aria-label]="'nav.admin' | translate">
        <div class="adm__caption">{{ 'nav.admin' | translate }}</div>
        @for (p of pages; track p.path; let i = $index) {
          @if (p.group && p.group !== pages[i - 1]?.group) {
            <div class="adm__group">{{ p.group | translate }}</div>
          }
          <a class="adm__link"
             [routerLink]="'/admin/' + p.path"
             routerLinkActive="adm__link--active"
             ariaCurrentWhenActive="page">
            <ds-icon [name]="p.icon" [size]="18" />
            <span>{{ p.key | translate }}</span>
          </a>
        }
      </nav>
      <div class="adm__body">
        <router-outlet />
      </div>
    </div>
  `,
  styles: [`
    /* Administration reads densely: the text and display roles take Fira Sans
       for the whole section (custom properties inherit into every page and
       dialog rendered under the host), and every figure is tabular so columns
       of numbers line up. docs/DESIGN_POLICY.md §1 records the exception. */
    .adm {
      --font-sans: var(--font-compact);
      --font-display: var(--font-compact);
      font-family: var(--font-sans);
      font-variant-numeric: tabular-nums lining-nums;
      display: flex; flex-direction: column; min-height: 100%;
    }
    .adm__nav {
      display: flex; gap: 0.25rem;
      overflow-x: auto; scrollbar-width: none;
      padding: 0.75rem 1.25rem 0;
    }
    .adm__nav::-webkit-scrollbar { display: none; }
    .adm__caption, .adm__group { display: none; }
    .adm__link {
      display: inline-flex; align-items: center; gap: 0.5rem; flex: none;
      min-height: 2rem; padding: 0.25rem 0.75rem;
      border-radius: var(--radius-md);
      font-family: var(--font-compact); font-size: 0.8125rem;
      color: var(--text-secondary); text-decoration: none; white-space: nowrap;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .adm__link:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .adm__link:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .adm__link--active,
    .adm__link--active:hover { background: var(--domain-admin-soft); color: var(--domain-admin); font-weight: 600; }
    .adm__body { flex: 1 1 auto; min-width: 0; }

    @media (min-width: 1024px) {
      .adm { display: grid; grid-template-columns: 13rem minmax(0, 1fr); align-items: start; }
      .adm__nav {
        position: sticky; top: 0;
        flex-direction: column; overflow: visible;
        padding: 2rem 0 2rem 1.25rem;
      }
      .adm__caption {
        display: block;
        padding: 0 0.75rem 0.5rem;
        font-family: var(--font-compact-narrow);
        font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.06em; text-transform: uppercase;
        color: var(--domain-admin);
      }
      .adm__group {
        display: block;
        padding: 0.75rem 0.75rem 0.25rem;
        font-family: var(--font-compact-narrow);
        font-size: 0.6875rem; letter-spacing: 0.06em; text-transform: uppercase;
        color: var(--text-muted);
      }
      .adm__link { display: flex; white-space: normal; line-height: 1.25; }
    }
  `]
})
export class AdminComponent {
  protected readonly pages = ADMIN_PAGES;
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly doc = inject(DOCUMENT);

  constructor() {
    afterNextRender(() => {
      this.revealActive();
      // An icon is as wide as its ligature's letters until the icon font is in.
      this.doc.fonts?.ready.then(() => this.revealActive());
    });
    inject(Router).events
      .pipe(filter((e) => e instanceof NavigationEnd), takeUntilDestroyed())
      .subscribe(() => setTimeout(() => this.revealActive()));
  }

  /** On the strip, a page past the right edge would be current yet unseen;
   *  scroll the strip itself, never the page. The current page is read off
   *  the address rather than routerLinkActive's class, which the first render
   *  of a cold load runs ahead of. */
  private revealActive(): void {
    const nav = this.host.nativeElement.querySelector<HTMLElement>('.adm__nav');
    if (!nav || nav.scrollWidth <= nav.clientWidth) return;
    const path = this.doc.location.pathname;
    const i = this.pages.findIndex((p) => path === '/admin/' + p.path || path.startsWith('/admin/' + p.path + '/'));
    const link = i < 0 ? null : nav.querySelectorAll<HTMLElement>('.adm__link')[i];
    if (!link) return;
    const n = nav.getBoundingClientRect();
    const l = link.getBoundingClientRect();
    nav.scrollLeft += l.left - n.left - (n.width - l.width) / 2;
  }
}
