import { taskColor } from './task-color';
import { Project, Task } from './models';

function task(over: Partial<Task> = {}): Task {
  return { id: 'T1', title: 't', status: 'draft', priority: 'medium', steps: [], ...over } as Task;
}

function project(over: Partial<Project> = {}): Project {
  return { id: 'P1', name: 'p', kind: 'initiative', status: 'active' } as Project & typeof over;
}

describe('taskColor', () => {
  it('is empty for an unmarked task outside any project', () => {
    expect(taskColor(task(), undefined)).toBe('');
  });

  it('is the task\'s own colour outside a project', () => {
    expect(taskColor(task({ color: 'teal' }), undefined)).toBe('teal');
  });

  it('is the project\'s colour inside a project', () => {
    const p = { ...project(), color: 'blue' } as Project;
    expect(taskColor(task({ linkedProjectId: 'P1', color: 'teal' }), p)).toBe('blue');
  });

  it('is empty inside an unmarked project, whatever the task says', () => {
    expect(taskColor(task({ linkedProjectId: 'P1', color: 'teal' }), project())).toBe('');
  });

  it('is empty while the project has not loaded', () => {
    expect(taskColor(task({ linkedProjectId: 'P1', color: 'teal' }), undefined)).toBe('');
  });
});
