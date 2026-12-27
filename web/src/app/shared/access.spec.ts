import { docAccessOptions, documentDraftAudience, projectAccessOptions, taskAccessOptions, taskAccessValue } from './access';
import { Task } from './models';

describe('access options', () => {
  const values = (p: Parameters<typeof taskAccessOptions>[0]) => taskAccessOptions(p).map((o) => o.value);
  const task = (over: Partial<Task>) => over as Task;

  it('keeps one order everywhere', () => {
    expect(values(null)).toEqual(['', 'chiefs', 'all', 'restricted']);
    expect(projectAccessOptions().map((o) => o.value)).toEqual(['', 'chiefs', 'all', 'restricted']);
  });

  it('never offers a task more than its project allows', () => {
    expect(values({})).toEqual(['', 'restricted']);
    expect(values({ visibility: 'chiefs' })).toEqual(['', 'chiefs', 'restricted']);
    expect(values({ visibility: 'all' })).toEqual(['', 'chiefs', 'all', 'restricted']);
    expect(values({ restricted: true })).toEqual(['', 'restricted']);
  });

  it('says that closing a task in a project shuts its people out', () => {
    const closed = (p: Parameters<typeof taskAccessOptions>[0]) =>
      taskAccessOptions(p).find((o) => o.value === 'restricted')?.labelKey;
    expect(closed(null)).toBe('access.closedTask.label');
    expect(closed({})).toBe('access.closedInProject.label');
    expect(closed({ restricted: true })).toBe('access.closedInProject.label');
  });

  it('reads a task as its effective choice', () => {
    expect(taskAccessValue(task({ visibility: 'all' }))).toBe('all');
    expect(taskAccessValue(task({ visibility: 'all', linkedProjectId: 'p' }))).toBe('');
    expect(taskAccessValue(task({ visibility: 'chiefs', linkedProjectId: 'p', projectVisibility: 'all' }))).toBe('chiefs');
    expect(taskAccessValue(task({ restricted: true, linkedProjectId: 'p', projectRestricted: true }))).toBe('restricted');
    expect(taskAccessValue(task({ linkedProjectId: 'p', projectRestricted: true }))).toBe('');
  });
});

describe('document access options', () => {
  it('offers a project only to a document that serves one, and keeps one order', () => {
    expect(docAccessOptions(false).map((o) => o.value)).toEqual(['', 'chiefs', 'department', 'people']);
    expect(docAccessOptions(true).map((o) => o.value)).toEqual(['', 'chiefs', 'department', 'people', 'project']);
    expect(docAccessOptions(true).filter((o) => o.closed).map((o) => o.value)).toEqual(['chiefs', 'people', 'project']);
  });

  it('sends readers only for chosen people, and leaves a saved document\'s projects to the server', () => {
    const body = (s: string) => JSON.parse(s).body;
    expect(body(documentDraftAudience({ access: 'chiefs', ownerUnitId: '', readers: ['a@x'] })).readers).toEqual([]);
    expect(body(documentDraftAudience({ access: 'people', ownerUnitId: '', readers: ['a@x'] })).readers).toEqual(['a@x']);
    const saved = body(documentDraftAudience({ id: 'DC1', access: '', ownerUnitId: '', readers: [] }));
    expect(saved.id).toBe('DC1');
    expect('projectIds' in saved).toBeFalse();
  });
});
