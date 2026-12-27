import { Component, computed, inject, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { InfluenceHeadComponent } from '../head.component';
import { ContentOrdersComponent } from './content-orders.component';
import { ContentDeleteComponent, ContentTypesComponent } from './content-controls.component';
import { ContentRow, today } from '../../../state/influence-content/content.model';
import { ContentStore, Preview } from '../../../state/influence-content/content.store';

const tabs = ['contentNew', 'have', 'contentOrders', 'contentTiktok'] as const;
type Tab = typeof tabs[number];

@Component({
  selector: 'op-content', providers: [ContentStore],
  imports: [TranslateModule, InfluenceHeadComponent, ContentOrdersComponent, ContentTypesComponent, ContentDeleteComponent],
  templateUrl: './content.component.html', styleUrl: './content.css'
})
export class ContentComponent {
  readonly s = inject(ContentStore);
  readonly prefix = 'influence.content.';
  readonly tabs = tabs;
  readonly tab = signal<Tab>('have');
  readonly confirm = signal('');
  readonly message = signal('');
  readonly preview = signal<Preview | undefined>(undefined);
  private upload?: File;
  readonly novelties = computed(() => [...this.s.state().contentNew].sort((a, b) => this.rank(a) - this.rank(b)
    || (a.createdAt || '').localeCompare(b.createdAt || '')));
  readonly counts = computed(() => [0, 1, 2].map(n => this.novelties().filter(r => this.rank(r) === n).length));
  constructor() {
    const saved = localStorage.getItem('influence.content.tab') as Tab;
    if (tabs.includes(saved)) this.tab.set(saved);
  }
  open(t: Tab) {
    this.tab.set(t);
    localStorage.setItem('influence.content.tab', t);
  }
  rank(n: ContentRow) { return this.s.moved().has(n.id) ? 2 : n.sample === 'ready' ? 0 : 1; }
  count(t: Tab) {
    if (t === 'have') return 0;
    if (t === 'contentNew') return this.counts()[0] + this.counts()[1];
    return this.s.state()[t].filter(r => r.status !== 'received').length;
  }
  save(n: ContentRow, d: Partial<ContentRow>) { return this.s.save('contentNew', d, n.id); }
  sample(n: ContentRow, v: string) {
    const ready = v === 'ready';
    this.save(n, { sample: ready ? 'ready' : 'planned', sampleAt: ready ? today() : '' });
  }
  async add(field: HTMLInputElement) {
    const name = field.value.trim();
    if (name && await this.s.save('contentNew', { name })) field.value = '';
  }
  async move(n: ContentRow, confirmed = false) {
    if (!n.types?.length) {
      this.message.set('needType');
      return;
    }
    if (n.sample !== 'ready' && !confirmed) {
      this.confirm.set(n.id);
      return;
    }
    if (await this.s.save('contentOrders', { pos: 'new:' + n.id }, undefined, true)) this.message.set('sent');
    this.confirm.set('');
  }
  async file(field: HTMLInputElement) {
    this.upload = field.files?.[0];
    field.value = '';
    this.preview.set(this.upload ? await this.s.file(this.upload, false) : undefined);
  }
  async commit() {
    if (this.upload && await this.s.file(this.upload, true)) {
      this.preview.set(undefined);
      this.upload = undefined;
    }
  }
}
