import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';

import { ImageViewerComponent } from './image-viewer.component';

describe('ImageViewerComponent', () => {
  let fixture: ComponentFixture<ImageViewerComponent>;
  let cmp: ImageViewerComponent;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [ImageViewerComponent, TranslateModule.forRoot()],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    fixture = TestBed.createComponent(ImageViewerComponent);
    cmp = fixture.componentInstance;
    cmp.images = [{ id: 'a', name: 'a.png' }, { id: 'b', name: 'b.png' }, { id: 'c', name: 'c.png' }];
    cmp.index = 2;
    cmp.open = true;
    fixture.detectChanges();
  });

  const name = () => (cmp as any).current()?.name;

  it('opens on the picture it was given', () => {
    expect(name()).toBe('c.png');
  });

  it('pages with wrap-around, also from the arrow keys', () => {
    (cmp as any).step(1);
    expect(name()).toBe('a.png');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft' }));
    expect(name()).toBe('c.png');
  });

  it('ignores the arrow keys while closed', () => {
    cmp.open = false;
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }));
    expect(name()).toBe('c.png');
  });
});
