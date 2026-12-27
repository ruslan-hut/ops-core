import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { DsPastedFiles, RichTextareaComponent } from './rich-textarea.component';

describe('RichTextareaComponent paste', () => {
  let fixture: ComponentFixture<RichTextareaComponent>;
  let editor: HTMLDivElement;
  let pasted: DsPastedFiles[];

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [RichTextareaComponent, TranslateModule.forRoot()] });
    fixture = TestBed.createComponent(RichTextareaComponent);
    pasted = [];
    fixture.componentInstance.filesPasted.subscribe((f) => pasted.push(f));
    fixture.detectChanges();
    editor = fixture.nativeElement.querySelector('[contenteditable]');
  });

  const paste = (dt: DataTransfer) => {
    const ev = new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true });
    editor.dispatchEvent(ev);
    return ev;
  };

  it('hands a pasted picture to the host instead of the text', () => {
    const dt = new DataTransfer();
    dt.items.add(new File(['x'], 'image.png', { type: 'image/png' }));
    const ev = paste(dt);
    expect(ev.defaultPrevented).toBeTrue();
    expect(pasted.length).toBe(1);
    expect(pasted[0].files[0].name).toBe('image.png');
    expect(editor.querySelector('img')).toBeNull();
  });

  it('puts the host link where the caret was', () => {
    editor.innerHTML = '<p>before after</p>';
    const text = editor.querySelector('p')!.firstChild!;
    const sel = window.getSelection()!;
    const r = document.createRange();
    r.setStart(text, 7); r.collapse(true);
    sel.removeAllRanges(); sel.addRange(r);
    const dt = new DataTransfer();
    dt.items.add(new File(['x'], 'shot.png', { type: 'image/png' }));
    paste(dt);
    pasted[0].insertLink('/file/F1', 'File #1');
    const a = editor.querySelector('a')!;
    expect(a.getAttribute('href')).toBe('/file/F1');
    expect(editor.textContent!.replace(/\u00a0/g, ' ')).toBe('before File #1 after');
  });

  it('drops images out of pasted HTML and keeps the text', () => {
    editor.focus();
    const dt = new DataTransfer();
    dt.setData('text/html', '<p>before <img src="https://x/y.png"> after</p>');
    paste(dt);
    expect(pasted.length).toBe(0);
    expect(editor.querySelector('img')).toBeNull();
    expect(editor.textContent).toContain('before');
    expect(editor.textContent).toContain('after');
  });
});
