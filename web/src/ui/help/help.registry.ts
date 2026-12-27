import { HelpTopic } from './help.model';

/**
 * HELP_TOPICS is the single registry of contextual-help topics. Add a topic
 * here, add its prose to both i18n dictionaries under `help.topics.<id>`, then
 * drop `<ds-help topic="<id>" />` onto the screen. Nothing else to wire.
 *
 * Keep ids stable — they are the public `topic` input and the i18n key root.
 */
export const HELP_TOPICS: Record<string, HelpTopic> = {
  /** Creating a task — the required-on-create discipline + what happens after. */
  'task-create': {
    id: 'task-create',
    icon: 'add_task',
    wikiSlug: 'task-standard',
    steps: [
      { id: 'assign', icon: 'group' },
      { id: 'describe', icon: 'edit_note' },
      { id: 'schedule', icon: 'event' },
      { id: 'create', icon: 'check_circle' },
      { id: 'unpack', icon: 'unfold_more' },
    ],
  },

  /** The quick-create overlay — its fields in order, then who does what. */
  'task-quick-create': {
    id: 'task-quick-create',
    icon: 'add_task',
    wikiSlug: 'ops-guide',
    steps: [
      { id: 'template', icon: 'list_alt' },
      { id: 'title', icon: 'edit_note' },
      { id: 'deadline', icon: 'event' },
      { id: 'assignee', icon: 'person' },
      { id: 'watcher', icon: 'visibility' },
      { id: 'reviewer', icon: 'verified' },
      { id: 'more', icon: 'expand_more' },
      { id: 'create', icon: 'check_circle' },
    ],
  },

  /** The kanban board — reading the columns, scope lens, filters, working a card. */
  'task-board': {
    id: 'task-board',
    icon: 'view_kanban',
    wikiSlug: 'task-stages',
    steps: [
      { id: 'columns', icon: 'view_column' },
      { id: 'scope', icon: 'filter_alt' },
      { id: 'open', icon: 'open_in_new' },
      { id: 'move', icon: 'drag_indicator' },
      { id: 'bulk', icon: 'checklist' },
      { id: 'create', icon: 'add_task' },
    ],
  },

  /** Today — the attention list, the plan, the chief's team lens. */
  today: {
    id: 'today',
    icon: 'today',
    wikiSlug: 'ops-guide',
    steps: [
      { id: 'attention', icon: 'priority_high' },
      { id: 'plan', icon: 'event' },
      { id: 'team', icon: 'groups' },
      { id: 'open', icon: 'open_in_new' },
    ],
  },

  /** My Tasks — the groups, why a row stays put, several at once. */
  'my-tasks': {
    id: 'my-tasks',
    icon: 'checklist',
    wikiSlug: 'task-stages',
    steps: [
      { id: 'decide', icon: 'how_to_reg' },
      { id: 'doing', icon: 'play_circle' },
      { id: 'drafts', icon: 'edit_note' },
      { id: 'watching', icon: 'visibility' },
      { id: 'stay', icon: 'push_pin' },
      { id: 'keys', icon: 'keyboard' },
    ],
  },

  /** Working a task through its lifecycle — unpack, run, finish or cancel. */
  'task-flow': {
    id: 'task-flow',
    icon: 'route',
    wikiSlug: 'task-stages',
    steps: [
      { id: 'understand', icon: 'visibility' },
      { id: 'unpack', icon: 'unfold_more' },
      { id: 'progress', icon: 'check_circle' },
      { id: 'block', icon: 'report' },
      { id: 'finish', icon: 'task_alt' },
      { id: 'cancel', icon: 'cancel' },
    ],
  },
};
