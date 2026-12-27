import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap } from '@angular/router';

import { bindQueryParams } from './list-query';

@Component({ standalone: true, template: '' })
class HostComponent {
  readonly q = signal('');
  readonly scope = signal('mine');
  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.q(), set: (v) => this.q.set(v) },
      { key: 'scope', get: () => this.scope(), set: (v) => this.scope.set(v) },
    ]);
  }
}

describe('bindQueryParams', () => {
  const navigate = jasmine.createSpy('navigate');
  const setup = (query: Record<string, string>) => {
    navigate.calls.reset();
    TestBed.configureTestingModule({
      providers: [
        { provide: Router, useValue: { navigate } },
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap(query) } } },
      ],
    });
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    return fixture;
  };

  it('leaves defaults out of the URL', () => {
    setup({});
    expect(navigate).not.toHaveBeenCalled();
  });

  it('reads the URL over the default and writes changes back', () => {
    const fixture = setup({ scope: 'all' });
    expect(fixture.componentInstance.scope()).toBe('all');
    expect(navigate).not.toHaveBeenCalled();

    fixture.componentInstance.q.set('crm');
    fixture.detectChanges();
    expect(navigate.calls.mostRecent().args[1].queryParams).toEqual({ q: 'crm', scope: 'all' });

    fixture.componentInstance.scope.set('mine');
    fixture.detectChanges();
    expect(navigate.calls.mostRecent().args[1].queryParams).toEqual({ q: 'crm', scope: null });
  });
});
