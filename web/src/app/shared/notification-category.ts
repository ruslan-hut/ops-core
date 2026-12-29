import type { InboxNotification } from '../state/notifications.store';

/** The sections of the inbox, in the order they are shown. */
export const NOTIFICATION_CATEGORIES = ['talk', 'assign', 'deadline', 'change', 'money', 'onec', 'other'] as const;
export type NotificationCategory = (typeof NOTIFICATION_CATEGORIES)[number];

export const CATEGORY_ICONS: Record<NotificationCategory | 'all', string> = {
  all: 'inbox',
  talk: 'chat_bubble',
  assign: 'assignment_ind',
  deadline: 'schedule',
  change: 'edit_note',
  money: 'request_quote',
  onec: 'inventory_2',
  other: 'notifications',
};

/**
 * What a notification is about. The kind alone doesn't say: the server writes
 * a hand-over for acceptance, a request to move a deadline and a plain edit
 * all as `changed`, and tells them apart by the change key.
 */
export function notificationCategory(n: Pick<InboxNotification, 'kind' | 'payload'>): NotificationCategory {
  switch (n.kind) {
    case 'mention':
    case 'comment':
      return 'talk';
    case 'assigned':
      return 'assign';
    case 'deadline_soon':
    case 'deadline_passed':
    case 'snooze_due':
      return 'deadline';
    case 'changed': {
      const key = n.payload?.changeKey ?? '';
      if (key.startsWith('deadline')) return 'deadline';
      if (key.startsWith('acceptance') || key.startsWith('role') || key === 'returnedToPrep') return 'assign';
      return 'change';
    }
    case 'payment_request_status':
      return 'money';
    case 'onec_audit_plan':
    case 'onec_audit_conclusions':
    case 'notice':
      return 'onec';
    default:
      return 'other';
  }
}
