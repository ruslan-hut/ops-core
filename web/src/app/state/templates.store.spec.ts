import { taskFieldsFromTemplate } from './templates.store';
import { Template } from '../shared/models';

describe('taskFieldsFromTemplate', () => {
  const base: Template = {
    id: 'tpl1', name: 'Weekly report', priority: 'high', steps: [],
    createdBy: 'a@x.com', createdAt: '2026-01-01T00:00:00Z',
  };

  it('maps the template name onto the task title and keeps priority', () => {
    const f = taskFieldsFromTemplate(base);
    expect(f.title).toBe('Weekly report');
    expect(f.priority).toBe('high');
  });

  it('tolerates a legacy null steps list and drops blank steps', () => {
    expect(taskFieldsFromTemplate({ ...base, steps: null as unknown as string[] }).steps).toEqual([]);
    expect(taskFieldsFromTemplate({ ...base, steps: ['a', ' ', 'b'] }).steps).toEqual(['a', 'b']);
  });

  it('turns missing optional fields into empty strings', () => {
    const f = taskFieldsFromTemplate(base);
    expect(f.description).toBe('');
    expect(f.processName).toBe('');
    expect(f.processMacro).toBe('');
  });
});
