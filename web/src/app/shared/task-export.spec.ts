import { Task } from './models';
import { TaskExportInput, taskExportFilename, taskMarkdown } from './task-export';

const task = (over: Partial<Task> = {}): Task => ({
  id: 'a1b2c3d4e5',
  title: 'Landing page',
  why: '',
  successCriteria: '',
  status: 'in_progress',
  priority: 'high',
  responsible: [{ email: 'a@x.dev', name: 'Ann' }],
  watchers: [],
  isUnpacked: false,
  steps: [],
  checkins: [],
  escalations: [],
  comments: [],
  history: [],
  createdBy: 'b@x.dev',
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-01T10:00:00Z',
  ...over,
});

const input = (over: Partial<TaskExportInput> = {}): TaskExportInput => ({
  task: task(),
  link: 'https://s.example.com/t/a1b2c3d4',
  ref: 'a1b2c3d4',
  parts: [],
  hiddenParts: 0,
  files: [],
  deps: [],
  linkFor: (id) => `https://s.example.com/t/${id}`,
  t: (k) => k,
  ...over,
});

describe('task-export', () => {
  it('carries the title, the reference and the link to the task itself', () => {
    const md = taskMarkdown(input());
    expect(md).toContain('# Landing page');
    expect(md).toContain('a1b2c3d4 · https://s.example.com/t/a1b2c3d4');
  });

  it('leaves the conversation out', () => {
    const md = taskMarkdown(input({
      task: task({
        comments: [{ id: 'c1', author: 'a@x.dev', name: 'Ann', text: 'secret note', at: '2026-11-02T10:00:00Z' }],
      } as Partial<Task>),
    }));
    expect(md).not.toContain('secret note');
  });

  it('lists the parts with their state, and says how many it cannot show', () => {
    const md = taskMarkdown(input({
      parts: [
        task({ id: 'p1', title: 'Copy', status: 'closed' }),
        task({ id: 'p2', title: 'Design', status: 'in_progress' }),
      ],
      hiddenParts: 2,
    }));
    expect(md).toContain('- [x] [Copy](https://s.example.com/t/p1)');
    expect(md).toContain('- [ ] [Design](https://s.example.com/t/p2)');
    expect(md).toContain('taskParts.hidden');
  });

  it('lists the files and the related tasks', () => {
    const md = taskMarkdown(input({
      files: [{ name: 'brief.pdf', sizeBytes: 2048 }],
      parent: task({ id: 'par', title: 'Site' }),
      deps: [{ id: 'dep1', title: 'Brand book' }, { id: 'dep2' }],
    }));
    expect(md).toContain('- brief.pdf (2.0 KB)');
    expect(md).toContain('[Site](https://s.example.com/t/par)');
    expect(md).toContain('[Brand book](https://s.example.com/t/dep1)');
    // An unloaded dependency still links, under its id.
    expect(md).toContain('[dep2](https://s.example.com/t/dep2)');
  });

  it('links the project by its own link, not the task route', () => {
    const md = taskMarkdown(input({ project: { name: 'Restyle', link: 'https://s.example.com/p/restyle' } }));
    expect(md).toContain('[Restyle](https://s.example.com/p/restyle)');
  });

  it('skips a section the task has nothing for', () => {
    const md = taskMarkdown(input());
    expect(md).not.toContain('taskParts.title');
    expect(md).not.toContain('taskPanel.labels.attachments');
    expect(md).not.toContain('taskExport.related');
  });

  it('carries the description and the deadline', () => {
    const md = taskMarkdown(input({
      task: task({ description: 'Build the page', deadline: '2026-12-01T09:00:00Z' }),
    }));
    expect(md).toContain('Build the page');
    expect(md).toContain('task.fields.deadline');
    expect(md).toMatch(/2026-12-01/);
  });

  it('reads the rich-text content as Markdown, not as HTML', () => {
    const md = taskMarkdown(input({
      task: task({
        description: '<p>Ship it with <strong>care</strong> and a <a href="https://x.dev">link</a>.</p>'
          + '<ul><li>One&nbsp;item</li><li>Another</li></ul>',
        why: '<div>Because <em>revenue</em></div>',
      }),
    }));
    expect(md).toContain('Ship it with **care** and a [link](https://x.dev).');
    expect(md).toContain('- One item');
    expect(md).toContain('- Another');
    expect(md).toContain('Because *revenue*');
    expect(md).not.toContain('<p>');
    expect(md).not.toContain('&nbsp;');
  });

  it('names the file by reference and title', () => {
    expect(taskExportFilename('a1b2c3d4', 'Landing page / v2')).toBe('a1b2c3d4-Landing-page-v2.md');
    expect(taskExportFilename('a1b2c3d4', '   ')).toBe('a1b2c3d4.md');
  });

  it('keeps only letters and digits in the file name', () => {
    // Punctuation, quotes, dots, slashes and emoji can't reach the name.
    const rocket = '\u{1F680}';
    const check = '\u2705';
    expect(taskExportFilename('a1b2c3d4', `Fix: "landing" / check-list #3 ${rocket} (v2)?`))
      .toBe('a1b2c3d4-Fix-landing-check-list-3-v2.md');
    expect(taskExportFilename('a1b2c3d4', 'report.final.v1')).toBe('a1b2c3d4-report-final-v1.md');
    expect(taskExportFilename('a1b2c3d4', '../../etc/passwd')).toBe('a1b2c3d4-etc-passwd.md');
    // A non-Latin title keeps its own script.
    expect(taskExportFilename('a1b2c3d4', 'Лендінг: версія 2'))
      .toBe('a1b2c3d4-Лендінг-версія-2.md');
    // A title that is nothing but emoji leaves the reference alone.
    expect(taskExportFilename('a1b2c3d4', `${rocket} ${check}`)).toBe('a1b2c3d4.md');
  });
});
