import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { firstValueFrom, forkJoin, map, switchMap } from 'rxjs';
import { ButtonComponent, ConfirmService, InputComponent, ToastService } from '../../../ui';
import { ApiService } from '../../core/api.service';
import { INFLUENCE_CURRENCIES, InfluenceDirectoryStore } from '../../state/influence.store';
import { InfluenceHeadComponent } from './head.component';
import { Glossary, filterGlossary, styleLinkLabel } from './rules';

const fields = ['evalDays', 'startDays', 'graceDays', 'warnPct', 'defaultCpv', 'commentsPer'] as const;
type NumericField = typeof fields[number];
interface Settings extends Record<NumericField, number> {
  rates: Record<string, number>;
  ratesDate: string;
  base: string;
  eur100: number | null;
  snapDays: number[];
  reportDays: number[];
  refPct: number;
  refPayDays: number;
}
interface Example { id: string; url: string; note: string }
interface Rules { settings: Settings; examples: Example[] }

@Component({
  selector: 'op-influence-rules',
  imports: [FormsModule, TranslateModule, ButtonComponent, InputComponent, InfluenceHeadComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  templateUrl: './rules.component.html',
  styleUrl: './rules.component.css',
})
export class InfluenceRulesComponent {
  private readonly api = inject(ApiService);
  private readonly directory = inject(InfluenceDirectoryStore);
  private readonly i18n = inject(TranslateService);
  private readonly confirm = inject(ConfirmService);
  private readonly toast = inject(ToastService);
  protected readonly sections = [
    ['upd', '🔄'], ['cells', 'ℹ️'], ['score', '🏆'], ['views', '📈'], ['read', '📊'],
    ['calc', '🧮'], ['content', '🎨'], ['qty', '🔢'], ['comp', '⚔️'], ['ctab', '📸'],
    ['fx', '💱'], ['staff', '👥'], ['set', '⚙️'],
  ];
  protected readonly fields = fields;
  protected readonly currencies = INFLUENCE_CURRENCIES;
  protected readonly bounds = { evalDays: [3,60], startDays: [0,14], graceDays: [0,14], warnPct: [0,200], defaultCpv: [0,Infinity], commentsPer: [500,100000] };
  protected readonly data = signal<Rules | null>(null);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  protected readonly query = signal('');
  protected readonly expanded = new Set<string>();
  protected readonly link = signal('');
  protected readonly note = signal('');
  protected readonly label = styleLinkLabel;
  private readonly countries = signal<string[]>([]);
  private readonly lang = toSignal(this.i18n.onLangChange.pipe(map(event => event.lang)), { initialValue: this.i18n.currentLang || 'uk' });
  protected readonly args = computed(() => {
    const s = this.data()?.settings;
    if (!s) return {};
    const lang = this.lang();
    const names = new Intl.DisplayNames([lang], { type: 'region' });
    const name = (code: string) => /^[A-Z]{2}$/.test(code) ? names.of(code) : code;
    const eur = s.rates['EUR'];
    const date = s.ratesDate.split('-').reverse().join('.');
    return { ...s, reportRange: s.reportDays.join('–'), reportEnd: s.reportDays[1], snapDays: [...new Set([...s.snapDays, s.evalDays])].sort((a,b) => a-b).join(', '), ratesDate: date, eur: eur.toLocaleString(lang, { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
      eur100: s.eur100?.toLocaleString(lang, { maximumFractionDigits: 0 }) ?? '—', defaultCpv: s.defaultCpv.toLocaleString(lang, { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
      commentsPer: s.commentsPer.toLocaleString(lang), focus: this.countries().map(name).join(', '),
      foreignFocus: this.countries().filter(c => c !== 'UA').map(name).join(', ') };
  });

  private readonly glossary = toSignal(toObservable(this.args).pipe(
    switchMap(args => this.i18n.stream('influenceRules.glossary', args)),
    map(value => Array.isArray(value) ? value as Glossary : [])), { initialValue: [] as Glossary });
  protected readonly matches = computed(() => filterGlossary(this.glossary(), this.query()));

  constructor() { void this.load(); }

  protected async load(): Promise<void> {
    this.error.set(false);
    try {
      const { rules, countries } = await firstValueFrom(forkJoin({
        rules: this.api.get<Rules>('/influence/rules'), countries: this.directory.listCountries(),
      }));
      this.data.set(rules);
      this.countries.set(countries.filter(c => c.focus).map(c => c.code));
    } catch { this.error.set(true); }
  }

  protected toggleTable(key: string, open: boolean): void {
    if (this.query().trim()) return;
    if (open) this.expanded.add(key);
    else this.expanded.delete(key);
  }

  protected numeric(input: HTMLInputElement, key: NumericField | 'rate', old: number, currency = ''): void {
    const raw = input.value.trim().replace(',', '.');
    const n = key === 'rate' || key === 'defaultCpv' ? Number(raw) : Math.round(Number(raw));
    input.value = String(old).replace('.', ',');
    if (!raw || !Number.isFinite(n) || (key === 'rate' ? n <= 0 : n < this.bounds[key][0] || n > this.bounds[key][1])) {
      this.toast.danger(this.i18n.instant('influenceRules.invalid'));
      return;
    }
    void this.save(key === 'rate' ? { rates: { [currency]: n } } : { [key]: n });
  }

  protected async save(patch: object): Promise<void> {
    await this.change(async () => {
      const settings = await firstValueFrom(this.api.patch<Settings>('/influence/rules/settings', patch));
      this.data.update(current => current && { ...current, settings });
    }, 'saved');
  }

  protected async add(): Promise<void> {
    if (!this.link().trim()) { this.toast.danger(this.i18n.instant('influenceRules.linkRequired')); return; }
    await this.change(async () => {
      const item = await firstValueFrom(this.api.post<Example>('/influence/rules/examples', { url: this.link(), note: this.note() }));
      this.data.update(current => current && { ...current, examples: [item, ...current.examples] });
      this.link.set(''); this.note.set('');
    }, 'added');
  }

  protected async remove(id: string): Promise<void> {
    if (!await this.confirm.ask({ message: this.i18n.instant('influenceRules.removeConfirm'), danger: true })) return;
    await this.change(async () => {
      await firstValueFrom(this.api.delete('/influence/rules/examples/' + encodeURIComponent(id)));
      this.data.update(current => current && { ...current, examples: current.examples.filter(item => item.id !== id) });
    }, 'removed');
  }

  private async change(write: () => Promise<void>, message: string): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try { await write(); this.toast.success(this.i18n.instant('influenceRules.' + message)); }
    catch { this.toast.danger(this.i18n.instant('influenceRules.failed')); }
    finally { this.busy.set(false); }
  }
}
