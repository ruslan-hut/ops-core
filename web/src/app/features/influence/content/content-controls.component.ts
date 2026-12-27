import { Component, computed, inject, input, output, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Choice, findProducts, standardTypes } from '../../../state/influence-content/content.model';

function position(anchor: HTMLElement, panel: HTMLElement) {
  const box = anchor.getBoundingClientRect();
  panel.style.left = Math.max(8, Math.min(box.left, innerWidth - panel.offsetWidth - 8)) + 'px';
  panel.style.top = (box.bottom + panel.offsetHeight < innerHeight ? box.bottom + 4 : Math.max(8, box.top - panel.offsetHeight - 4)) + 'px';
}

@Component({
  selector: 'op-content-types', imports: [TranslateModule], styleUrl: './content.css',
  template: `
    <button type="button" class="type-btn" #anchor (click)="open(anchor,panel)" [disabled]="disabled()">{{ label() }}</button>
    <div popover="auto" #panel class="popup" (toggle)="closed($event)">
      <label><input type="checkbox" [checked]="all()" (change)="toggleAll()">{{ 'influence.content.allTypes' | translate }}</label>
      @for (t of options(); track t) {
        <label><input type="checkbox" [checked]="draft().includes(t)" (change)="toggle(t)">{{ typeLabel(t) }}</label>
      }
      <input #custom [placeholder]="'influence.content.custom' | translate" (keydown.enter)="add(custom);$event.preventDefault()">
      <button class="inf-btn" (click)="panel.hidePopover()">{{ 'influence.content.done' | translate }}</button>
    </div>`
})
export class ContentTypesComponent {
  readonly value = input<string[]>([]);
  readonly disabled = input(false);
  readonly save = output<string[]>();
  readonly draft = signal<string[]>([]);
  readonly options = signal<string[]>([]);
  readonly all = computed(() => standardTypes.every(t => this.draft().includes(t)));
  private tr = inject(TranslateService);
  typeLabel(t: string) {
    const i = standardTypes.indexOf(t);
    return i < 0 ? t : this.tr.instant('influence.content.type' + i);
  }
  label() {
    const v = this.value();
    if (!v.length) return this.tr.instant('influence.content.chooseType');
    if (v.length === standardTypes.length && standardTypes.every(t => v.includes(t))) return this.tr.instant('influence.content.allTypes');
    return v.map(t => this.typeLabel(t)).join(', ');
  }
  open(anchor: HTMLElement, panel: HTMLElement) {
    this.draft.set([...this.value()]);
    this.options.set([...new Set([...standardTypes, ...this.value()])]);
    panel.showPopover();
    position(anchor, panel);
  }
  toggle(t: string) { this.draft.update(v => v.includes(t) ? v.filter(x => x !== t) : [...v, t]); }
  toggleAll() { this.draft.update(v => this.all() ? v.filter(t => !standardTypes.includes(t)) : [...new Set([...standardTypes, ...v])]); }
  add(field: HTMLInputElement) {
    const t = field.value.trim();
    if (!t) return;
    if (!this.options().includes(t)) this.options.update(v => [...v, t]);
    if (!this.draft().includes(t)) this.toggle(t);
    field.value = '';
  }
  closed(event: Event) {
    if ((event as ToggleEvent).newState !== 'closed') return;
    const next = this.options().filter(t => this.draft().includes(t));
    if (next.length !== this.value().length || next.some(t => !this.value().includes(t))) this.save.emit(next);
  }
}

@Component({
  selector: 'op-content-product', imports: [TranslateModule], styleUrl: './content.css',
  template: `
    <input #field [value]="query()" [placeholder]="'influence.content.pickProduct' | translate" autocomplete="off"
      (input)="search(field,panel)" (blur)="panel.hidePopover()" (keydown.escape)="panel.hidePopover()">
    <div popover="manual" class="popup" #panel>
      @for (p of hits(); track p.ref) {
        <button class="choice" (mousedown)="$event.preventDefault()" (click)="pick.emit(p.ref);query.set('');panel.hidePopover()">
          {{ p.retired ? '❌ ' : '' }}{{ p.ref.startsWith('new:') ? '🆕 ' : '' }}{{ p.name }}
          @if (p.ref.startsWith('new:')) {<small>{{ 'influence.content.newReady' | translate }}</small>}
          @else {<small>{{ p.article || p.code }}</small>}
        </button>
      } @empty { {{ 'influence.content.noProducts' | translate }} }
    </div>`
})
export class ContentProductComponent {
  readonly choices = input.required<Choice[]>();
  readonly pick = output<string>();
  readonly query = signal('');
  readonly hits = computed(() => findProducts(this.query(), this.choices()));
  search(field: HTMLInputElement, panel: HTMLElement) {
    this.query.set(field.value);
    if (!field.value.trim()) {
      panel.hidePopover();
      return;
    }
    panel.showPopover();
    position(field, panel);
  }
}

@Component({
  selector: 'op-content-delete', imports: [TranslateModule], styleUrl: './content.css',
  template: `@if (asking()) {
 <span>{{ 'influence.content.delete' | translate }}</span>
 <button class="inf-opt" (click)="asking.set(false);remove.emit()">{{ 'influence.content.yes' | translate }}</button>
 <button class="inf-opt" (click)="asking.set(false)">{{ 'influence.content.no' | translate }}</button>
 } @else {<button class="icon" [attr.aria-label]="'influence.content.delete' | translate" (click)="asking.set(true)">×</button>}`
})
export class ContentDeleteComponent { readonly asking = signal(false); readonly remove = output<void>(); }
