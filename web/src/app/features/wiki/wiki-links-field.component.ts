import { Component, computed, inject, model } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { WikiStore } from '../../state/wiki.store';
import { DocumentsStore } from '../../state/documents.store';
import { resolveWikiLink, wikiLinkOptions } from '../../shared/wiki-links';
import { IconComponent } from '../../../ui/primitives/icon.component';

/**
 * Picker for a not-yet-saved task's /wiki refs — the create dialogs bind
 * `[(links)]` and send the array as `wikiLinks`. The task drawer edits a
 * live task through PATCH instead and renders its own list; both resolve
 * through shared/wiki-links.ts.
 */
@Component({
  selector: 'op-wiki-links-field',
  standalone: true,
  imports: [TranslateModule, IconComponent],
  template: `
    @if (views().length > 0) {
      <ul class="wlf__list">
        @for (v of views(); track v.ref) {
          <li class="wlf__item">
            <ds-icon [name]="v.icon" [size]="14" />
            <span class="wlf__title" [class.wlf__title--missing]="!v.route">
              {{ v.route ? v.title : ('taskPanel.wikiLinks.missing' | translate) }}
            </span>
            <button type="button" class="wlf__x" (click)="remove(v.ref)"
                    [attr.aria-label]="'taskPanel.wikiLinks.remove' | translate">
              <ds-icon name="close" [size]="12" />
            </button>
          </li>
        }
      </ul>
    }
    @if (options().articles.length > 0 || options().docs.length > 0) {
      <select #sel class="wlf__select" (change)="add(sel)">
        <option value="">{{ 'taskPanel.wikiLinks.addPlaceholder' | translate }}</option>
        @if (options().articles.length > 0) {
          <optgroup [label]="'wiki.docs.handbookGroup' | translate">
            @for (o of options().articles; track o.ref) {
              <option [value]="o.ref">{{ o.title }}</option>
            }
          </optgroup>
        }
        @if (options().docs.length > 0) {
          <optgroup [label]="'wiki.docs.documentsGroup' | translate">
            @for (o of options().docs; track o.ref) {
              <option [value]="o.ref">{{ o.title }}</option>
            }
          </optgroup>
        }
      </select>
    }
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 0.25rem; flex: 1; min-width: 0; }
    .wlf__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.125rem; }
    .wlf__item {
      display: flex; align-items: center; gap: 0.375rem;
      padding: 0.125rem 0.375rem;
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
    }
    .wlf__item:hover { background: var(--surface-sunken); }
    .wlf__title { flex: 1; min-width: 0; font-size: 0.8125rem; color: var(--text-primary); word-break: break-word; }
    .wlf__title--missing { color: var(--text-muted); font-style: italic; }
    .wlf__x {
      background: transparent; border: none; cursor: pointer;
      padding: 0.125rem; border-radius: var(--radius-sm);
      color: var(--text-muted);
    }
    .wlf__x:hover { color: var(--status-blocked-fg); }
    .wlf__select {
      width: 100%;
      padding: 0.25rem 0.5rem;
      background: var(--surface-canvas);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
      font: inherit; font-size: 0.8125rem;
    }
    .wlf__select:focus { outline: none; border-color: var(--accent); }
  `],
})
export class WikiLinksFieldComponent {
  private readonly wiki = inject(WikiStore);
  private readonly documents = inject(DocumentsStore);

  readonly links = model<string[]>([]);

  protected readonly views = computed(() =>
    this.links().map((r) => resolveWikiLink(r, this.wiki.index(), this.documents.list())));

  protected readonly options = computed(() =>
    wikiLinkOptions(this.links(), this.wiki.index(), this.documents.list()));

  constructor() {
    // Cached by the store after the first load; a failure just leaves the
    // handbook group on its own.
    this.documents.load().subscribe({ error: () => {} });
  }

  protected add(sel: HTMLSelectElement): void {
    const ref = sel.value;
    sel.value = '';
    if (ref) this.links.set([...this.links(), ref]);
  }

  protected remove(ref: string): void {
    this.links.set(this.links().filter((r) => r !== ref));
  }
}
