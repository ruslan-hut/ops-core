import { Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ProjectsStore } from '../../state/projects.store';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';

/**
 * `/p/:slug` — a project by its slug ("pick"), the short link s.example.com
 * carries. The slug is unique regardless of case, so one match opens
 * /projects/:id in place of this URL; none says so. The list is small
 * and the store usually already holds it, so the lookup is local.
 */
@Component({
  selector: 'op-project-ref',
  imports: [RouterLink, TranslateModule, CardComponent, IconComponent, SkeletonComponent],
  template: `
<div class="pr">
  <header class="pr__head">
    <h1 class="ds-h1">{{ 'projectRef.title' | translate: { slug: slug() } }}</h1>
  </header>

  @if (state() === 'loading') {
    <ds-skeleton height="3rem" />
  } @else {
    <ds-card padding="lg">
      <div class="pr__empty">
        <ds-icon name="search_off" [size]="32" />
        <p>{{ 'projectRef.notFound' | translate }}</p>
        <a routerLink="/projects">{{ 'projectRef.toProjects' | translate }}</a>
      </div>
    </ds-card>
  }
</div>
  `,
  styles: [`
    .pr {
      padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem;
      max-width: 48rem; width: 100%; margin-inline: auto;
    }
    @media (min-width: 768px) { .pr { padding: 2rem; } }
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
  protected readonly state = signal<'loading' | 'none'>('loading');

  ngOnInit(): void {
    this.route.paramMap.pipe(takeUntilDestroyed(this.destroyRef)).subscribe((p) => {
      const slug = p.get('slug') ?? '';
      this.slug.set(slug);
      this.state.set('loading');
      if (this.open(slug)) return;
      this.store.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
        next: () => { if (!this.open(slug)) this.state.set('none'); },
        error: () => this.state.set('none'),
      });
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
