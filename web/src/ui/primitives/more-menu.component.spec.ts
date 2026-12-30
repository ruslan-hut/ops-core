import { Component } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { DsMenuAction, MoreMenuComponent } from './more-menu.component';

@Component({
  imports: [MoreMenuComponent],
  template: `<ds-more-menu [actions]="actions" (pick)="picked.push($event)" />`,
})
class HostComponent {
  actions: DsMenuAction[] = [
    { key: 'copy', icon: 'link', label: 'Copy' },
    { key: 'busy', icon: 'undo', label: 'Busy', disabled: true },
    { key: 'delete', icon: 'delete', label: 'Delete', danger: true },
  ];
  picked: string[] = [];
}

describe('MoreMenuComponent', () => {
  let fixture: ComponentFixture<HostComponent>;
  const root = () => fixture.nativeElement as HTMLElement;
  const trigger = () => root().querySelector<HTMLButtonElement>('.ds-more__btn');
  const items = () => Array.from(root().querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
  const open = () => { trigger()!.click(); fixture.detectChanges(); };

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HostComponent, TranslateModule.forRoot()] });
    fixture = TestBed.createComponent(HostComponent);
    document.body.appendChild(fixture.nativeElement);
  });
  afterEach(() => fixture.nativeElement.remove());

  it('draws nothing while there are no actions', () => {
    fixture.componentInstance.actions = [];
    fixture.detectChanges();
    expect(trigger()).toBeNull();
  });

  it('reports the picked action, closes and gives the focus back', () => {
    fixture.detectChanges();
    open();
    items()[2].click();
    fixture.detectChanges();
    expect(fixture.componentInstance.picked).toEqual(['delete']);
    expect(items().length).toBe(0);
    expect(document.activeElement).toBe(trigger());
  });

  it('walks the enabled actions with the arrows and wraps', () => {
    fixture.detectChanges();
    open();
    const key = (k: string) => document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true }));
    items()[0].focus();
    key('ArrowDown');
    expect(document.activeElement).toBe(items()[2]);
    key('ArrowDown');
    expect(document.activeElement).toBe(items()[0]);
  });

  it('closes on Escape and on a press outside', () => {
    fixture.detectChanges();
    open();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    fixture.detectChanges();
    expect(items().length).toBe(0);
    open();
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    fixture.detectChanges();
    expect(items().length).toBe(0);
  });
});
