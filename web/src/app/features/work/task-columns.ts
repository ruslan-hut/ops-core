import { computed, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { PeopleStore } from '../../state/people.store';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';

export interface TaskColumns {
  /** The project's name, '' outside one or while it is not loaded. */
  project(t: TaskSummary): string;
  /** The other side of the task: who gave me mine, who does the rest. */
  who(t: TaskSummary): string;
  nameOf(email: string | undefined): string;
}

/** What a personal task list shows of a task where it has the width for more
 *  than the title. Loads the names it needs. Call from a field initializer. */
export function taskColumns(): TaskColumns {
  const people = inject(PeopleStore);
  const projects = inject(ProjectsStore);
  const session = inject(SessionStore);
  const translate = inject(TranslateService);

  people.ensureLoaded().subscribe({ error: () => { /* rows fall back to the email */ } });
  if (projects.projects().length === 0) {
    projects.load().subscribe({ error: () => { /* the column stays empty */ } });
  }

  const names = computed(() => new Map(people.people().map((p) => [p.email.toLowerCase(), p.name])));
  const nameOf = (email: string | undefined) => (email ? names().get(email.toLowerCase()) || email : '');
  return {
    nameOf,
    project: (t) => (t.linkedProjectId ? projects.byId(t.linkedProjectId)?.name ?? '' : ''),
    who: (t) => {
      const me = (session.user()?.email ?? '').toLowerCase();
      const doers = (t.responsible ?? []).filter((p) => p.email.toLowerCase() !== me).map((p) => nameOf(p.email));
      const mine = doers.length < (t.responsible ?? []).length;
      if (!mine && doers.length) return translate.instant('myTasks.doneBy', { names: doers.join(', ') });
      return t.createdBy && t.createdBy.toLowerCase() !== me
        ? translate.instant('myTasks.from', { name: nameOf(t.createdBy) }) : '';
    },
  };
}
