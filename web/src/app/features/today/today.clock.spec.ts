import { EnvironmentInjector, createEnvironmentInjector, runInInjectionContext } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { liveNow } from './today.clock';

describe('liveNow', () => {
  const start = new Date(2026, 10, 6, 23, 59, 30);
  let env: EnvironmentInjector;

  beforeEach(() => {
    jasmine.clock().install();
    jasmine.clock().mockDate(start);
    env = createEnvironmentInjector([], TestBed.inject(EnvironmentInjector));
  });
  afterEach(() => jasmine.clock().uninstall());

  const create = () => runInInjectionContext(env, () => liveNow());

  it('crosses midnight while the screen stays open', () => {
    const now = create();
    expect(new Date(now()).getDate()).toBe(6);
    jasmine.clock().tick(60_000);
    expect(new Date(now()).getDate()).toBe(7);
    env.destroy();
  });

  it('catches up when the app is looked at again', () => {
    const now = create();
    jasmine.clock().mockDate(new Date(2026, 10, 8, 8, 0));
    document.dispatchEvent(new Event('visibilitychange'));
    expect(new Date(now()).getDate()).toBe(8);
    env.destroy();
  });

  it('stops with its screen', () => {
    const now = create();
    env.destroy();
    jasmine.clock().tick(120_000);
    expect(now()).toBe(start.getTime());
  });
});
