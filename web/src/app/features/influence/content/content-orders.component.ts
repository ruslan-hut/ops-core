import { Component, computed, inject, input, signal } from '@angular/core';
import { monthLabel } from '../month-options';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { InfluenceHeadComponent } from '../head.component';
import { ContentDeleteComponent, ContentProductComponent, ContentTypesComponent } from './content-controls.component';
import { amount, Channel, ContentRow, orderMonth, orderView, overdue, spendMonth, Status, statuses, today } from '../../../state/influence-content/content.model';
import { ContentStore } from '../../../state/influence-content/content.store';

@Component({
  selector: 'op-content-orders', imports: [TranslateModule, InfluenceHeadComponent, ContentTypesComponent, ContentProductComponent, ContentDeleteComponent],
  templateUrl: './content-orders.component.html', styleUrl: './content.css'
})
export class ContentOrdersComponent {
  readonly list = input<Channel>('contentOrders');
  readonly titleKey = input('');
  readonly s = inject(ContentStore);
  readonly tr = inject(TranslateService);
  readonly prefix = 'influence.content.';
  readonly statuses = statuses;
  readonly retired = computed(() => new Set(this.s.catalog().filter(p => p.retired).map(p => p.ref)));
  readonly edit = signal('');
  readonly notice = signal('');
  readonly day = today();
  readonly rows = computed(() => this.s.state()[this.list()]);
  readonly view = computed(() => orderView(this.rows(), this.s.months(), this.s.filters()[this.list()], this.day));
  readonly years = computed(() => [...new Set([this.day.slice(0, 4), ...this.s.state().contentOrders.flatMap(r =>
    [orderMonth(r, this.day).slice(0, 4), spendMonth(r, this.day).slice(0, 4)])])].sort());
  money(n: number) { return new Intl.NumberFormat(this.tr.currentLang || 'uk', { maximumFractionDigits: 0 }).format(n); }
  readonly round = Math.round;
  readonly amount = amount;
  readonly overdue = overdue;
  months(y: string) { return Array.from({ length: 12 }, (_, i) => y + '-' + String(i + 1).padStart(2, '0')); }
  monthLabel(m: string, short = false) {
    const lang = this.tr.currentLang || 'uk';
    if (!short) return monthLabel(m, lang);
    return this.tr.instant(this.prefix + 'shortMonths')[Number(m.slice(5)) - 1];
  }
  period() {
    const ms = [...this.s.months()].sort(), ys = [...new Set(ms.map(m => m.slice(0, 4)))];
    if (ys.every(y => this.months(y).every(m => ms.includes(m)))) return ys.map(y => this.tr.instant(this.prefix + 'year') + ' ' + y).join(', ') + (ys.includes(this.day.slice(0, 4)) ? ' ❗' : '');
    if (ms.length === 1) return this.monthLabel(ms[0]) + (ms[0] === this.day.slice(0, 7) ? ' ❗' : '');
    if (ms.length <= 3) return ms.map(m => this.monthLabel(m, true) + ' ' + m.slice(0, 4)).join(', ');
    return this.tr.instant(this.prefix + 'period', { n: ms.length, from: this.monthLabel(ms[0]), to: this.monthLabel(ms[ms.length - 1]) });
  }
  toggleMonths(ms: string[]) {
    const prev = this.s.period.months();
    const next = ms.every(m => prev.includes(m)) ? prev.filter(m => !ms.includes(m)) : [...new Set([...prev, ...ms])];
    this.s.period.months.set(next);
  }
  yearOn(y: string) { return this.months(y).every(m => this.s.period.months().includes(m)); }
  toggleStatus(st: Status) {
    const prev = this.s.filters()[this.list()];
    this.s.filters.update(f => ({ ...f, [this.list()]: prev.includes(st) ? prev.filter(s => s !== st) : [...prev, st] }));
  }
  save(r: ContentRow, d: Partial<ContentRow>) { return this.s.save(this.list(), d, r.id); }
  async pick(pos: string, id?: string) {
    if (await this.s.save(this.list(), { pos }, id)) {
      this.edit.set('');
      if (!id) this.notice.set(this.tr.instant(this.prefix + (this.s.months().includes(this.day.slice(0, 7)) ? 'added' : 'addedOutside'), { month: this.monthLabel(this.day.slice(0, 7)) }));
    }
  }
  share(r: ContentRow, k: 'tgShared' | 'driveShared') {
    this.save(r, { [k]: !r[k], [k + 'At']: r[k] ? '' : today() });
  }
  shareHint(r: ContentRow, k: 'tgShared' | 'driveShared') {
    const date = k === 'tgShared' ? r.tgSharedAt : r.driveSharedAt;
    return this.tr.instant(this.prefix + (r[k] ? 'shared' : 'unshared'), { where: this.tr.instant(this.prefix + k), date: date ? ' · ' + this.fmt(date) : '' });
  }
  fmt(d?: string) { return d?.slice(0, 10).split('-').reverse().join('.') || ''; }
  lateHint(r: ContentRow) { return this.tr.instant(this.prefix + 'lateHint', { date: this.fmt(r.date), status: this.tr.instant(this.prefix + (r.status || 'todo')) }); }
}
