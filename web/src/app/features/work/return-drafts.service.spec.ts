import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { SessionStore } from '../../state/session.store';
import { ReturnDraftsService } from './return-drafts.service';

describe('ReturnDraftsService', () => {
  const user = signal({ email: 'Me@x' });
  let drafts: ReturnDraftsService;
  beforeEach(() => {
    user.set({ email: 'Me@x' });
    TestBed.configureTestingModule({ providers: [{ provide: SessionStore, useValue: { user } }] });
    drafts = TestBed.inject(ReturnDraftsService);
  });

  it('keeps a half-filled form per task and drops an empty one', () => {
    drafts.set('T1', { reason: '', note: 'no brief' });
    drafts.set('T2', { reason: '', note: '  ' });
    expect(drafts.get('T1')).toEqual({ reason: '', note: 'no brief' });
    expect(drafts.get('T2')).toBeUndefined();
    drafts.set('T1', { reason: '', note: '' });
    expect(drafts.get('T1')).toBeUndefined();
  });

  it('never shows one person the draft of another in the same tab', () => {
    drafts.set('T1', { reason: '', note: 'mine' });
    user.set({ email: 'dev@x' });
    expect(drafts.get('T1')).toBeUndefined();
  });
});
