import { TranslateService } from '@ngx-translate/core';

import { notificationChangeText } from './notification-text';
import { NotificationPayload } from '../state/notifications.store';

/**
 * A stand-in for TranslateService that mirrors what the real dictionaries
 * say for the keys this helper touches, and returns the key itself for a
 * miss — which is exactly what ngx-translate does, and how a missing key
 * shows up on screen.
 */
const DICT: Record<string, string> = {
  'common.listSeparator': ', ',
  'task.status.in_progress': 'In progress',
  'notifications.role.responsible': 'responsible',
  'notifications.field.title': 'title',
  'notifications.field.deadline': 'deadline',
  'notifications.change.status': 'Status: {status}',
  'paymentRequests.status.Утверждено': 'approved',
  'notifications.change.paymentRequestStatus': 'Status: {paymentStatus}',
  'notifications.change.paymentRequestStatusComment': 'Status: {paymentStatus} — {comment}',
  'notifications.change.fields': 'Changed: {fields}',
  'notifications.change.role': 'Added you as {role}',
  'notifications.change.deadlineRequested': 'Asked to move the deadline to {date} — {reason}',
  'notifications.change.deadlineApproved': 'Approved the deadline change',
  'notifications.change.acceptanceReturned': 'Sent back for rework: {reason} — {note}',
  'acceptance.reason.unclear': 'Unclear what to do',
  'acceptance.reason.other': 'Other',
};

const translate = {
  instant(key: string, args?: Record<string, string>): string {
    const tpl = DICT[key];
    if (tpl === undefined) return key;
    return tpl.replace(/\{(\w+)\}/g, (_, name) => args?.[name] ?? '');
  },
} as TranslateService;

const render = (payload: NotificationPayload) => notificationChangeText(payload, translate);

describe('notificationChangeText', () => {
  it('names the status instead of printing its code', () => {
    expect(render({ changeKey: 'status', changeArgs: { status: 'in_progress' } }))
      .toBe('Status: In progress');
  });

  it('names each edited field and joins them', () => {
    expect(render({ changeKey: 'fields', changeArgs: { fields: 'title,deadline' } }))
      .toBe('Changed: title, deadline');
  });

  it('names the assignment role', () => {
    expect(render({ changeKey: 'role', changeArgs: { role: 'responsible' } }))
      .toBe('Added you as responsible');
  });

  it('formats a date argument and passes user text through untouched', () => {
    expect(render({
      changeKey: 'deadlineRequested',
      changeArgs: { date: '2026-03-04T00:00:00Z', reason: 'waiting on the supplier' },
    })).toBe('Asked to move the deadline to 4 Mar 2026 — waiting on the supplier');
  });

  it('names the return reason of an acceptance, and only there', () => {
    expect(render({ changeKey: 'acceptanceReturned', changeArgs: { reason: 'unclear', note: 'which shop?' } }))
      .toBe('Sent back for rework: Unclear what to do — which shop?');
    // A deadline request's reason is the asker's own words, even when they
    // happen to spell a code.
    expect(render({ changeKey: 'deadlineRequested', changeArgs: { date: '', reason: 'other' } }))
      .toBe('Asked to move the deadline to  — other');
  });

  it('renders a key that takes no arguments', () => {
    expect(render({ changeKey: 'deadlineApproved' })).toBe('Approved the deadline change');
  });

  it('falls back to the excerpt on rows written before changeKey existed', () => {
    expect(render({ excerpt: 'status → in_progress' })).toBe('status → in_progress');
  });

  it('is empty when there is nothing to say', () => {
    expect(render({})).toBe('');
    expect(notificationChangeText(undefined, translate)).toBe('');
  });

  it('leaves an unparseable date alone rather than showing Invalid Date', () => {
    expect(render({ changeKey: 'deadlineRequested', changeArgs: { date: 'soon', reason: 'x' } }))
      .toBe('Asked to move the deadline to soon — x');
  });

  describe('payment request status', () => {
    it('names the status from 1C and adds the comment', () => {
      expect(notificationChangeText(
        { changeKey: 'paymentRequestStatus', changeArgs: { paymentStatus: 'Утверждено' } },
        translate,
      )).toBe('Status: approved');
      expect(notificationChangeText(
        { changeKey: 'paymentRequestStatusComment', changeArgs: { paymentStatus: 'Утверждено', comment: 'ok' } },
        translate,
      )).toBe('Status: approved — ok');
    });

    it('shows a status the dictionary does not know under its own name', () => {
      expect(notificationChangeText(
        { changeKey: 'paymentRequestStatus', changeArgs: { paymentStatus: 'НовыйСтатус' } },
        translate,
      )).toBe('Status: НовыйСтатус');
    });
  });
});
