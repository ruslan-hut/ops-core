import { ActivatedRouteSnapshot } from '@angular/router';

/** A URL without its query and fragment: a new value is a new page, not a filter on the same one. */
export function routePath(url: string): string {
  const end = url.search(/[?#]/);
  return end < 0 ? url : url.slice(0, end);
}

/**
 * Whether the page shown asks the shell to drop the quick-create FAB on a
 * phone (route data `hideFab`): a form with its own sticky save bar, where the
 * "+" would cover the bar's main button.
 */
export function routeHidesFab(root: ActivatedRouteSnapshot | null): boolean {
  for (let r = root; r; r = r.firstChild) {
    if (r.data?.['hideFab']) return true;
  }
  return false;
}
