import { copyText } from './clipboard';

describe('copyText', () => {
  let writeText: jasmine.Spy;
  let exec: jasmine.Spy;
  let warn: jasmine.Spy;

  function withClipboard(present: boolean): void {
    spyOnProperty(navigator, 'clipboard', 'get').and.returnValue(
      (present ? { writeText } : undefined) as unknown as Clipboard);
  }

  beforeEach(() => {
    writeText = jasmine.createSpy('writeText');
    exec = spyOn(document, 'execCommand');
    warn = spyOn(console, 'warn');
  });

  it('writes through the Clipboard API without the fallback', async () => {
    writeText.and.resolveTo();
    withClipboard(true);
    expect(await copyText('Tc32d41b2')).toBeTrue();
    expect(writeText).toHaveBeenCalledWith('Tc32d41b2');
    expect(exec).not.toHaveBeenCalled();
    expect(warn).not.toHaveBeenCalled();
  });

  it('falls back to execCommand when writeText is refused', async () => {
    writeText.and.rejectWith(new DOMException('denied', 'NotAllowedError'));
    exec.and.returnValue(true);
    withClipboard(true);
    expect(await copyText('Tc32d41b2')).toBeTrue();
    expect(exec).toHaveBeenCalledWith('copy');
    expect(warn).toHaveBeenCalledWith('[clipboard]', 'NotAllowedError', 'denied');
  });

  it('reports failure when the fallback fails too', async () => {
    writeText.and.rejectWith(new DOMException('denied', 'NotAllowedError'));
    exec.and.returnValue(false);
    withClipboard(true);
    expect(await copyText('x')).toBeFalse();
    expect(warn).toHaveBeenCalledWith('[clipboard]', 'execCommand', 'copy returned false');
  });

  it('uses the fallback when there is no Clipboard API', async () => {
    exec.and.returnValue(true);
    withClipboard(false);
    expect(await copyText('x')).toBeTrue();
    expect(exec).toHaveBeenCalledWith('copy');
  });

  it('copies the text it was given and leaves no textarea behind', async () => {
    let copied = '';
    exec.and.callFake(() => {
      copied = (document.activeElement as HTMLTextAreaElement).value;
      return true;
    });
    withClipboard(false);
    const before = document.querySelectorAll('textarea').length;
    await copyText('id and title');
    expect(copied).toBe('id and title');
    expect(document.querySelectorAll('textarea').length).toBe(before);
  });

  it('gives focus back to what had it', async () => {
    const button = document.createElement('button');
    document.body.appendChild(button);
    button.focus();
    exec.and.returnValue(true);
    withClipboard(false);
    await copyText('x');
    expect(document.activeElement).toBe(button);
    button.remove();
  });
});
