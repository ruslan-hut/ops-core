import { ChangeDetectionStrategy, Component, computed, effect, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter, map } from 'rxjs';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { TranslationService } from '../../core/i18n/translation.service';

import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';

import { LIBRARY_VIEWS, LibraryView, libraryViewFromUrl, rememberLibraryView } from './library.view';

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
  standalone: true,
  imports: [RouterOutlet, TranslateModule, EyebrowComponent, SegComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <!-- One row, title and view switch — same as the Work host. -->
    <header class="lib__head">
      <div class="lib__heading">
        <ds-eyebrow class="lib__eyebrow" domain="process" />
        <h1 class="ds-h1 lib__title">{{ 'library.title' | translate }}</h1>
      </div>
      <ds-seg class="lib__views"
              [inline]="true"
              iconOnly="mobile"
              [options]="viewOptions()"
              [value]="activeView()"
              [ariaLabel]="'library.views.label' | translate"
              [style.--seg-accent]="'var(--domain-process)'"
              [style.--seg-accent-soft]="'var(--domain-process-soft)'"
              (change)="switchTo($any($event))" />
    </header>

    <router-outlet />
  `,
  styles: [`
    /* The header carries the page's horizontal padding; each view keeps its
       own, so the view's padding-top is the gap below the switcher. Matches
       the Work host — same pattern, same reason. */
    .lib__head {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      align-items: center;
      gap: 0.75rem;
      padding: 0.75rem 1.25rem 0;
    }
    .lib__heading { min-width: 0; }
    .lib__eyebrow { display: none; }
    .lib__title { margin: 0; }
    .lib__views { display: block; max-width: 100%; overflow-x: auto; }
    @media (min-width: 768px) {
      .lib__head {
        grid-template-columns: auto minmax(0, 1fr);
        align-items: end;
        column-gap: 1.5rem;
        padding: 1.25rem 2rem 0;
      }
      .lib__eyebrow { display: block; }
      .lib__title { margin-top: 0.125rem; }
      .lib__views { justify-self: start; }
    }
  `]
})
export class LibraryComponent {
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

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
