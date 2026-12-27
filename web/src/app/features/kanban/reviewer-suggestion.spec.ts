import { Task } from '../../shared/models';
import { mayOfferReviewer } from './reviewer-suggestion';

describe('mayOfferReviewer', () => {
  const task = (over: Partial<Task> = {}): Task => ({
    status: 'in_progress',
    tags: [],
    createdBy: 'Author@x',
    reviewer: { email: 'author@x', name: 'Author' },
    ...over,
  } as Task);

  it('offers while the author is still the default reviewer', () => {
    expect(mayOfferReviewer(task())).toBeTrue();
  });

  it('leaves "no review" alone', () => {
    expect(mayOfferReviewer(task({ reviewer: null }))).toBeFalse();
  });

  it('leaves a reviewer the author picked alone', () => {
    expect(mayOfferReviewer(task({ reviewer: { email: 'other@x', name: 'Other' } }))).toBeFalse();
  });

  it('stays off ops and finished tasks', () => {
    expect(mayOfferReviewer(task({ tags: ['ops'] }))).toBeFalse();
    expect(mayOfferReviewer(task({ status: 'closed' }))).toBeFalse();
    expect(mayOfferReviewer(task({ status: 'archived' }))).toBeFalse();
  });
});
