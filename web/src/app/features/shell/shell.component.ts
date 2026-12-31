import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, HostListener, computed, effect, inject, signal, viewChild,
} from '@angular/core';
import { Title } from '@angular/platform-browser';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterOutlet, RouterLink, RouterLinkActive } from '@angular/router';
import { BreakpointObserver } from '@angular/cdk/layout';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { filter, map } from 'rxjs';

import { IsActiveMatchOptions } from '@angular/router';

import { SessionStore } from '../../state/session.store';
import { TimerStore } from '../../state/timer.store';
import { timerLevel, timerTabText } from '../../shared/timer-level';
import { ViewsStore } from '../../state/views.store';
import { AuthService } from '../../core/auth.service';
import { BrandingService } from '../../core/branding.service';
import { ThemeService, ThemeMode, DensityMode } from '../../core/theme.service';
import { TranslationService } from '../../core/i18n/translation.service';
import { Language, LANGUAGE_SHORT, SUPPORTED_LANGUAGES } from '../../core/i18n/language';

import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { KbdComponent } from '../../../ui/primitives/kbd.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { dialogOpen } from '../../../ui/overlay';
import { FieldHelpService } from '../../../ui/primitives/field-help.service';
import { PageFrameService } from '../../../ui/primitives/page-frame.service';
import { NAV_SECTION_KEY, NavDomain, bottomNav, navEntryActive, visibleNav } from '../../core/nav.model';
import { routeHidesFab, routePath } from '../../core/route-chrome';
import { pinDocumentScroll } from '../../core/doc-scroll';
import { PaymentRequestsStore } from '../../state/payment-requests.store';
import { SectionsStore } from '../../state/sections.store';
import { NotificationsBellComponent } from './notifications-bell.component';
import { CommandPaletteComponent } from './command-palette.component';
import { QuickCreateComponent } from './quick-create.component';
import { TimerPillComponent } from './timer-pill.component';

/** A rendered nav row: an entry from the shared model, or a saved view.
 *  Saved-view rows carry query params + a raw (user-typed) label instead of an
 *  i18n key, plus the view id for the delete button. */
interface NavItem {
  path: string;
  key: string;
  icon: string;
  query?: Record<string, string>;
  rawLabel?: string;
  viewId?: string;
}
interface NavSection { headerKey?: string; items: NavItem[]; domain: NavDomain; }

/** The one mobile/desktop split the shell renders from. Written as
 *  max-width 767.98px so it meets min-width 768px exactly — a 767px
 *  max left fractional widths (zoom, DPR scaling) with no nav at all. */
const MOBILE_QUERY = '(max-width: 767.98px)';

/** Mac keyboards teach Cmd; everything else teaches Ctrl. */
/** Desktop sidebar: full column or icon-only rail. Per browser, like the
 *  theme — it is a layout preference, not a profile setting. */
const SIDEBAR_KEY = 'opscore.sidebar';

const IS_MAC = typeof navigator !== 'undefined'
  && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || '');

@Component({
  selector: 'op-shell',
  standalone: true,
  imports: [CdkTrapFocus, RouterOutlet, RouterLink, RouterLinkActive, TranslateModule, IconComponent, ButtonComponent, SegComponent, ModalComponent, KbdComponent, TooltipDirective, NotificationsBellComponent, CommandPaletteComponent, QuickCreateComponent, TimerPillComponent],
  template: `
    <div class="shell" [class.shell--timer]="timerRunning()" [class.shell--collapsed]="collapsed()">
      <!-- ====== Sidebar (≥md) ====== -->
      <aside class="shell__sidebar">
        <div class="shell__brand">
          <img src="apple-touch-icon.png" alt="" class="shell__brand-mark" aria-hidden="true" />
          <div class="shell__brand-text">
            <div class="ds-h2 shell__brand-name">{{ 'app.name' | translate }}</div>
            <div class="ds-caption shell__brand-tag">{{ company() === null ? '' : company() || ('app.tagline' | translate) }}</div>
          </div>
          <!-- One bell, mounted where it can be seen: two copies meant two
               cold loads and two document listeners for a single inbox. -->
          @if (!isMobile()) {
            <op-notifications-bell />
          }
        </div>

        <button type="button" class="shell__search" (click)="cmdk.show()"
                [dsTooltip]="collapsed() ? ('cmdk.trigger' | translate) : null" dsTooltipPlacement="end"
                [attr.aria-label]="collapsed() ? ('cmdk.trigger' | translate) : null">
          <ds-icon name="search" [size]="18" />
          <span class="shell__search-label">{{ 'cmdk.trigger' | translate }}</span>
          <kbd class="shell__search-kbd">{{ paletteKeys }}</kbd>
        </button>

        <nav class="shell__nav">
          @for (section of navSections(); track $index) {
            @if (section.headerKey) {
              <div class="shell__nav-header ds-caption"
                   [style.--nav-domain]="domainVar(section.domain)" [style.--nav-domain-fg]="domainFgVar(section.domain)">{{ section.headerKey | translate }}</div>
            }
            @for (item of section.items; track item.viewId ?? item.path) {
              <!-- The delete button is the link's sibling, not its child: an
                   interactive element inside <a> is invalid and screen
                   readers fold it into the link. -->
              <div class="shell__nav-row">
                <a [routerLink]="'/' + item.path"
                   [queryParams]="item.query ?? null"
                   [routerLinkActive]="item.query ? 'shell__nav-item--active' : ''"
                   [routerLinkActiveOptions]="viewActiveOptions"
                   [class.shell__nav-item--active]="!item.query && isNavActive(item.path)"
                   class="shell__nav-item"
                   [class.shell__nav-item--view]="!!item.viewId"
                   [style.--nav-domain]="domainVar(section.domain)" [style.--nav-domain-fg]="domainFgVar(section.domain)"
                   [style.--nav-domain-soft]="domainSoftVar(section.domain)"
                   [dsTooltip]="collapsed() ? (item.rawLabel ?? (item.key | translate)) : null"
                   dsTooltipPlacement="end"
                   [attr.aria-label]="collapsed() ? (item.rawLabel ?? (item.key | translate)) : null">
                  <ds-icon [name]="item.icon" [size]="item.viewId ? 16 : 20" />
                  <span class="shell__nav-label">{{ item.rawLabel ?? (item.key | translate) }}</span>
                </a>
                @if (!collapsed() && item.viewId; as vid) {
                  <button type="button" class="shell__nav-del"
                          (click)="removeView($event, vid)"
                          [attr.aria-label]="'kanban.views.delete' | translate">
                    <ds-icon name="close" [size]="14" />
                  </button>
                }
              </div>
            }
          }
        </nav>

        <div #footer class="shell__footer">
          <button type="button" class="shell__collapse" (click)="toggleCollapsed()"
                  [attr.aria-expanded]="!collapsed()"
                  [attr.aria-label]="collapsed() ? ('nav.expand' | translate) : null"
                  [dsTooltip]="collapsed() ? ('nav.expand' | translate) : null" dsTooltipPlacement="end">
            <ds-icon [name]="collapsed() ? 'left_panel_open' : 'left_panel_close'" [size]="20" />
            <span class="shell__collapse-label">{{ 'nav.collapse' | translate }}</span>
          </button>

          <button
            #userBtn
            type="button"
            class="shell__user"
            (click)="settingsOpen.set(!settingsOpen())"
            [attr.aria-expanded]="settingsOpen()"
            aria-controls="shell-settings"
            [attr.aria-label]="collapsed() ? user()?.name : null"
            [dsTooltip]="collapsed() && !settingsOpen() ? (user()?.name ?? null) : null" dsTooltipPlacement="end"
          >
            <div class="shell__avatar" aria-hidden="true">
              {{ initials() }}
            </div>
            <div class="shell__user-meta">
              <div class="shell__user-name">{{ user()?.name }}</div>
              <div class="shell__user-email">{{ user()?.email }}</div>
            </div>
            <ds-icon class="shell__user-chevron" [name]="settingsOpen() ? 'expand_less' : 'expand_more'" [size]="18" />
          </button>

          <!-- A disclosure, not a menu: it holds radio groups and a button,
               none of which are menuitems. Closes on Esc, outside click and
               navigation. The 248px column is too narrow for three worded
               theme options, so they go icon-only here (labels move to
               aria-label + title). -->
          @if (settingsOpen() && !isMobile()) {
            <div id="shell-settings" class="shell__settings">
              <div class="shell__settings-group">
                <div class="ds-caption">{{ 'theme.label' | translate }}</div>
                <ds-seg
                  [options]="themeOptions()"
                  [value]="theme.mode()"
                  [iconOnly]="true"
                  [ariaLabel]="'theme.label' | translate"
                  (change)="theme.setMode($event)" />
              </div>

              <div class="shell__settings-group">
                <div class="ds-caption">{{ 'density.label' | translate }}</div>
                <ds-seg
                  [options]="densityOptions()"
                  [value]="theme.density()"
                  [ariaLabel]="'density.label' | translate"
                  (change)="theme.setDensity($event)" />
              </div>

              <div class="shell__settings-group">
                <div class="ds-caption">{{ 'fieldHints.label' | translate }}</div>
                <ds-seg
                  [options]="fieldHelpOptions()"
                  [value]="fieldHelp.enabled() ? 'on' : 'off'"
                  [ariaLabel]="'fieldHints.label' | translate"
                  (change)="fieldHelp.setEnabled($event === 'on')" />
              </div>

              <div class="shell__settings-group">
                <div class="ds-caption">{{ 'language.label' | translate }}</div>
                <ds-seg
                  [options]="langOptions()"
                  [value]="i18n.lang()"
                  [ariaLabel]="'language.label' | translate"
                  (change)="i18n.setLang($event)" />
              </div>

              <ds-button variant="ghost" size="sm" (click)="logout()" [block]="true">
                <ds-icon ds-button-leading name="logout" [size]="18" />
                {{ 'auth.logout' | translate }}
              </ds-button>
            </div>
          }
        </div>
      </aside>

      <!-- ====== Mobile top bar (<md) ====== -->
      <header class="shell__topbar">
        <img src="apple-touch-icon.png" alt="" class="shell__topbar-mark" aria-hidden="true" />
        <span class="ds-h3 shell__topbar-name">{{ 'app.name' | translate }}</span>
        <button type="button" class="shell__topbar-search" (click)="cmdk.show()"
                [attr.aria-label]="'cmdk.trigger' | translate">
          <ds-icon name="search" [size]="22" />
        </button>
        @if (isMobile()) {
          @if (createInHeader() && !settingsOpen()) {
            <button type="button" class="shell__topbar-create" (click)="qc.show()"
                    [attr.aria-label]="'quickCreate.title' | translate">
              <ds-icon name="add" [size]="22" />
            </button>
          }
          <op-notifications-bell />
        }
      </header>

      <!-- ====== Main outlet ====== -->
      <main #main class="shell__main">
        <router-outlet />
      </main>

      <!-- ====== Mobile bottom nav (<md) — 5 essentials only ====== -->
      <nav class="shell__bottom">
        @for (item of bottomNav(); track item.path) {
          <a [routerLink]="'/' + item.path"
             [class.shell__bottom-item--active]="isNavActive(item.path)"
             class="shell__bottom-item">
            <span class="shell__bottom-icon">
              <ds-icon [name]="item.icon" [size]="22" />
              <!-- The pill floats under the top bar on a phone and scrolls out
                   of sight with it; the clock stays marked where the work is. -->
              @if (item.path === 'my-tasks' && timerRunning()) {
                <span [class]="'shell__bottom-timer shell__bottom-timer--' + timerLevel()"
                      role="img" [attr.aria-label]="'timerPill.running' | translate"></span>
              }
            </span>
            <span class="shell__bottom-label">{{ item.key | translate }}</span>
          </a>
        }
        <button type="button" class="shell__bottom-item shell__bottom-more"
                (click)="settingsOpen.set(!settingsOpen())"
                [attr.aria-expanded]="settingsOpen()"
                aria-controls="shell-sheet">
          <ds-icon name="more_horiz" [size]="22" />
          <span class="shell__bottom-label">{{ 'nav.more' | translate }}</span>
        </button>
      </nav>

      <!-- ====== Mobile "more" sheet ====== -->
      @if (settingsOpen() && isMobile()) {
        <div class="shell__sheet-scrim" (click)="settingsOpen.set(false)"></div>
        <!-- Modal while open: focus is trapped in the sheet and returns to
             "More" when it closes. -->
        <div id="shell-sheet" class="shell__sheet" role="dialog" aria-modal="true"
             [attr.aria-label]="'nav.more' | translate"
             cdkTrapFocus [cdkTrapFocusAutoCapture]="true">
          @for (section of navSections(); track $index) {
            @if (section.headerKey) {
              <div class="shell__nav-header ds-caption"
                   [style.--nav-domain]="domainVar(section.domain)" [style.--nav-domain-fg]="domainFgVar(section.domain)">{{ section.headerKey | translate }}</div>
            }
            @for (item of section.items; track item.viewId ?? item.path) {
              <a [routerLink]="'/' + item.path"
                 [queryParams]="item.query ?? null"
                 [routerLinkActive]="item.query ? 'shell__menu-link--active' : ''"
                 [routerLinkActiveOptions]="viewActiveOptions"
                 [class.shell__menu-link--active]="!item.query && isNavActive(item.path)"
                 class="shell__menu-link"
                 [style.--nav-domain]="domainVar(section.domain)" [style.--nav-domain-fg]="domainFgVar(section.domain)"
                 [style.--nav-domain-soft]="domainSoftVar(section.domain)"
                 (click)="settingsOpen.set(false)">
                <ds-icon [name]="item.icon" [size]="18" />
                <span>{{ item.rawLabel ?? (item.key | translate) }}</span>
              </a>
            }
          }
          <div class="shell__settings-sep"></div>
          <div class="shell__settings-group">
            <div class="ds-caption">{{ 'theme.label' | translate }}</div>
            <ds-seg [options]="themeOptions()" [value]="theme.mode()" [ariaLabel]="'theme.label' | translate" (change)="theme.setMode($event)" />
          </div>
          <div class="shell__settings-group">
            <div class="ds-caption">{{ 'density.label' | translate }}</div>
            <ds-seg [options]="densityOptions()" [value]="theme.density()" [ariaLabel]="'density.label' | translate" (change)="theme.setDensity($event)" />
          </div>
          <div class="shell__settings-group">
            <div class="ds-caption">{{ 'fieldHints.label' | translate }}</div>
            <ds-seg [options]="fieldHelpOptions()" [value]="fieldHelp.enabled() ? 'on' : 'off'" [ariaLabel]="'fieldHints.label' | translate" (change)="fieldHelp.setEnabled($event === 'on')" />
          </div>
          <div class="shell__settings-group">
            <div class="ds-caption">{{ 'language.label' | translate }}</div>
            <ds-seg [options]="langOptions()" [value]="i18n.lang()" [ariaLabel]="'language.label' | translate" (change)="i18n.setLang($event)" />
          </div>
          <ds-button variant="ghost" size="sm" (click)="logout()" [block]="true">
            <ds-icon ds-button-leading name="logout" [size]="18" />
            {{ 'auth.logout' | translate }}
          </ds-button>
        </div>
      }

      <!-- ====== Keyboard cheatsheet ("?") ====== -->
      <ds-modal [open]="cheatsheetOpen()" size="sm" (closed)="cheatsheetOpen.set(false)"
                [ariaLabel]="'shortcuts.title' | translate">
        <div class="shell__keys">
          <h2 class="ds-h2 shell__keys-title">{{ 'shortcuts.title' | translate }}</h2>
          <div class="ds-caption">{{ 'shortcuts.global' | translate }}</div>
          <dl class="shell__keys-list">
            <dt><ds-kbd>{{ paletteKeys }}</ds-kbd></dt><dd>{{ 'shortcuts.palette' | translate }}</dd>
            <dt><ds-kbd>C</ds-kbd></dt><dd>{{ 'shortcuts.quickCreate' | translate }}</dd>
            <dt><ds-kbd>?</ds-kbd></dt><dd>{{ 'shortcuts.cheatsheet' | translate }}</dd>
            <dt><ds-kbd>Esc</ds-kbd></dt><dd>{{ 'shortcuts.closeOverlay' | translate }}</dd>
          </dl>
          <div class="ds-caption">{{ 'shortcuts.board' | translate }}</div>
          <dl class="shell__keys-list">
            <dt><ds-kbd>←</ds-kbd> <ds-kbd>↑</ds-kbd> <ds-kbd>↓</ds-kbd> <ds-kbd>→</ds-kbd></dt><dd>{{ 'shortcuts.moveBetween' | translate }}</dd>
            <dt><ds-kbd>M</ds-kbd></dt><dd>{{ 'shortcuts.moveCard' | translate }}</dd>
          </dl>
          <div class="ds-caption">{{ 'shortcuts.list' | translate }}</div>
          <dl class="shell__keys-list">
            <dt><ds-kbd>J</ds-kbd> <ds-kbd>K</ds-kbd></dt><dd>{{ 'shortcuts.listMove' | translate }}</dd>
            <dt><ds-kbd>M</ds-kbd></dt><dd>{{ 'shortcuts.listStatus' | translate }}</dd>
            <dt><ds-kbd>D</ds-kbd></dt><dd>{{ 'shortcuts.listDeadline' | translate }}</dd>
            <dt><ds-kbd>R</ds-kbd></dt><dd>{{ 'shortcuts.listComment' | translate }}</dd>
          </dl>
          <div class="ds-caption">{{ 'shortcuts.panel' | translate }}</div>
          <dl class="shell__keys-list">
            <dt><ds-kbd>E</ds-kbd></dt><dd>{{ 'shortcuts.editMode' | translate }}</dd>
            <dt><ds-kbd>P</ds-kbd></dt><dd>{{ 'shortcuts.editPriority' | translate }}</dd>
            <dt><ds-kbd>D</ds-kbd></dt><dd>{{ 'shortcuts.editDeadline' | translate }}</dd>
            <dt><ds-kbd>S</ds-kbd></dt><dd>{{ 'shortcuts.primaryAction' | translate }}</dd>
          </dl>
        </div>
      </ds-modal>

      <!-- ====== Global command palette (Cmd/Ctrl+K) ====== -->
      <op-command-palette #cmdk />

      <!-- ====== Global quick-create overlay (key 'C') ====== -->
      <op-quick-create #qc />

      <!-- ====== Running-stopwatch indicator (only while a clock runs) ====== -->
      <op-timer-pill />

      <!-- ====== Floating "New task" FAB ====== -->
      <!-- Hidden while the mobile sheet is up: it floats above the sheet's
           layer and sat right on top of its logout / language rows. -->
      @if (!(isMobile() && (settingsOpen() || fabHidden() || createInHeader()))) {
        <button type="button" class="shell__fab" [style.--dock.px]="frame.dock()" (click)="qc.show()"
                [attr.aria-label]="'quickCreate.title' | translate"
                [attr.title]="('quickCreate.title' | translate) + ' (C)'">
          <ds-icon name="add" [size]="24" />
        </button>
      }
    </div>
  `,
  styles: [`
    .shell {
      display: flex;
      width: 100%;
      height: 100dvh;
      background: var(--surface-canvas);
      color: var(--text-primary);
    }
    /* While a stopwatch runs on a phone, the timer pill docks under the top
       bar and everything below it moves down by this much (main's padding,
       the notification panel's top). A custom property inherits, so the
       bell's encapsulated styles can read it. Desktop keeps the pill
       floating in the empty band above the page header — no clearance. */
    @media (max-width: 767.98px) {
      .shell--timer { --timer-clearance: 3.25rem; }
    }

    /* ============ Sidebar ============ */
    .shell__sidebar {
      display: none;
      flex-direction: column;
      width: 248px;
      flex-shrink: 0;
      background: var(--surface-chrome);
      transition: width var(--motion-base) var(--motion-ease);
    }
    @media (min-width: 768px) {
      .shell__sidebar { display: flex; }
    }

    .shell__brand {
      display: flex;
      align-items: center;
      gap: 0.75rem;
      padding: 1.25rem 1rem 1rem;
    }
    .shell__brand-mark {
      width: 38px; height: 38px;
      flex-shrink: 0;
      border-radius: var(--radius-md);
      object-fit: cover;
      display: block;
    }
    .shell__brand-text { display: flex; flex-direction: column; line-height: 1.1; }
    .shell__brand-name { margin: 0; font-size: 1rem; }
    .shell__brand-tag  { color: var(--text-muted); margin-top: 0.125rem; }

    .shell__search {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      margin: 0.625rem 0.5rem 0;
      padding: 0.4375rem 0.625rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-md);
      color: var(--text-muted);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .shell__search:hover { background: var(--surface-chrome-hover); color: var(--text-primary); }
    .shell__search-label { flex: 1; text-align: left; font-size: 0.8125rem; }
    .shell__search-kbd {
      font-size: 0.6875rem;
      font-family: var(--font-compact);
      background: var(--surface-chrome-hover);
      border-radius: var(--radius-sm);
      padding: 0.0625rem 0.3125rem;
    }
    .shell__topbar-create {
      display: grid; place-items: center; width: 40px; height: 40px;
      border: none; border-radius: var(--radius-md); cursor: pointer;
      background: var(--accent); color: var(--accent-fg);
    }
    .shell__topbar-search {
      display: flex; align-items: center; justify-content: center;
      width: 36px; height: 36px;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-secondary); border-radius: var(--radius-md);
    }
    .shell__topbar-search:hover { background: var(--surface-chrome-hover); color: var(--text-primary); }

    .shell__nav {
      flex: 1;
      padding: 0.75rem 0.5rem;
      display: flex;
      flex-direction: column;
      gap: 0.125rem;
      overflow-y: auto;
    }
    .shell__nav-header {
      display: flex;
      align-items: center;
      gap: 0.4375rem;
      padding: 0.625rem 0.625rem 0.25rem;
      color: var(--nav-domain-fg, var(--text-muted));
      text-transform: uppercase;
      letter-spacing: 0.07em;
      font-size: 0.6875rem;
      font-weight: 600;
    }
    /* Domain marker — mirrors the <ds-eyebrow> dot so menu and page agree. */
    .shell__nav-header::before {
      content: '';
      width: 6px; height: 6px;
      border-radius: 2px;
      background: var(--nav-domain, var(--text-muted));
      flex-shrink: 0;
    }
    .shell__nav-item {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      padding: 0.5rem 0.625rem;
      border-radius: var(--radius-md);
      font-family: var(--font-compact);
      font-size: 0.875rem;
      font-weight: 500;
      color: var(--text-secondary);
      text-decoration: none;
      position: relative;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .shell__nav-item::before {
      content: '';
      position: absolute;
      left: -0.5rem; top: 0.5rem; bottom: 0.5rem;
      width: 2px;
      border-radius: 2px;
      background: transparent;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .shell__nav-row { position: relative; display: flex; flex-direction: column; }
    .shell__nav-item:hover {
      color: var(--text-primary);
      background: var(--surface-chrome-hover);
    }
    .shell__nav-item--active {
      color: var(--nav-domain-fg, var(--accent-soft-fg));
      background: var(--nav-domain-soft, var(--accent-soft));
    }
    .shell__nav-item--active::before { background: var(--nav-domain, var(--accent)); }
    .shell__nav-label { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

    /* Saved views — slightly indented + smaller, reading as children
       of the board entry above them. Delete affordance appears on
       row hover only. */
    .shell__nav-item--view {
      padding-left: 1.625rem;
      padding-right: 2rem; /* room for the delete button laid over the row */
      font-size: 0.8125rem;
    }
    /* Laid over the row's right edge as the link's sibling. Revealed on row
       hover, on keyboard focus anywhere in the row, and always on touch
       screens, which have no hover to reveal it with. */
    .shell__nav-del {
      position: absolute;
      right: 0.375rem; top: 50%;
      transform: translateY(-50%);
      display: inline-flex; align-items: center;
      background: transparent; border: none; cursor: pointer;
      padding: 0.125rem;
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .shell__nav-row:hover .shell__nav-del,
    .shell__nav-row:focus-within .shell__nav-del { opacity: 1; }
    @media (hover: none) { .shell__nav-del { opacity: 1; } }
    .shell__nav-del:hover { color: var(--status-blocked-fg); }

    .shell__footer {
      padding: 0.75rem 0.5rem;
    }
    .shell__user {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-md);
      cursor: pointer;
      text-align: left;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .shell__user:hover { background: var(--surface-chrome-hover); }
    .shell__avatar {
      width: 32px; height: 32px;
      flex-shrink: 0;
      display: flex; align-items: center; justify-content: center;
      border-radius: var(--radius-pill);
      background: var(--accent);
      color: var(--accent-fg);
      font-family: var(--font-compact-narrow);
      font-weight: 600;
      font-size: 0.8125rem;
      text-transform: uppercase;
    }
    .shell__user-meta { flex: 1; min-width: 0; }
    .shell__user-name {
      font-size: 0.8125rem; font-weight: 500;
      color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .shell__user-email {
      font-size: 0.6875rem; color: var(--text-muted);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }

    .shell__settings {
      display: flex;
      flex-direction: column;
      gap: 0.625rem;
      padding: 0.625rem;
      margin-top: 0.375rem;
      background: var(--surface-chrome-hover);
      border-radius: var(--radius-md);
      animation: shell-settings-in var(--motion-base) var(--motion-ease);
    }
    @keyframes shell-settings-in {
      from { opacity: 0; transform: translateY(-4px); }
      to   { opacity: 1; transform: translateY(0); }
    }
    .shell__settings-group { display: flex; flex-direction: column; gap: 0.375rem; }

    .shell__collapse {
      display: flex;
      align-items: center;
      gap: 0.625rem;
      width: 100%;
      margin-bottom: 0.25rem;
      padding: 0.4375rem 0.625rem;
      background: transparent;
      border: none;
      border-radius: var(--radius-md);
      color: var(--text-muted);
      font-size: 0.8125rem;
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .shell__collapse:hover { background: var(--surface-chrome-hover); color: var(--text-primary); }

    /* ============ Collapsed sidebar (icon rail) ============ */
    /* Labels go; icons stay where they were, centred in a 64px rail. Names
       come back as tooltips to the right and as aria-labels. Section headers
       shrink to their domain dot, so the grouping still reads. */
    .shell--collapsed .shell__sidebar { width: 64px; }
    .shell--collapsed .shell__brand {
      flex-direction: column;
      gap: 0.5rem;
      padding: 1rem 0 0.75rem;
    }
    .shell--collapsed .shell__brand-text,
    .shell--collapsed .shell__search-label,
    .shell--collapsed .shell__search-kbd,
    .shell--collapsed .shell__nav-label,
    .shell--collapsed .shell__collapse-label,
    .shell--collapsed .shell__user-meta,
    .shell--collapsed .shell__user-chevron { display: none; }
    .shell--collapsed .shell__search {
      justify-content: center;
      margin: 0.625rem 0.75rem 0;
      padding: 0.4375rem 0;
    }
    .shell--collapsed .shell__nav-header {
      justify-content: center;
      gap: 0;
      padding: 0.625rem 0 0.25rem;
      font-size: 0;
    }
    .shell--collapsed .shell__nav-item,
    .shell--collapsed .shell__nav-item--view,
    .shell--collapsed .shell__collapse,
    .shell--collapsed .shell__user {
      justify-content: center;
      padding-left: 0;
      padding-right: 0;
    }
    /* The settings disclosure can't fit a 64px column — it pops out to the
       right of the footer instead, over the page. */
    .shell__footer { position: relative; }
    .shell--collapsed .shell__settings {
      position: absolute;
      left: calc(100% + 0.5rem);
      bottom: 0.75rem;
      width: 264px;
      margin-top: 0;
      background: var(--surface-raised);
      box-shadow: var(--shadow-2);
      z-index: var(--z-dropdown);
    }
    .shell__settings-sep { height: 1px; background: var(--border-subtle); margin: 0.125rem 0; }

    .shell__menu-link {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      padding: 0.4375rem 0.5rem;
      border-radius: var(--radius-sm);
      font-size: 0.8125rem;
      font-weight: 500;
      color: var(--text-secondary);
      text-decoration: none;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .shell__menu-link:hover { background: var(--surface-chrome-hover); color: var(--text-primary); }
    .shell__menu-link--active { color: var(--nav-domain-fg, var(--accent-soft-fg)); background: var(--nav-domain-soft, var(--accent-soft)); }

    /* ============ Mobile top bar ============ */
    .shell__topbar {
      display: none;
      position: fixed;
      top: 0; left: 0; right: 0;
      height: calc(48px + env(safe-area-inset-top, 0));
      padding: env(safe-area-inset-top, 0) 0.875rem 0;
      align-items: center;
      gap: 0.625rem;
      background: var(--surface-chrome);
      border-bottom: 1px solid var(--border-subtle);
      z-index: var(--z-dropdown);
    }
    @media (max-width: 767.98px) {
      .shell__topbar { display: flex; }
    }
    .shell__topbar-mark {
      width: 28px; height: 28px;
      flex-shrink: 0;
      border-radius: var(--radius-sm);
      object-fit: cover;
      display: block;
    }
    .shell__topbar-name { flex: 1; margin: 0; font-size: 0.9375rem; }

    /* ============ Main ============ */
    /* padding-bottom reserves room for the FAB, which floats over the end
       of every page: without it the last row / the last button of a form
       sat under the "+" with no way to scroll it clear. */
    /* --main-pad-bottom is read by sticky bottom bars inside: a sticky box is
       held inside the scroller's padding, so they subtract it to reach the
       bottom edge of the screen. */
    .shell__main {
      --main-pad-bottom: calc(5rem + env(safe-area-inset-bottom, 0px));
      flex: 1;
      min-width: 0;
      overflow: auto;
      background: var(--surface-canvas);
      padding-bottom: var(--main-pad-bottom);
    }
    @media (max-width: 767.98px) {
      .shell__main {
        padding-top: calc(48px + env(safe-area-inset-top, 0px) + var(--timer-clearance, 0px));
        padding-left: env(safe-area-inset-left, 0);
        padding-right: env(safe-area-inset-right, 0);
        /* Whatever takes focus stops clear of the two fixed bars. */
        scroll-padding-top: calc(48px + 0.5rem + env(safe-area-inset-top, 0px) + var(--timer-clearance, 0px));
        scroll-padding-bottom: calc(56px + 0.5rem + env(safe-area-inset-bottom, 0px));
        /* bottom nav (56px) + FAB (48px) + its 1rem lift + breathing room */
        --main-pad-bottom: calc(56px + 4.5rem + env(safe-area-inset-bottom, 0px));
      }
    }

    /* ============ Bottom nav (mobile) ============ */
    .shell__bottom {
      display: none;
      position: fixed;
      bottom: 0; left: 0; right: 0;
      height: calc(56px + env(safe-area-inset-bottom, 0));
      padding-bottom: env(safe-area-inset-bottom, 0);
      padding-left: env(safe-area-inset-left, 0);
      padding-right: env(safe-area-inset-right, 0);
      background: var(--surface-chrome);
      border-top: 1px solid var(--border-subtle);
      z-index: var(--z-dropdown);
    }
    @media (max-width: 767.98px) {
      .shell__bottom { display: flex; }
    }
    .shell__bottom-icon { position: relative; display: inline-flex; }
    .shell__bottom-timer {
      position: absolute;
      top: -2px; right: -4px;
      width: 8px; height: 8px;
      border-radius: 50%;
      background: var(--status-in-progress-fg);
      box-shadow: 0 0 0 2px var(--surface-chrome);
    }
    .shell__bottom-timer--warn  { background: var(--timer-warn-fg); }
    .shell__bottom-timer--alarm { background: var(--timer-alarm-fg); }
    .shell__bottom-item {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      gap: 0.125rem;
      padding: 0.375rem 0.25rem;
      color: var(--text-muted);
      text-decoration: none;
      background: transparent;
      border: none;
      cursor: pointer;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .shell__bottom-item--active { color: var(--accent-soft-fg); }
    .shell__bottom-label {
      font-family: var(--font-compact);
      font-size: 0.75rem; white-space: nowrap;
      font-weight: 500;
      letter-spacing: 0.02em;
    }

    /* ============ Floating quick-create FAB ============ */
    .shell__fab {
      position: fixed;
      /* A record docked beside the list pushes it to the list's edge. */
      right: calc(1.25rem + var(--dock, 0px) + env(safe-area-inset-right, 0px));
      bottom: calc(1.25rem + env(safe-area-inset-bottom, 0px));
      width: 52px; height: 52px;
      display: flex; align-items: center; justify-content: center;
      background: var(--accent);
      color: var(--accent-fg);
      border: none;
      border-radius: 50%;
      box-shadow: var(--shadow-2);
      cursor: pointer;
      z-index: var(--z-fab);
      transition: transform var(--motion-fast) var(--motion-ease),
                  filter var(--motion-fast) var(--motion-ease);
    }
    .shell__fab:hover { transform: translateY(-1px); filter: brightness(1.05); }
    .shell__fab:active { transform: translateY(0); }
    @media (max-width: 767.98px) {
      .shell__fab {
        right: calc(1rem + env(safe-area-inset-right, 0px));
        bottom: calc(56px + env(safe-area-inset-bottom, 0px) + 1rem);
        width: 48px; height: 48px;
      }
    }

    /* ============ Keyboard cheatsheet ============ */
    .shell__keys { display: flex; flex-direction: column; gap: 0.625rem; }
    .shell__keys-title { margin: 0 0 0.25rem; }
    .shell__keys-list {
      display: grid;
      grid-template-columns: auto 1fr;
      gap: 0.5rem 0.875rem;
      align-items: center;
      margin: 0;
    }
    .shell__keys-list dt { display: flex; gap: 0.25rem; }
    .shell__keys-list dd { margin: 0; font-size: 0.875rem; color: var(--text-secondary); }

    /* ============ Mobile "more" sheet ============ */
    .shell__sheet-scrim {
      position: fixed; inset: 0;
      background: var(--overlay-scrim);
      z-index: var(--z-sheet);
    }
    .shell__sheet {
      position: fixed;
      left: 0; right: 0;
      bottom: calc(56px + env(safe-area-inset-bottom, 0));
      max-height: 70dvh;
      overflow-y: auto;
      display: flex;
      flex-direction: column;
      gap: 0.25rem;
      padding: 0.875rem calc(0.875rem + env(safe-area-inset-right, 0px))
               1rem calc(0.875rem + env(safe-area-inset-left, 0px));
      background: var(--surface-raised);
      border-radius: var(--radius-lg) var(--radius-lg) 0 0;
      box-shadow: var(--shadow-2);
      z-index: calc(var(--z-sheet) + 1);
      animation: shell-sheet-in var(--motion-base) var(--motion-ease);
    }
    /* Desktop never shows the mobile sheet — the sidebar footer's settings
       dropdown owns theme/language/logout there. Declared after the base
       .shell__sheet rule so display:none wins at the same specificity. */
    @media (min-width: 768px) { .shell__sheet-scrim, .shell__sheet { display: none; } }
    @keyframes shell-sheet-in {
      from { opacity: 0; transform: translateY(12px); }
      to   { opacity: 1; transform: translateY(0); }
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush
})
export class ShellComponent {
  /** "?" cheatsheet — the discovery surface for every shortcut. Opens
   *  only when typing focus is elsewhere (inputs keep their "?"). */
  protected readonly cheatsheetOpen = signal(false);

  @HostListener('document:keydown', ['$event'])
  onGlobalKey(e: KeyboardEvent): void {
    if (e.key !== '?' || e.metaKey || e.ctrlKey || e.altKey) return;
    const el = e.target as HTMLElement | null;
    if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable)) return;
    // Another dialog owns the keyboard; the cheatsheet is a dialog itself,
    // so "?" may still close it.
    if (!this.cheatsheetOpen() && dialogOpen()) return;
    e.preventDefault();
    this.cheatsheetOpen.set(!this.cheatsheetOpen());
  }

  /** Esc closes the settings disclosure / the mobile sheet — unless a
   *  dialog is up, which owns the key. On desktop focus goes back to the
   *  button that opened it; the sheet's focus trap restores its own. */
  @HostListener('document:keydown.escape')
  onEsc(): void {
    if (!this.settingsOpen() || dialogOpen()) return;
    const footer = this.footer()?.nativeElement;
    const focusWasInside = !!footer && footer.contains(document.activeElement);
    this.settingsOpen.set(false);
    if (focusWasInside) this.userBtn()?.nativeElement.focus();
  }

  /** The desktop disclosure closes on any click outside the sidebar footer.
   *  (The mobile sheet has its own scrim for that.) */
  @HostListener('document:click', ['$event'])
  onDocClick(e: MouseEvent): void {
    if (!this.settingsOpen() || this.isMobile()) return;
    const footer = this.footer()?.nativeElement;
    if (footer && !e.composedPath().includes(footer)) this.settingsOpen.set(false);
  }

  private readonly footer = viewChild<ElementRef<HTMLElement>>('footer');
  private readonly userBtn = viewChild<ElementRef<HTMLButtonElement>>('userBtn');

  private readonly session = inject(SessionStore);
  private readonly auth    = inject(AuthService);
  protected readonly views = inject(ViewsStore);
  protected readonly frame = inject(PageFrameService);
  protected readonly theme = inject(ThemeService);
  protected readonly company = inject(BrandingService).companyName;
  protected readonly fieldHelp = inject(FieldHelpService);
  protected readonly i18n  = inject(TranslationService);

  private readonly translate = inject(TranslateService);
  private readonly router = inject(Router);
  private readonly timers = inject(TimerStore);
  private readonly paymentRequests = inject(PaymentRequestsStore);
  private readonly sectionsStore = inject(SectionsStore);

  protected readonly user = this.session.user;
  protected readonly settingsOpen = signal(false);

  /** Desktop sidebar folded to an icon rail. Ignored below md, where the
   *  sidebar isn't rendered at all. */
  protected readonly collapsed = signal(this.readCollapsed());

  protected toggleCollapsed(): void {
    this.collapsed.set(!this.collapsed());
    try { localStorage.setItem(SIDEBAR_KEY, this.collapsed() ? 'collapsed' : 'expanded'); } catch { /* private mode */ }
  }

  private readCollapsed(): boolean {
    try { return localStorage.getItem(SIDEBAR_KEY) === 'collapsed'; } catch { return false; }
  }

  /** Below the md breakpoint. Decides which bell is mounted and which
   *  settings surface (sidebar disclosure vs bottom sheet) opens. */
  protected readonly isMobile = toSignal(
    inject(BreakpointObserver).observe(MOBILE_QUERY).pipe(map((st) => st.matches)),
    { initialValue: typeof matchMedia !== 'undefined' && matchMedia(MOBILE_QUERY).matches },
  );

  protected readonly timerRunning = computed(() => !!this.timers.running());

  /** Minute clock for what the shell shows of a running timer — the tab title
   *  and the phone's nav mark. Ticks only while one runs. */
  private readonly minuteNow = signal(Date.now());
  private readonly driveMinuteTick = effect((onCleanup) => {
    if (!this.timers.running()) return;
    this.minuteNow.set(Date.now());
    const id = setInterval(() => this.minuteNow.set(Date.now()), 30_000);
    onCleanup(() => clearInterval(id));
  });

  protected readonly timerLevel = computed(() => {
    const r = this.timers.running();
    return r ? timerLevel(r.startedAt, this.minuteNow()) : 'normal';
  });

  /** The running time leads the tab title, so a clock is visible from a tab
   *  OpsCore sits in among others. */
  private readonly pageTitle = inject(Title);
  private readonly baseTitle = this.pageTitle.getTitle();
  private readonly tabTitle = effect(() => {
    const r = this.timers.running();
    this.pageTitle.setTitle(r ? `${timerTabText(r.startedAt, this.minuteNow())} · OpsCore` : this.baseTitle);
  });
  // Logging out tears the shell down: the login page must not keep the clock.
  private readonly restoreTitle = inject(DestroyRef).onDestroy(() => this.pageTitle.setTitle(this.baseTitle));
  protected readonly paletteKeys = IS_MAC ? '⌘K' : 'Ctrl K';

  constructor() {
    this.paymentRequests.refreshAccess();
    this.sectionsStore.refreshMine();
    // Any navigation closes the settings surface — the sheet's links did it
    // by hand, the desktop disclosure used to stay open over the new page.
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      takeUntilDestroyed(),
    ).subscribe(() => this.settingsOpen.set(false));
    // The page scrolls in <main>, not the window, so the router's own scroll
    // handling never reaches it: without this a page opened from a list
    // scrolled down opened scrolled too, its header (and back button) out of
    // view. A query change is a filter on the same page and keeps its place.
    inject(DestroyRef).onDestroy(pinDocumentScroll());
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      takeUntilDestroyed(),
    ).subscribe((e) => {
      const next = routePath(e.urlAfterRedirects);
      if (next !== this.pagePath()) this.main()?.nativeElement.scrollTo({ top: 0 });
      this.pagePath.set(next);
    });
  }
  private readonly pagePath = signal(routePath(this.router.url));
  protected readonly createInHeader = computed(() => {
    const path = this.pagePath();
    return ['/my-tasks', '/notifications', '/dashboard', '/team', '/bp', '/wiki'].includes(path)
      || /^\/wiki\/doc\/[^/]+$/.test(path);
  });
  private readonly main = viewChild<ElementRef<HTMLElement>>('main');
  /** The page shown asks for no FAB on a phone (route data `hideFab`). */
  protected readonly fabHidden = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => routeHidesFab(this.router.routerState.snapshot.root)),
    ),
    { initialValue: routeHidesFab(this.router.routerState.snapshot.root) },
  );
  protected readonly themeModes: readonly ThemeMode[] = ['system', 'light', 'dark'];
  protected readonly languages: readonly Language[] = SUPPORTED_LANGUAGES;
  protected readonly langShort = LANGUAGE_SHORT;

  protected readonly themeOptions = computed<DsSegOption<ThemeMode>[]>(() => {
    this.i18n.lang();
    return this.themeModes.map((m) => ({
      value: m,
      label: this.translate.instant('theme.' + m),
      icon: this.themeIcon(m),
    }));
  });

  protected readonly langOptions = computed<DsSegOption<Language>[]>(() =>
    this.languages.map((l) => ({ value: l, label: this.langShort[l] }))
  );

  protected readonly densityOptions = computed<DsSegOption<DensityMode>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'comfortable', label: this.translate.instant('density.comfortable'), icon: 'density_medium' },
      { value: 'compact',     label: this.translate.instant('density.compact'),     icon: 'density_small' },
    ];
  });

  /** Hover explanations on form fields — on for newcomers, off once the
   *  terms are familiar. */
  protected readonly fieldHelpOptions = computed<DsSegOption<'on' | 'off'>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'on',  label: this.translate.instant('fieldHints.on'),  icon: 'info' },
      { value: 'off', label: this.translate.instant('fieldHints.off'), icon: 'block' },
    ];
  });

  protected readonly initials = computed(() => {
    const name = this.user()?.name ?? '';
    const parts = name.trim().split(/\s+/).slice(0, 2);
    return parts.map((p) => p[0] ?? '').join('') || '?';
  });

  /** Primary navigation, grouped so the eye parses ~4 buckets instead of
   *  one flat list. Built from the shared model in core/nav.model.ts, which
   *  the command palette and the bottom bar read too — three hand-kept copies
   *  had drifted into three different sets of gates.
   *
   *  The only shell-specific addition is the saved-view rows, pinned under the
   *  board they parameterise. */
  protected readonly navSections = computed<NavSection[]>(() => {
    const entries = visibleNav(this.session.isSystemAdmin(), this.session.isChief(), this.paymentRequests.canOpen(), this.session.isTeamLead(), this.sectionsStore.mine());
    const sections: NavSection[] = [];
    for (const e of entries) {
      let section = sections.find((sec) => sec.domain === e.domain);
      if (!section) {
        section = { domain: e.domain, headerKey: NAV_SECTION_KEY[e.domain], items: [] };
        sections.push(section);
      }
      section.items.push({ path: e.path, key: e.key, icon: e.icon });
      // Saved views are board filter presets, so they pin under Work and
      // land on the board view explicitly — the switcher's default would
      // otherwise decide which rendering a named filter opens in.
      if (e.path === 'work') {
        for (const v of this.views.views()) {
          section.items.push({
            path: 'work/board',
            key: 'nav.work',
            icon: 'bookmark',
            query: v.params,
            rawLabel: v.name,
            viewId: v.id,
          });
        }
      }
    }
    return sections.filter((sec) => sec.items.length > 0);
  });

  /** Saved-view links highlight only on an exact query match, so
   *  "Kanban" and a view never both claim the active state for the
   *  view's URL ambiguously. */
  /** The current URL, for the sidebar's active marks (see navEntryActive). */
  private readonly currentUrl = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
    ),
    { initialValue: this.router.url },
  );

  protected isNavActive(path: string): boolean {
    return navEntryActive(path, this.currentUrl());
  }

  protected readonly viewActiveOptions: IsActiveMatchOptions = {
    paths: 'exact',
    queryParams: 'exact',
    matrixParams: 'ignored',
    fragment: 'ignored',
  };

  protected removeView(ev: Event, id: string): void {
    ev.preventDefault();
    ev.stopPropagation();
    this.views.remove(id);
  }

  /** CSS-var references so nav headers + active items pick up their
   *  section's workspace hue. Inactive items stay neutral. */
  protected domainVar(d: NavDomain): string { return `var(--domain-${d})`; }
  protected domainFgVar(d: NavDomain): string { return `var(--domain-${d}-fg)`; }
  protected domainSoftVar(d: NavDomain): string { return `var(--domain-${d}-soft)`; }

  /** The five essentials for the mobile bottom bar; everything else is a
   *  tap away under "More". Same source as the sidebar, so the bar can no
   *  longer offer a destination the sidebar hides. */
  protected readonly bottomNav = computed<NavItem[]>(() =>
    bottomNav(this.session.isSystemAdmin(), this.session.isChief())
  );

  protected themeIcon(mode: ThemeMode): string {
    return mode === 'system' ? 'desktop_windows' : mode === 'light' ? 'light_mode' : 'dark_mode';
  }

  protected logout(): void { this.auth.logout(); }
}
