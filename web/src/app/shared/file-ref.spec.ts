import { fileRefPath, fileRefTarget } from './file-ref';

describe('file-ref', () => {
  it('round-trips a file id through a link', () => {
    const a = document.createElement('a');
    a.setAttribute('href', fileRefPath('F12'));
    const span = document.createElement('span');
    a.append(span);
    expect(fileRefTarget({ target: span } as unknown as Event)).toBe('F12');
  });

  it('ignores other links', () => {
    const a = document.createElement('a');
    a.setAttribute('href', '/task/Tc32d41b2');
    expect(fileRefTarget({ target: a } as unknown as Event)).toBeNull();
  });
});
