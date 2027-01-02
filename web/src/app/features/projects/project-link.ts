import { ChangeDetectionStrategy, Component, InjectionToken, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';

/** Provided by a screen that opens projects and tasks in a panel over itself, so
 *  that links inside it do not leave the screen. The value is the parameter that
 *  names the open project there; a task's is `open` everywhere. */
export const OPENS_IN_PANEL = new InjectionToken<string>('opens projects and tasks in a panel');

/** A link to a project or a task: to its panel where the screen has one,
 *  otherwise to its page. */
@Component({
  selector: 'op-project-link',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  styles: [`
    a { color: var(--accent-soft-fg); text-decoration: underline; text-underline-offset: .15em; overflow-wrap: anywhere; }
  `],
  template: `
    <a [routerLink]="to().path" [queryParams]="to().query" [queryParamsHandling]="panel ? 'merge' : null"><ng-content /></a>
  `,
})
export class ProjectLink {
  readonly project = input<string>();
  readonly task = input<string>();
  protected readonly panel = inject(OPENS_IN_PANEL, { optional: true });
  protected readonly to = computed(() => {
    const project = this.project();
    const task = this.task();
    if (this.panel) return { path: [], query: task ? { open: task } : { [this.panel]: project, open: null } };
    return task ? { path: ['/work/list'], query: { open: task } } : { path: ['/projects', project], query: null };
  });
}
