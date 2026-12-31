import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter, map } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';

import { LIBRARY_VIEWS, LibraryView, LibraryViewHost, libraryViewFromUrl, rememberLibraryView } from './library.view';

/**
 * Library — the task specs a chief writes once and reuses.
 *
 * Templates and routines were two sidebar entries for one idea, differing
 * only in whether the spec fires on demand or on a schedule. The host owns
 * the page header and the switcher; each view keeps its own toolbar, its own
 * form and its own `loadComponent`, so the merge costs no lazy-loading.
 *
 * Same construction as the Work screen, down to the shared `segmentView`
 * rule — deliberately, because it is the same kind of merge.
 */
@Component({
  selector: 'op-library',
  imports: [RouterOutlet, TranslateModule, ButtonComponent, IconComponent, PageComponent, SegComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'library.title' | translate">
      <ds-seg ngProjectAs="[ds-page-views]" [inline]="true"
              [options]="viewOptions()" [value]="activeView()"
              [ariaLabel]="'library.views.label' | translate"
              (change)="switchTo($any($event))" />
      @if (action(); as a) {
        <ds-button ngProjectAs="[ds-page-actions]" variant="primary" size="toolbar" (click)="a.run()"
                   [ariaLabel]="a.labelKey | translate">
          <ds-icon ds-button-leading [name]="a.icon" [size]="18" />
          <span>{{ a.labelKey | translate }}</span>
        </ds-button>
      }

      <router-outlet (activate)="view.set($event)" (deactivate)="view.set(null)" />
    </ds-page>
  `,
  /* The outlet is an empty box before the view and would take a page gap. */
  styles: [`
    router-outlet { display: none; }
    @media (max-width: 359.98px) {
      ds-button ds-icon { display: none; }
    }
    @media (max-width: 767.98px) {
      ds-seg { order: 1; flex-basis: 100%; }
    }
  `],
})
export class LibraryComponent {
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  /** The view on screen, for the button it puts in the header. */
  protected readonly view = signal<LibraryViewHost | null>(null);
  protected readonly action = computed(() => this.view()?.headerAction?.() ?? null);

  /** `router.url` is the authority for which view is showing — a local signal
   *  would drift on a deep link or the back button. */
  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );

  /** Remembers the view on every change, so a bare link back here reopens it. */
  private readonly rememberView = effect(() => rememberLibraryView(this.url()));

  protected readonly activeView = computed<LibraryView>(() => libraryViewFromUrl(this.url()));

  protected readonly viewOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang(); // re-translate on language switch
    const icons: Record<LibraryView, string> = {
      templates: 'list_alt',
      recurring: 'autorenew',
    };
    return LIBRARY_VIEWS.map((v) => ({
      value: v,
      label: this.translate.instant('library.views.' + v),
      icon: icons[v],
    }));
  });

  protected switchTo(view: LibraryView): void {
    this.router.navigate(['/library', view]);
  }
}
