import { inject } from '@angular/core';
import { ActivatedRouteSnapshot, CanDeactivateFn, Route, Router } from '@angular/router';
import { TranslateService } from '@ngx-translate/core';

import { ConfirmService } from '../../../ui/primitives/confirm.service';

/** A screen that keeps the list usable while a task is open beside it. */
export interface TaskPaneHost {
  /** The open task holds text that was not saved. */
  hasUnsaved(): boolean;
}

/**
 * Asks before the open task is left with unsaved text: another row, previous /
 * next, the back button, a `?open=` link, the menu. Closing the panel is not
 * asked about, and neither is a change of anything else in the query. The host
 * renders the panel anew per task (`@for (id of …; track id)`), so nothing
 * typed for one can land in the next.
 */
const leaveTask: CanDeactivateFn<TaskPaneHost> = (host, route, _current, next) => {
  const path = (url: string) => url.split(/[?#]/)[0];
  // Work keeps the open task while its view changes under it.
  const sameHost = (at: ActivatedRouteSnapshot | null): boolean =>
    !!at && (at.routeConfig === route.routeConfig || sameHost(at.firstChild));
  const was = route.queryParamMap.get('open');
  const will = next.root.queryParamMap.get('open');
  // The panel's own close replaces the address (`taskPanelUrlState`); Back and
  // the screen's menu entry drop `open` too, but nobody pressed close there.
  // The router sets `replaceUrl` on a Back as well, hence the trigger.
  const move = inject(Router).getCurrentNavigation();
  const closed = !will && move?.trigger === 'imperative' && !!move.extras.replaceUrl;
  const stays = sameHost(next.root) && (closed || will === was);
  // An ended session has nowhere to save to.
  if (!was || stays || path(next.url) === '/login' || !host.hasUnsaved()) return true;
  const translate = inject(TranslateService);
  return inject(ConfirmService).ask({
    title: translate.instant('ds.pane.discardTitle'),
    message: translate.instant('ds.pane.discardBody'),
    confirmLabel: translate.instant('ds.pane.leave'),
    cancelLabel: translate.instant('ds.pane.stay'),
    danger: true,
  });
};

/** What the route of a `TaskPaneHost` adds: the question, on query changes too. */
export const taskPaneRoute = {
  canDeactivate: [leaveTask],
  runGuardsAndResolvers: 'paramsOrQueryParamsChange',
} satisfies Partial<Route>;
