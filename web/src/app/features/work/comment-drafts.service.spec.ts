import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';

import { SessionStore } from '../../state/session.store';
import { CommentDraftsService } from './comment-drafts.service';

describe('CommentDraftsService', () => {
  const user = signal({ email: 'Me@x' });
  let drafts: CommentDraftsService;
  beforeEach(() => {
    user.set({ email: 'Me@x' });
    TestBed.configureTestingModule({ providers: [{ provide: SessionStore, useValue: { user } }] });
    drafts = TestBed.inject(CommentDraftsService);
  });

  it('keeps a draft per task and drops a blank one', () => {
    drafts.set('T1', { text: 'half a thought', mentions: ['dev@x'] });
    drafts.set('T2', { text: '  ', mentions: [] });
    expect(drafts.get('T1')).toEqual({ text: 'half a thought', mentions: ['dev@x'] });
    expect(drafts.get('T2')).toBeUndefined();
    drafts.clear('T1');
    expect(drafts.get('T1')).toBeUndefined();
  });

  it('never shows one person the draft of another in the same tab', () => {
    drafts.set('T1', { text: 'mine', mentions: [] });
    user.set({ email: 'dev@x' });
    expect(drafts.get('T1')).toBeUndefined();
  });
});
