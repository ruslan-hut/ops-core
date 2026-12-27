import { keyboardField, pinDocumentScroll } from './doc-scroll';

describe('keyboardField', () => {
  const el = (html: string) => {
    const host = document.createElement('div');
    host.innerHTML = html;
    return host.firstElementChild;
  };

  it('is a field the keyboard comes up for', () => {
    expect(keyboardField(el('<input type="text">'))).toBeTrue();
    expect(keyboardField(el('<input>'))).toBeTrue();
    expect(keyboardField(el('<textarea></textarea>'))).toBeTrue();
    expect(keyboardField(el('<input type="file">'))).toBeFalse();
    expect(keyboardField(el('<input type="checkbox">'))).toBeFalse();
    expect(keyboardField(el('<button>x</button>'))).toBeFalse();
    expect(keyboardField(null)).toBeFalse();
  });
});

describe('pinDocumentScroll', () => {
  function fakeWindow(active: Element | null) {
    const listeners: Record<string, () => void> = {};
    const docListeners: Record<string, () => void> = {};
    const win = {
      scrollX: 0, scrollY: 0,
      scrollTo: jasmine.createSpy('scrollTo'),
      addEventListener: (t: string, f: () => void) => { listeners[t] = f; },
      removeEventListener: (t: string) => { delete listeners[t]; },
      document: {
        activeElement: active,
        addEventListener: (t: string, f: () => void) => { docListeners[t] = f; },
        removeEventListener: (t: string) => { delete docListeners[t]; },
      },
    };
    return { win, listeners, docListeners };
  }

  it('puts a scrolled document back unless a field has the keyboard', () => {
    const { win, listeners } = fakeWindow(document.createElement('button'));
    const stop = pinDocumentScroll(win as unknown as Window);
    win.scrollY = 56;
    listeners['scroll']();
    expect(win.scrollTo).toHaveBeenCalledWith(0, 0);

    win.scrollTo.calls.reset();
    win.document.activeElement = document.createElement('textarea');
    listeners['scroll']();
    expect(win.scrollTo).not.toHaveBeenCalled();

    stop();
    expect(listeners['scroll']).toBeUndefined();
  });

  it('puts it back once the field lets go', (done) => {
    const { win, docListeners } = fakeWindow(document.createElement('input'));
    pinDocumentScroll(win as unknown as Window);
    win.scrollY = 120;
    win.document.activeElement = document.body;
    docListeners['focusout']();
    setTimeout(() => {
      expect(win.scrollTo).toHaveBeenCalledWith(0, 0);
      done();
    }, 5);
  });
});
