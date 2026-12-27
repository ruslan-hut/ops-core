import { TaskSummary, isOpsTags } from '../../shared/models';

/**
 * Whether the task panel may suggest the assignee's chief as reviewer.
 *
 * Only while the reviewer is still the default one, the author. "No review"
 * and a reviewer the author picked are decisions, and a suggestion that stays
 * under them would keep asking to undo them. Ops tasks are the lightweight
 * exception and finished work has nothing left to sign off.
 */
export function mayOfferReviewer(t: Pick<TaskSummary, 'status' | 'tags' | 'reviewer' | 'createdBy'>): boolean {
  if (t.status === 'closed' || t.status === 'archived' || isOpsTags(t.tags)) return false;
  const reviewer = (t.reviewer?.email || '').toLowerCase();
  return !!reviewer && reviewer === (t.createdBy || '').toLowerCase();
}
