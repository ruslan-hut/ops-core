import type { NotificationKind } from '../state/notifications.store';
import { NotificationCategory, notificationCategory } from './notification-category';

describe('notificationCategory', () => {
  const cases: [NotificationKind, string | undefined, NotificationCategory][] = [
    ['mention', undefined, 'talk'],
    ['comment', undefined, 'talk'],
    ['assigned', 'role', 'assign'],
    ['changed', 'roleRemoved', 'assign'],
    ['changed', 'acceptanceRequested', 'assign'],
    ['changed', 'acceptanceReturned', 'assign'],
    ['changed', 'returnedToPrep', 'assign'],
    ['deadline_soon', undefined, 'deadline'],
    ['deadline_passed', undefined, 'deadline'],
    ['snooze_due', undefined, 'deadline'],
    ['changed', 'deadlineRequested', 'deadline'],
    ['changed', 'deadlineMovedReason', 'deadline'],
    ['changed', 'status', 'change'],
    ['changed', 'fields', 'change'],
    ['changed', 'timerAutoStopped', 'change'],
    ['changed', undefined, 'change'],
    ['payment_request_status', 'paymentRequestStatus', 'money'],
    ['notice', undefined, 'onec'],
    ['onec_audit_plan', undefined, 'onec'],
    ['something_new' as NotificationKind, undefined, 'other'],
  ];
  for (const [kind, changeKey, want] of cases) {
    it(`${kind} / ${changeKey ?? '-'} is ${want}`, () => {
      expect(notificationCategory({ kind, payload: { changeKey } })).toBe(want);
    });
  }
});
