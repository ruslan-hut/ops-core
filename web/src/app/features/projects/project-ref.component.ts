import { ButtonComponent } from '../../../ui/primitives/button.component';
import { Subscription } from 'rxjs';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ProjectsStore } from '../../state/projects.store';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';

/**
 * `/p/:slug` — a project by its slug ("pick"), the short link s.example.com
 * carries. The slug is unique regardless of case, so one match opens
 * /projects/:id in place of this URL; none says so. The list is small
 * and the store usually already holds it, so the lookup is local.
 */
@Component({
  selector: 'op-project-ref',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ButtonComponent, RouterLink, TranslateModule, CardComponent, IconComponent, PageComponent, SkeletonComponent],
  template: `
<ds-page [heading]="'projectRef.title' | translate: { slug: slug() }">
  @if (state() === 'loading') {
    <ds-skeleton height="3rem" />
  } @else if (state() === 'failed') {
    <div role="alert">
      {{ 'projects.errors.loadFailed' | translate }}
      <ds-button size="sm" variant="secondary" (click)="resolve()">{{ 'common.retry' | translate }}</ds-button>
    </div>
  } @else {
    <ds-card padding="lg">
      <div class="pr__empty">
        <ds-icon name="search_off" [size]="32" />
        <p>{{ 'projectRef.notFound' | translate }}</p>
        <a routerLink="/projects">{{ 'projectRef.toProjects' | translate }}</a>
      </div>
    </ds-card>
  }
</ds-page>
  `,
  styles: [`
    .pr__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      color: var(--text-secondary); text-align: center;
    }
    .pr__empty p { margin: 0; }
  `],
})
export class ProjectRefComponent implements OnInit {
  private readonly store = inject(ProjectsStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly slug = signal('');
  protected readonly state = signal<'loading' | 'failed' | 'none'>('loading');

  private request?: Subscription;

  ngOnInit(): void {
    this.route.paramMap.pipe(takeUntilDestroyed(this.destroyRef)).subscribe((p) => {
      this.slug.set(p.get('slug') ?? '');
      this.resolve();
    });
  }

  protected resolve(): void {
    this.request?.unsubscribe();
    const slug = this.slug();
    this.state.set('loading');
    if (this.open(slug)) return;
    this.request = this.store.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { if (!this.open(slug)) this.state.set('none'); },
      error: () => this.state.set('failed'),
    });
  }

  /** Navigates to the project with this slug; false when there is none. */
  private open(slug: string): boolean {
    const key = slug.trim().toLowerCase();
    if (!key) return false;
    const p = this.store.projects().find((x) => (x.slug ?? '').toLowerCase() === key);
    if (!p) return false;
    // The detail page takes this URL's place, so back returns to wherever
    // the link was clicked.
    void this.router.navigate(['/projects', p.id], { replaceUrl: true });
    return true;
  }
}
