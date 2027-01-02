import { DsSegOption } from '../../../ui/primitives/seg.component';

export type ProjectsView = 'projects' | 'materials' | 'map' | 'overview';

/** Where each view lives. */
export const PROJECTS_VIEW_PATH: Record<ProjectsView, string> = {
  projects: '/projects',
  materials: '/projects/materials',
  map: '/projects/map',
  overview: '/projects/overview',
};

/** The header switch, labelled through `tr`. */
export function projectsViewOptions(tr: (key: string) => string): DsSegOption<ProjectsView>[] {
  return [
    { value: 'projects', label: tr('projects.views.projects'), icon: 'workspaces' },
    { value: 'materials', label: tr('projects.views.materials'), icon: 'description' },
    { value: 'map', label: tr('projects.map.title'), icon: 'timeline' },
    { value: 'overview', label: tr('projects.overview.title'), icon: 'calendar_view_month' },
  ];
}
