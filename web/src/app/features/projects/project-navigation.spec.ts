import { Component, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, RouteReuseStrategy, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { RecordReuseStrategy } from '../../app.config';
import { routes } from '../../app.routes';

@Component({ template: '' })
class RecordPage {
  readonly snapshot = inject(ActivatedRoute).snapshot;
  readonly canLeave = jasmine.createSpy().and.returnValue(true);
}

describe('Project navigation', () => {
  for (const [path, first, second] of [
    ['projects/:id', '/projects/P1', '/projects/P2'],
    ['projects/materials/:id/edit', '/projects/materials/D1/edit', '/projects/materials/D2/edit'],
    ['wiki/doc/:id/write', '/wiki/doc/D1/write', '/wiki/doc/D2/write'],
    ['projects/materials/new', '/projects/materials/new?project=P1', '/projects/materials/new?project=P2'],
    ['wiki/new', '/wiki/new?rubric=R1', '/wiki/new?rubric=R2'],
  ]) {
    it('guards drafts and opens a fresh record on ' + path, async () => {
      const route = routes.flatMap((r) => r.children ?? []).find((r) => r.path === path)!;
      TestBed.configureTestingModule({ providers: [
        provideRouter([{ ...route, loadComponent: undefined, component: RecordPage }]),
        { provide: RouteReuseStrategy, useClass: RecordReuseStrategy },
      ] });
      const harness = await RouterTestingHarness.create();
      const page = await harness.navigateByUrl(first, RecordPage);
      page.canLeave.and.returnValue(false);
      expect(await harness.navigateByUrl(second, RecordPage)).toBe(page);
      page.canLeave.and.returnValue(true);
      const next = await harness.navigateByUrl(second, RecordPage);
      expect(next).not.toBe(page);
      expect(next.snapshot).not.toBe(page.snapshot);
    });
  }
});
