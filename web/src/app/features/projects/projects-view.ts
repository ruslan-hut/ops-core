import { DsSegOption } from '../../../ui/primitives/seg.component';

/** The two views of the Projects section: the projects, and their materials. */
export type ProjectsView = 'projects' | 'materials';

/** Where each view lives. */
export const PROJECTS_VIEW_PATH: Record<ProjectsView, string> = {
  projects: '/projects',
  materials: '/projects/materials',
};

/** The header switch between the two, labelled through `tr`. */
export function projectsViewOptions(tr: (key: string) => string): DsSegOption<ProjectsView>[] {
  return [
    { value: 'projects', label: tr('projects.views.projects'), icon: 'workspaces' },
    { value: 'materials', label: tr('projects.views.materials'), icon: 'description' },
  ];
}
