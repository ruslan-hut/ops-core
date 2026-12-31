import { TestBed } from '@angular/core/testing';
import { of, Subject } from 'rxjs';
import { ApiService } from '../core/api.service';
import { InboxNotification, NotificationsStore } from './notifications.store';

function notice(id: string): InboxNotification {
  return { id, recipientEmail: 'test@example.com', kind: 'assigned', payload: { taskId: id }, createdAt: '2026-01-01T00:00:00Z' };
}

describe('NotificationsStore read failures', () => {
  let store: NotificationsStore;
  let result: Subject<void>;
  beforeEach(() => {
    result = new Subject<void>();
    const api = {
      get: () => of({ rows: [notice('a'), notice('b')], unread: 5 }),
      post: () => result,
    };
    TestBed.configureTestingModule({ providers: [{ provide: ApiService, useValue: api }] });
    store = TestBed.inject(NotificationsStore);
    store.load().subscribe();
  });

  it('restores a rejected single read without losing a realtime arrival', () => {
    store.markRead('a').subscribe({ error: () => {} });
    expect(store.unread()).toBe(4);
    store.applyCreated(notice('c'));
    result.error(new Error('offline'));
    expect(store.unread()).toBe(6);
    expect(store.rows().map(n => n.id)).toEqual(['c', 'a', 'b']);
    expect(store.rows().every(n => !n.readAt)).toBeTrue();
  });

  it('limits a section read to its ids and never restores a deleted row', () => {
    store.markAllRead(['a']).subscribe({ error: () => {} });
    expect(store.rows()[0].readAt).toBeTruthy();
    expect(store.rows()[1].readAt).toBeUndefined();
    store.dropTasks(['a']);
    result.error(new Error('offline'));
    expect(store.rows().map(n => n.id)).toEqual(['b']);
    expect(store.unread()).toBe(4);
  });

  it('restores the total beyond the visible history on a failed global read', () => {
    store.markAllRead().subscribe({ error: () => {} });
    expect(store.unread()).toBe(0);
    result.error(new Error('offline'));
    expect(store.unread()).toBe(5);
  });

  it('keeps a newer server snapshot when an earlier write fails', () => {
    store.markAllRead().subscribe({ error: () => {} });
    store.load().subscribe();
    result.error(new Error('offline'));
    expect(store.unread()).toBe(5);
  });
});
