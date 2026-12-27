import { TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { ApiService } from '../core/api.service';
import { SessionStore } from './session.store';
import { TimerStore } from './timer.store';
import { AuthUser, Session, Task, TimeTimer } from '../shared/models';

const ME = 'chief@opscore.local';

function task(over: Partial<Task>): Task {
  return {
    id: 'TK1', title: 'Write the brief', why: '', successCriteria: '',
    status: 'in_progress', priority: 'medium',
    responsible: [], steps: [], history: [],
    createdAt: '2026-09-24T08:00:00Z', updatedAt: '2026-09-24T08:00:00Z',
    ...over,
  } as Task;
}

function timer(author: string, startedAt = '2026-09-24T09:00:00Z'): TimeTimer {
  return { author, name: author, startedAt };
}

function session(email: string): Session {
  const user = { id: 'U1', email, name: 'Test', systemRole: 'user' } as AuthUser;
  return { token: 't', refreshToken: 'r', expiresIn: 900, user };
}

// observe() is the half of the snapshot that doesn't go through the network:
// every Task the app receives is offered to it, and it has to decide on its own
// whether the caller's clock is still running. The rules below are the ones
// that break silently — a missed clear leaves a pill ticking over a stopped
// timer, and reading someone else's timer invents one that was never started.
describe('TimerStore.observe', () => {
  let store: TimerStore;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [{ provide: ApiService, useValue: { get: () => of(null) } }],
    });
    TestBed.inject(SessionStore).set(session(ME));
    store = TestBed.inject(TimerStore);
  });

  afterEach(() => TestBed.inject(SessionStore).clear());

  it('adopts a task carrying the caller\'s stopwatch', () => {
    store.observe(task({ timeTimers: [timer(ME)] }));
    expect(store.running()).toEqual({
      taskId: 'TK1', title: 'Write the brief', startedAt: '2026-09-24T09:00:00Z',
    });
  });

  it('ignores a colleague\'s stopwatch on the same task', () => {
    store.observe(task({ timeTimers: [timer('someone@opscore.local')] }));
    expect(store.running()).toBeNull();
  });

  it('matches the caller case-insensitively', () => {
    store.observe(task({ timeTimers: [timer(ME.toUpperCase())] }));
    expect(store.running()?.taskId).toBe('TK1');
  });

  it('clears when the task it points at comes back without the timer', () => {
    store.observe(task({ timeTimers: [timer(ME)] }));
    store.observe(task({ timeTimers: [] }));
    expect(store.running()).toBeNull();
  });

  it('keeps the clock when a different task arrives without one', () => {
    store.observe(task({ timeTimers: [timer(ME)] }));
    store.observe(task({ id: 'TK2', title: 'Other', timeTimers: [] }));
    expect(store.running()?.taskId).toBe('TK1');
  });

  it('follows the clock when it moves to another task', () => {
    store.observe(task({ timeTimers: [timer(ME)] }));
    store.observe(task({ id: 'TK2', title: 'Other', timeTimers: [timer(ME, '2026-09-24T10:00:00Z')] }));
    expect(store.running()).toEqual({
      taskId: 'TK2', title: 'Other', startedAt: '2026-09-24T10:00:00Z',
    });
  });

  it('does nothing while nobody is signed in', () => {
    TestBed.inject(SessionStore).clear();
    store.observe(task({ timeTimers: [timer(ME)] }));
    expect(store.running()).toBeNull();
  });
});
