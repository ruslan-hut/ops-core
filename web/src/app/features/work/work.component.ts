import { ChangeDetectionStrategy, Component, computed, effect, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter, map } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';


import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { HelpComponent } from '../../../ui/help/help.component';

import { WORK_VIEWS, WorkView, viewFromUrl, rememberWorkView } from './work.view';

/**
 * Work — the one screen for the tasks you can see.
 *
 * It owns the page header and the view switcher; each view owns its own
 * toolbar, filters and body. Nothing was removed in the merge: the board, the
 * table, the calendar and the timeline are the same four components, rendered
 * through a child route each so they stay lazily loaded.
 *
 * Switching views preserves the query string. That is the point of keeping
 * filters there — narrowing to one person on the board and then asking "what
 * does their month look like" should not mean setting the filter up again, and
 * an open task panel (`?open=`) survives the switch too.
 */
@Component({
  selector: 'op-work',
  standalone: true,
  imports: [
    RouterOutlet, TranslateModule,
    EyebrowComponent, SegComponent, HelpComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <!-- One row on every width — title and view switch. On a phone the
         eyebrow steps aside. "New task" is the shell's FAB on every width,
         so the header carries no button of its own. Every row above the
         board is a row of tasks not shown. -->
    <header class="wk__head">
      <div class="wk__heading">
        <ds-eyebrow class="wk__eyebrow" domain="work" />
        <div class="wk__title-row">
          <h1 class="ds-h1 wk__title">{{ 'work.title' | translate }}</h1>
          <ds-help topic="task-board" />
        </div>
      </div>
      <ds-seg class="wk__views"
              [inline]="true"
              iconOnly="mobile"
              [options]="viewOptions()"
              [value]="activeView()"
              [ariaLabel]="'work.views.label' | translate"
              [style.--seg-accent]="'var(--accent-soft-fg)'"
              [style.--seg-accent-soft]="'var(--domain-work-soft)'"
              (change)="switchTo($any($event))" />
    </header>

    <router-outlet />
  `,
  styles: [`
    /* The header carries the page's horizontal padding; each view keeps its
       own, so the view's padding-top is what separates it from the switcher.
       The routed child sizes itself: the host is a full-height column, and a
       view that fills the screen (the board) grows in it. */
    :host { display: flex; flex-direction: column; min-height: 100%; }
    .wk__head {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      grid-template-areas: "heading views";
      align-items: center;
      gap: 0.75rem;
      padding: 0.75rem 1.25rem 0;
    }
    .wk__heading { grid-area: heading; min-width: 0; }
    .wk__eyebrow { display: none; }
    .wk__title-row { display: flex; align-items: center; gap: 0.5rem; }
    .wk__title { margin: 0; }
    .wk__views { grid-area: views; display: block; max-width: 100%; overflow-x: auto; }
    @media (min-width: 768px) {
      .wk__head {
        grid-template-columns: auto minmax(0, 1fr);
        align-items: end;
        column-gap: 1.5rem;
        padding: 1.25rem 2rem 0;
      }
      .wk__eyebrow { display: block; }
      .wk__title { margin-top: 0.125rem; }
    }
  `]
})
export class WorkComponent {
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  /** The URL, re-read on every completed navigation. `router.url` is the
   *  authority for which view is showing — deriving it from a local signal
   *  would drift the moment someone arrives by a deep link or the back
   *  button. */
  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );

  /** Remembers the view on every change, so a bare link back here reopens it. */
  private readonly rememberView = effect(() => rememberWorkView(this.url()));

  protected readonly activeView = computed<WorkView>(() => viewFromUrl(this.url()));

  protected readonly viewOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang(); // re-translate on language switch
    const icons: Record<WorkView, string> = {
      board: 'view_kanban',
      list: 'table_view',
      calendar: 'calendar_month',
      timeline: 'timeline',
    };
    return WORK_VIEWS
      .map((v) => ({
        value: v,
        label: this.translate.instant('work.views.' + v),
        icon: icons[v],
      }));
  });

  protected switchTo(view: WorkView): void {
    // The filter vocabulary is shared across views, so a narrowing set up on
    // the board should still hold on the calendar, and an open task panel
    // should not close because the reader changed lens. All but `q`: the box
    // is never written back to the URL, so an arrival `q` may be stale by now —
    // the next view takes the search from WorkFilters' memory instead.
    this.router.navigate(['/work', view], { queryParams: { q: null }, queryParamsHandling: 'merge' });
  }
}
