import { ActivatedRouteSnapshot } from '@angular/router';

import { routeHidesFab, routePath } from './route-chrome';

describe('routePath', () => {
  it('drops the query and the fragment', () => {
    expect(routePath('/work/list?scope=mine&q=x')).toBe('/work/list');
    expect(routePath('/wiki/doc/1#part')).toBe('/wiki/doc/1');
    expect(routePath('/today')).toBe('/today');
  });
});

describe('routeHidesFab', () => {
  const snap = (data: Record<string, unknown>, child?: ActivatedRouteSnapshot) =>
    ({ data, firstChild: child ?? null }) as unknown as ActivatedRouteSnapshot;

  it('reads the flag on any level of the active route', () => {
    expect(routeHidesFab(snap({}, snap({}, snap({ hideFab: true }))))).toBeTrue();
    expect(routeHidesFab(snap({}, snap({})))).toBeFalse();
    expect(routeHidesFab(null)).toBeFalse();
  });
});
