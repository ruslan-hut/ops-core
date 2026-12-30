import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, viewChild } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter, map } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { HelpComponent } from '../../../ui/help/help.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';

import { TaskPaneHost } from './task-pane';
import { WORK_VIEWS, WorkView, WorkViewHost, viewFromUrl, rememberWorkView } from './work.view';

/**
 * Work — the one screen for the tasks you can see.
 *
 * It owns the page header, the view switcher and the open task; each view owns
 * its own toolbar, filters and body, and is lazily loaded behind a child route.
 * Beside the table the task is docked; over the board, the calendar and the
 * timeline, which need the width, it is a drawer.
 *
 * Switching views preserves the query string. That is the point of keeping
 * filters there — narrowing to one person on the board and then asking "what
 * does their month look like" should not mean setting the filter up again, and
 * an open task (`?open=`), with what is typed in it, survives the switch too.
 */
@Component({
  selector: 'op-work',
  imports: [RouterOutlet, TranslateModule, HelpComponent, PageComponent, SegComponent, TaskPanelComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page #frame="dsPage" [heading]="'work.title' | translate" [fill]="!isTable()"
             [pane]="isTable() ? panel.openTaskId() : null">
      <ds-help topic="task-board" />
      <ds-seg ngProjectAs="[ds-page-views]"
              [inline]="true"
              iconOnly="mobile"
              [options]="viewOptions()"
              [value]="activeView()"
              [ariaLabel]="'work.views.label' | translate"
              [style.--seg-accent]="'var(--accent-soft-fg)'"
              [style.--seg-accent-soft]="'var(--domain-work-soft)'"
              (change)="switchTo($any($event))" />

      <router-outlet (activate)="view.set($event)" (deactivate)="view.set(null)" />

      <div ngProjectAs="[ds-page-pane]" class="wk__pane">
        @if (frame.measured()) {
          @for (id of panel.openTaskId() ? [panel.openTaskId()!] : []; track id) {
            <op-task-panel [taskId]="id" [embedded]="true" [docked]="frame.docked()" [siblings]="view()?.rows?.() ?? []"
                           [startReturn]="view()?.returning?.() === id"
                           (close)="panel.close()" (switchTo)="panel.open($event)" />
          }
        }
      </div>
    </ds-page>
  `,
  /* The outlet is an empty box before the view and would take a page gap. */
  styles: [`
    :host { display: block; min-height: 100%; }
    @media (min-width: 768px) { :host { display: flex; flex-direction: column; } ds-page { flex: 1 1 auto; } }
    router-outlet { display: none; }
    .wk__pane { display: contents; }
  `]
})
export class WorkComponent implements TaskPaneHost {
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly view = signal<WorkViewHost | null>(null);
  protected readonly panel = taskPanelUrlState();
  private readonly taskPanel = viewChild(TaskPanelComponent);
  hasUnsaved(): boolean { return !!this.taskPanel()?.hasUnsaved(); }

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
  protected readonly isTable = computed(() => this.activeView() === 'list');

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
