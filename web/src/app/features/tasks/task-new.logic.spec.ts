import { responsibleUntouched } from './task-new.logic';

describe('responsibleUntouched', () => {
  const me = 'me@x';

  it('an empty list and the author alone are the form as it opened', () => {
    expect(responsibleUntouched([], me)).toBe(true);
    expect(responsibleUntouched([{ email: 'ME@x' }], me)).toBe(true);
  });

  it('a named doer is a choice, and so is the author plus someone', () => {
    expect(responsibleUntouched([{ email: 'mate@x' }], me)).toBe(false);
    expect(responsibleUntouched([{ email: me }, { email: 'mate@x' }], me)).toBe(false);
  });

  it('without a signed-in email only an empty list counts as untouched', () => {
    expect(responsibleUntouched([{ email: 'mate@x' }], undefined)).toBe(false);
    expect(responsibleUntouched([], undefined)).toBe(true);
  });
});
