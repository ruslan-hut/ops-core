import { inject } from '@angular/core';
import { CanDeactivateFn, Router, Routes, UrlMatchResult, UrlSegment } from '@angular/router';
import { taskPaneRoute } from './features/work/task-pane';
import { lastWorkView } from './features/work/work.view';
import { lastLibraryView } from './features/library/library.view';
import { authGuard, changePasswordGuard, chiefOrAdminGuard, graphEditorGuard, matrixEditorGuard, paymentRequestsGuard, sectionGuard, systemAdminGuard, teamGuard } from './core/auth.guard';

const leaveForm: CanDeactivateFn<{ canLeave(): boolean | Promise<boolean> }> = (form, _route, _current, next) =>
  next.url.split('?')[0] === '/login' || form.canLeave();

/** The map and the overview stay mounted under their panels: only another
 *  project, or another screen, drops what is typed in the open project's plan.
 *  `param` names the open project. */
const leaveProject = (param: string): typeof leaveForm => (map, route, current, next) => {
  const same = current.url.split('?')[0] === next.url.split('?')[0]
    && route.queryParamMap.get(param) === next.root.queryParamMap.get(param);
  return same || leaveForm(map, route, current, next);
};

export const routes: Routes = [
  {
    path: 'login',
    loadComponent: () => import('./features/login/login.component').then((m) => m.LoginComponent)
  },
  {
    path: 'forgot-password',
    loadComponent: () =>
      import('./features/forgot-password/forgot-password.component').then((m) => m.ForgotPasswordComponent)
  },
  {
    path: 'reset-password',
    loadComponent: () =>
      import('./features/reset-password/reset-password.component').then((m) => m.ResetPasswordComponent)
  },
  {
    path: 'change-password',
    canActivate: [changePasswordGuard],
    loadComponent: () =>
      import('./features/change-password/change-password.component').then((m) => m.ChangePasswordComponent)
  },
  // The Marketing section stands OUTSIDE the shell: it is the documented
  // design exception (Z2) and wears the MVP pult's own chrome — no rail, no
  // top bar — so the people who used the pult recognise it. Same app, same
  // session, same guards; only the frame is its own, and its header carries
  // the way back. It sits before the shell route so the empty-path shell
  // does not have to backtrack out of its children to find it.
  // The section guard asks the server who may open it: the rule is the
  // admin's and changes without a new sign-in.
  {
    path: 'influence',
    canActivate: [authGuard, sectionGuard('influence')],
    loadComponent: () =>
      import('./features/influence/influence.component').then((m) => m.InfluenceComponent),
    children: [
      // The pult opens on «План / факт», so the section does too.
      { path: '', pathMatch: 'full', redirectTo: 'ads' },
      {
        path: 'products',
        loadComponent: () =>
          import('./features/influence/products.component').then((m) => m.InfluenceProductsComponent)
      },
      {
        path: 'bloggers',
        loadComponent: () =>
          import('./features/influence/bloggers.component').then((m) => m.InfluenceBloggersComponent)
      },
      {
        path: 'bloggers/:id',
        loadComponent: () =>
          import('./features/influence/blogger-edit.component').then((m) => m.InfluenceBloggerEditComponent)
      },
      {
        path: 'countries',
        loadComponent: () =>
          import('./features/influence/countries.component').then((m) => m.InfluenceCountriesComponent)
      },
      {
        path: 'ads',
        loadComponent: () =>
          import('./features/influence/ads.component').then((m) => m.InfluenceAdsComponent)
      },
      {
        path: 'requests',
        loadComponent: () =>
          import('./features/influence/requests.component').then((m) => m.InfluenceRequestsComponent)
      },
      {
        path: 'requests/:id',
        loadComponent: () =>
          import('./features/influence/request-edit.component').then((m) => m.InfluenceRequestEditComponent)
      },
      {
        path: 'transfer',
        loadComponent: () =>
          import('./features/influence/transfer.component').then((m) => m.InfluenceTransferComponent)
      },
      // Views the pult has and we do not, yet. The tab row is copied from the
      // pult exactly, so these have to answer: a stub names what belongs here
      // and which task brings it. Appearance first, content after — the
      // decision on record (Tb6501c61). The marks are \u{...} escapes, not
      // the characters: the CI emoji guard exempts features/influence, and
      // this file is not in it.
      {
        path: 'content',
        loadComponent: () =>
          import('./features/influence/content/content.component').then((m) => m.ContentComponent)
      },
      {
        path: 'competitors',
        data: { icon: 'target', label: 'influence.views.competitors' },
        loadComponent: () =>
          import('./features/influence/stub.component').then((m) => m.InfluenceStubComponent)
      },
      {
        path: 'kb',
        data: { mark: '\u{1F4D6}', label: 'influence.views.kb' },
        loadComponent: () =>
          import('./features/influence/stub.component').then((m) => m.InfluenceStubComponent)
      },
      {
        path: 'mtasks',
        data: { mark: '\u{1F7E9}', label: 'influence.views.mtasks', task: 'T380c4060' },
        loadComponent: () =>
          import('./features/influence/stub.component').then((m) => m.InfluenceStubComponent)
      },
      {
        path: 'tasks',
        data: { mark: '\u{1F7E7}', label: 'influence.views.tasks', task: 'T8f1b63fd' },
        loadComponent: () =>
          import('./features/influence/stub.component').then((m) => m.InfluenceStubComponent)
      },
      {
        path: 'rules',
        loadComponent: () =>
          import('./features/influence/rules.component').then((m) => m.InfluenceRulesComponent)
      },
    ]
  },
  {
    path: '',
    canActivate: [authGuard],
    loadComponent: () => import('./features/shell/shell.component').then((m) => m.ShellComponent),
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'today' },
      {
        path: 'today',
        ...taskPaneRoute,
        loadComponent: () =>
          import('./features/today/today.component').then((m) => m.TodayComponent)
      },
      // Triage became the Today screen's team lens. The old address is kept
      // for bookmarks and lands straight on that lens rather than dropping a
      // chief on their personal buckets — a redirect function, because a
      // plain string redirect cannot add a query param.
      {
        path: 'triage',
        pathMatch: 'full',
        redirectTo: () => inject(Router).parseUrl('/today?lens=team'),
      },
      {
        path: 'dashboard',
        canActivate: [teamGuard],
        loadComponent: () =>
          import('./features/dashboard/dashboard.component').then((m) => m.DashboardComponent)
      },
      {
        path: 'me',
        loadComponent: () =>
          import('./features/me/me.component').then((m) => m.MeComponent)
      },
      {
        path: 'notifications',
        ...taskPaneRoute,
        loadComponent: () =>
          import('./features/notifications/notifications.component').then((m) => m.NotificationsPageComponent)
      },
      // Work — one screen, four views. Each view stays behind its own
      // loadComponent so the merge costs no lazy-loading: opening the board
      // does not pull in the timeline's rendering code.
      {
        path: 'work',
        ...taskPaneRoute,
        loadComponent: () =>
          import('./features/work/work.component').then((m) => m.WorkComponent),
        children: [
          // The view last used, so leaving Work and coming back does not reset it.
          { path: '', pathMatch: 'full', redirectTo: () => lastWorkView() },
          {
            path: 'board',
            loadComponent: () =>
              import('./features/kanban/kanban.component').then((m) => m.KanbanComponent)
          },
          {
            path: 'list',
            loadComponent: () =>
              import('./features/tasks-table/tasks-table.component').then((m) => m.TasksTableComponent)
          },
          {
            path: 'calendar',
            loadComponent: () =>
              import('./features/calendar/calendar.component').then((m) => m.CalendarComponent)
          },
          {
            path: 'timeline',
            loadComponent: () =>
              import('./features/gantt/gantt.component').then((m) => m.GanttComponent)
          },
        ]
      },

      // The four paths these views used to live at. Kept as redirects rather
      // than retired: they are in people's bookmarks, in Telegram messages the
      // bot has already sent, and in every notification row written before
      // this change. Angular carries the query string across a redirect, so a
      // `/kanban?open=<id>` deep link still opens that task.
      { path: 'kanban', pathMatch: 'full', redirectTo: 'work/board' },
      { path: 'tasks-table', pathMatch: 'full', redirectTo: 'work/list' },
      { path: 'calendar', pathMatch: 'full', redirectTo: 'work/calendar' },
      { path: 'gantt', pathMatch: 'full', redirectTo: 'work/timeline' },
      {
        path: 'my-tasks',
        ...taskPaneRoute,
        loadComponent: () =>
          import('./features/my-tasks/my-tasks.component').then((m) => m.MyTasksComponent)
      },
      {
        path: 'tasks/new',
        canDeactivate: [leaveForm],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/tasks/task-new.component').then((m) => m.TaskNewComponent)
      },
      {
        path: 'projects',
        canDeactivate: [leaveForm],
        loadComponent: () =>
          import('./features/projects/projects.component').then((m) => m.ProjectsComponent)
      },
      // Static segments ahead of projects/:id, which would take them for an id.
      {
        path: 'projects/map',
        ...taskPaneRoute,
        canDeactivate: [...taskPaneRoute.canDeactivate, leaveProject('project')],
        loadComponent: () => import('./features/projects/project-map').then((m) => m.ProjectMapComponent)
      },
      {
        path: 'projects/overview',
        ...taskPaneRoute,
        // `project` filters the tasks here (OVERVIEW_PROJECT_PARAM).
        canDeactivate: [...taskPaneRoute.canDeactivate, leaveProject('card')],
        loadComponent: () => import('./features/projects/project-overview').then((m) => m.ProjectOverviewComponent)
      },
      {
        path: 'projects/materials',
        loadComponent: () =>
          import('./features/projects/materials.component').then((m) => m.MaterialsComponent)
      },
      {
        path: 'projects/materials/new',
        runGuardsAndResolvers: 'paramsOrQueryParamsChange',
        canDeactivate: [leaveForm],
        data: { recordKey: 'project', hideFab: true },
        loadComponent: () =>
          import('./features/projects/material-edit.component').then((m) => m.MaterialEditComponent)
      },
      {
        path: 'projects/materials/:id/edit',
        canDeactivate: [leaveForm],
        data: { recordKey: 'id', hideFab: true },
        loadComponent: () =>
          import('./features/projects/material-edit.component').then((m) => m.MaterialEditComponent)
      },
      {
        path: 'projects/:id',
        canDeactivate: [leaveForm],
        data: { recordKey: 'id' },
        loadComponent: () =>
          import('./features/projects/project-detail.component').then((m) => m.ProjectDetailComponent)
      },
      // Library — task specs written once and reused. Templates and routines
      // are the same spec differing only in when it fires, so they are two
      // views of one screen; each keeps its own loadComponent. Open to every
      // user — the server gates edit/delete to the spec's author.
      {
        path: 'library',
        loadComponent: () =>
          import('./features/library/library.component').then((m) => m.LibraryComponent),
        children: [
          { path: '', pathMatch: 'full', redirectTo: () => lastLibraryView() },
          {
            path: 'templates',
            loadComponent: () =>
              import('./features/templates/templates.component').then((m) => m.TemplatesComponent)
          },
          {
            path: 'recurring',
            loadComponent: () =>
              import('./features/recurring/recurring.component').then((m) => m.RecurringComponent)
          },
        ]
      },

      // Pre-merge paths, kept for bookmarks and already-sent links.
      { path: 'templates', pathMatch: 'full', redirectTo: 'library/templates' },
      { path: 'recurring', pathMatch: 'full', redirectTo: 'library/recurring' },
      {
        path: 'playbooks',
        canActivate: [chiefOrAdminGuard],
        loadComponent: () =>
          import('./features/playbooks/playbooks.component').then((m) => m.PlaybooksComponent)
      },
      {
        path: 'playbooks/new',
        canActivate: [chiefOrAdminGuard],
        canDeactivate: [(page: import('./features/playbooks/playbook-form.component').PlaybookFormComponent) => page.canLeave()],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/playbooks/playbook-form.component').then((m) => m.PlaybookFormComponent)
      },
      {
        path: 'playbooks/:id/edit',
        canActivate: [chiefOrAdminGuard],
        canDeactivate: [(page: import('./features/playbooks/playbook-form.component').PlaybookFormComponent) => page.canLeave()],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/playbooks/playbook-form.component').then((m) => m.PlaybookFormComponent)
      },
      {
        // Short task link: /task/Tc32d41b2 (id or its start) → the task panel.
        path: 'task/:ref',
        loadComponent: () =>
          import('./features/task-ref/task-ref.component').then((m) => m.TaskRefComponent)
      },
      // The two short links s.example.com is for: /t/<task ref> and /p/<project
      // slug>. /t/ is the same screen under a shorter path; /p/ resolves the
      // slug to the project's id.
      { path: 't/:ref', pathMatch: 'full', redirectTo: 'task/:ref' },
      {
        path: 'p/:slug',
        loadComponent: () =>
          import('./features/projects/project-ref.component').then((m) => m.ProjectRefComponent)
      },
      {
        path: 'runs/:id',
        loadComponent: () =>
          import('./features/playbooks/run-detail.component').then((m) => m.RunDetailComponent)
      },
      {
        path: 'bp',
        canDeactivate: [(page: import('./features/bp/bp.component').BpComponent) => page.canLeave()],
        canActivate: [chiefOrAdminGuard],
        loadComponent: () =>
          import('./features/bp/bp.component').then((m) => m.BpComponent)
      },
      {
        // Readable by everyone — the server opens every read this page makes;
        // edits stay behind canEdit() here and RequireMatrixEditor there.
        path: 'responsibility',
        loadComponent: () =>
          import('./features/responsibility/responsibility.component').then((m) => m.ResponsibilityComponent)
      },
      {
        path: 'responsibility/import',
        canActivate: [matrixEditorGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/responsibility/resp-import.component').then((m) => m.RespImportComponent)
      },
      // The knowledge graph. /graph/import must precede the explorer, whose
      // one route covers /graph and /graph/:key (graphMatcher).
      {
        path: 'graph/import',
        canDeactivate: [leaveForm],
        canActivate: [sectionGuard('knowledge_graph'), graphEditorGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/graph/graph-import.component').then((m) => m.GraphImportComponent)
      },
      {
        matcher: graphMatcher,
        canDeactivate: [leaveForm],
        canActivate: [sectionGuard('knowledge_graph')],
        loadComponent: () =>
          import('./features/graph/graph.component').then((m) => m.GraphComponent)
      },
      {
        path: 'wiki',
        loadComponent: () =>
          import('./features/wiki/wiki.component').then((m) => m.WikiComponent)
      },
      // Static-segment routes must precede the :slug catch — /wiki/import
      // and /wiki/doc/:id would otherwise be swallowed by the handbook
      // reader.
      {
        path: 'wiki/import',
        canDeactivate: [(page: import('./features/wiki/doc-import.component').DocImportComponent) => page.canLeave()],
        canActivate: [chiefOrAdminGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/wiki/doc-import.component').then((m) => m.DocImportComponent)
      },
      // A wiki document written in Markdown: new into a section (?rubric=),
      // or its author's edit. The server decides who may; the editor offers
      // only the caller's own sections.
      {
        path: 'wiki/new',
        runGuardsAndResolvers: 'paramsOrQueryParamsChange',
        canDeactivate: [leaveForm],
        data: { recordKey: 'rubric', wiki: true, hideFab: true },
        loadComponent: () =>
          import('./features/projects/material-edit.component').then((m) => m.MaterialEditComponent)
      },
      {
        path: 'wiki/doc/:id/write',
        canDeactivate: [leaveForm],
        data: { recordKey: 'id', wiki: true, hideFab: true },
        loadComponent: () =>
          import('./features/projects/material-edit.component').then((m) => m.MaterialEditComponent)
      },
      {
        path: 'wiki/doc/:id/edit',
        canDeactivate: [(page: import('./features/wiki/doc-edit.component').DocEditComponent) => page.canLeave()],
        canActivate: [chiefOrAdminGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/wiki/doc-edit.component').then((m) => m.DocEditComponent)
      },
      {
        path: 'wiki/doc/:id',
        loadComponent: () =>
          import('./features/wiki/document-view.component').then((m) => m.DocumentViewComponent)
      },
      {
        path: 'wiki/:slug',
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/wiki/wiki-doc.component').then((m) => m.WikiDocComponent)
      },
      // The review screen: review reports from the 1C configuration repo, for the review
      // section's people only (the admin's rule, asked of the server).
      {
        path: 'review',
        canActivate: [sectionGuard('review')],
        loadComponent: () =>
          import('./features/review/review-list.component').then((m) => m.ReviewListComponent)
      },
      {
        path: 'review/:id',
        canActivate: [sectionGuard('review')],
        loadComponent: () =>
          import('./features/review/review-view.component').then((m) => m.ReviewViewComponent)
      },
      // «Аудит 1С»: the 1C audit agent's queue, reports and checks, and the
      // owner's decisions — for the onec_audit section's people only.
      {
        path: 'onec-audit',
        canActivate: [sectionGuard('onec_audit')],
        loadComponent: () =>
          import('./features/onec-audit/audit-list.component').then((m) => m.AuditListComponent)
      },
      {
        path: 'onec-audit/:id',
        canActivate: [sectionGuard('onec_audit')],
        loadComponent: () =>
          import('./features/onec-audit/audit-object.component').then((m) => m.AuditObjectComponent)
      },
      // The security section: the office PCs' cleanup runs — admins and
      // whom the security section's rule names.
      {
        path: 'security',
        canActivate: [sectionGuard('security')],
        loadComponent: () =>
          import('./features/security/workstations.component').then((m) => m.WorkstationsComponent)
      },
      {
        path: 'security/workstations/:computer',
        data: { hideFab: true },
        canActivate: [sectionGuard('security')],
        loadComponent: () =>
          import('./features/security/workstation.component').then((m) => m.WorkstationComponent)
      },
      {
        path: 'payment-requests',
        canActivate: [paymentRequestsGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/payment-requests/payment-requests.component').then((m) => m.PaymentRequestsComponent)
      },
      {
        path: 'payment-requests/new',
        canActivate: [paymentRequestsGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/payment-requests/payment-request-form.component').then((m) => m.PaymentRequestFormComponent)
      },
      {
        path: 'payment-requests/drafts/:id',
        canActivate: [paymentRequestsGuard],
        data: { hideFab: true },
        loadComponent: () =>
          import('./features/payment-requests/payment-request-form.component').then((m) => m.PaymentRequestFormComponent)
      },
      {
        path: 'payment-requests/:ref',
        data: { hideFab: true },
        canActivate: [paymentRequestsGuard],
        loadComponent: () =>
          import('./features/payment-requests/payment-request-detail.component').then((m) => m.PaymentRequestDetailComponent)
      },
      {
        path: 'team',
        canActivate: [teamGuard],
        loadComponent: () =>
          import('./features/team/team.component').then((m) => m.TeamComponent)
      },
      {
        path: 'analytics',
        canActivate: [teamGuard],
        loadComponent: () =>
          import('./features/analytics/analytics.component').then((m) => m.AnalyticsComponent)
      },
      {
        path: 'people/:email',
        canActivate: [teamGuard],
        loadComponent: () =>
          import('./features/people/person-detail.component').then((m) => m.PersonDetailComponent)
      },
      // Administration: one host owning the sub-menu, each page its own
      // lazily-loaded child. Admins only — the host's guard covers every page.
      {
        path: 'admin',
        canActivate: [systemAdminGuard],
        loadComponent: () =>
          import('./features/admin/admin.component').then((m) => m.AdminComponent),
        children: [
          { path: '', pathMatch: 'full', redirectTo: 'status' },
          {
            path: 'status',
            loadComponent: () =>
              import('./features/admin/overview.component').then((m) => m.AdminOverviewComponent)
          },
          {
            path: 'users',
            loadComponent: () =>
              import('./features/users/users.component').then((m) => m.UsersComponent)
          },
          {
            path: 'users/new',
            canDeactivate: [leaveForm],
            data: { hideFab: true },
            loadComponent: () =>
              import('./features/users/user-detail.component').then((m) => m.UserDetailComponent)
          },
          {
            path: 'users/:id',
            canDeactivate: [leaveForm],
            data: { recordKey: 'id', hideFab: true },
            loadComponent: () =>
              import('./features/users/user-detail.component').then((m) => m.UserDetailComponent)
          },
          {
            // Access to services that sign in through OpsCore (OpenID Connect).
            path: 'services',
            loadComponent: () =>
              import('./features/admin/services.component').then((m) => m.ServicesComponent)
          },
          {
            path: 'services/new',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/service-detail.component').then((m) => m.ServiceDetailComponent)
          },
          {
            path: 'services/:id',
            canDeactivate: [leaveForm],
            data: { recordKey: 'id' },
            loadComponent: () =>
              import('./features/admin/service-detail.component').then((m) => m.ServiceDetailComponent)
          },
          {
            // Who may open what: each section's rule, and everyone's access.
            path: 'access',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/access.component').then((m) => m.AccessComponent)
          },
          { path: 'integrations', pathMatch: 'full', redirectTo: 'integrations/onec' },
          {
            path: 'integrations/onec',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/onec.component').then((m) => m.OnecComponent)
          },
          {
            path: 'integrations/telegram',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/telegram.component').then((m) => m.TelegramComponent)
          },
          {
            path: 'integrations/mail',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/mail.component').then((m) => m.MailComponent)
          },
          {
            path: 'integrations/mcp',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/mcp.component').then((m) => m.McpComponent)
          },
          {
            // The office PCs' cleanup reports: endpoint and key.
            path: 'integrations/workstations',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/workstations.component').then((m) => m.WorkstationsAdminComponent)
          },
          {
            // The 1C audit agent's run wrapper: endpoint, key, account.
            path: 'integrations/onec-audit',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/onec-audit-runner.component').then((m) => m.OnecAuditRunnerComponent)
          },
          {
            // Who receives the notices 1C raises (stock back, stock low).
            path: 'integrations/notices',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/notices.component').then((m) => m.NoticesComponent)
          },
          {
            path: 'ai',
            canDeactivate: [leaveForm],
            loadComponent: () =>
              import('./features/admin/ai-settings.component').then((m) => m.AiSettingsComponent)
          },
          {
            path: 'journal',
            loadComponent: () =>
              import('./features/admin/journal.component').then((m) => m.JournalComponent)
          },
          {
            // Who read the closed documents (G107).
            path: 'document-reads',
            loadComponent: () =>
              import('./features/admin/document-reads.component').then((m) => m.DocumentReadsComponent)
          },
          {
            path: 'logs',
            loadComponent: () =>
              import('./features/admin/logs.component').then((m) => m.LogsComponent)
          },
        ]
      },
      // The pre-console paths, kept for bookmarks and sent links.
      { path: 'users', pathMatch: 'full', redirectTo: 'admin/users' },
      { path: 'users/new', pathMatch: 'full', redirectTo: 'admin/users/new' },
      { path: 'users/:id', pathMatch: 'full', redirectTo: 'admin/users/:id' },
      { path: 'sections', pathMatch: 'full', redirectTo: 'admin/access' },
      { path: 'integrations', pathMatch: 'full', redirectTo: 'admin/integrations' },
      { path: 'ai', pathMatch: 'full', redirectTo: 'admin/ai' },
      { path: 'logs', pathMatch: 'full', redirectTo: 'admin/logs' },
      {
        // The bot-guide's web dialog and the test-suite run — in testing:
        // admins and the people the knowledge_graph section names.
        path: 'guide',
        canActivate: [sectionGuard('knowledge_graph')],
        loadComponent: () =>
          import('./features/guide/guide.component').then((m) => m.GuideComponent)
      },
    ]
  },
  { path: '**', redirectTo: '' }
];

/**
 * /graph (the map) and /graph/:key (a node in focus) as one route: Angular
 * reuses a component only within one route config, so this keeps the
 * explorer — and the map's zoom underneath the focus — mounted while the
 * reader moves between nodes and back.
 */
export function graphMatcher(segments: UrlSegment[]): UrlMatchResult | null {
  if (segments.length === 0 || segments.length > 2 || segments[0].path !== 'graph') return null;
  return { consumed: segments, posParams: segments.length === 2 ? { key: segments[1] } : {} };
}
