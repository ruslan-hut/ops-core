/** @type {import('tailwindcss').Config} */
module.exports = {
  content: [
    "./src/**/*.{html,ts}"
  ],
  // Dark mode is driven by ThemeService writing data-theme="dark" on <html>.
  darkMode: ['class', '[data-theme="dark"]'],
  theme: {
    extend: {
      fontFamily: {
        // Families are tokens (ui/tokens.css) — never name a face here.
        sans: 'var(--font-sans)',
        display: 'var(--font-display)',
        compact: 'var(--font-compact)',
        'compact-narrow': 'var(--font-compact-narrow)',
        mono: 'var(--font-mono)'
      },
      // Token-backed colour palette. All UI should pull from these names so
      // theme switching works without component changes.
      colors: {
        surface: {
          canvas:  'var(--surface-canvas)',
          raised:  'var(--surface-raised)',
          sunken:  'var(--surface-sunken)',
          lane:    'var(--surface-lane)',
          'raised-hover': 'var(--surface-raised-hover)',
          chrome:  'var(--surface-chrome)',
          'chrome-hover': 'var(--surface-chrome-hover)',
          overlay: 'var(--surface-overlay)'
        },
        border: {
          subtle: 'var(--border-subtle)',
          strong: 'var(--border-strong)'
        },
        text: {
          primary:   'var(--text-primary)',
          secondary: 'var(--text-secondary)',
          muted:     'var(--text-muted)',
          inverse:   'var(--text-inverse)'
        },
        accent: {
          DEFAULT: 'var(--accent)',
          hover:   'var(--accent-hover)',
          soft:    'var(--accent-soft)',
          'soft-fg': 'var(--accent-soft-fg)',
          fg:      'var(--accent-fg)'
        },
        highlight: {
          DEFAULT: 'var(--bg-highlight)',
          fg:      'var(--text-highlight)'
        },
        domain: {
          'overview':      'var(--domain-overview)',
          'overview-soft': 'var(--domain-overview-soft)',
          'work':          'var(--domain-work)',
          'work-soft':     'var(--domain-work-soft)',
          'process':       'var(--domain-process)',
          'process-soft':  'var(--domain-process-soft)',
          'manage':        'var(--domain-manage)',
          'manage-soft':   'var(--domain-manage-soft)',
          'admin':         'var(--domain-admin)',
          'admin-soft':    'var(--domain-admin-soft)'
        },
        // Label palette — a project's / task's colour mark. Components
        // normally reach it through the .ds-mark-* classes (tokens.css),
        // which set --mark; these aliases are here so a utility can name a
        // fixed swatch directly.
        label: {
          'slate':       'var(--label-slate)',
          'slate-soft':  'var(--label-slate-soft)',
          'blue':        'var(--label-blue)',
          'blue-soft':   'var(--label-blue-soft)',
          'teal':        'var(--label-teal)',
          'teal-soft':   'var(--label-teal-soft)',
          'green':       'var(--label-green)',
          'green-soft':  'var(--label-green-soft)',
          'amber':       'var(--label-amber)',
          'amber-soft':  'var(--label-amber-soft)',
          'red':         'var(--label-red)',
          'red-soft':    'var(--label-red-soft)',
          'violet':      'var(--label-violet)',
          'violet-soft': 'var(--label-violet-soft)',
          'pink':        'var(--label-pink)',
          'pink-soft':   'var(--label-pink-soft)'
        },
        status: {
          'backlog-bg':       'var(--status-backlog-bg)',
          'backlog-fg':       'var(--status-backlog-fg)',
          'ready-bg':         'var(--status-ready-bg)',
          'ready-fg':         'var(--status-ready-fg)',
          'in-progress-bg':   'var(--status-in-progress-bg)',
          'in-progress-fg':   'var(--status-in-progress-fg)',
          'blocked-bg':       'var(--status-blocked-bg)',
          'blocked-fg':       'var(--status-blocked-fg)',
          'review-bg':        'var(--status-review-bg)',
          'review-fg':        'var(--status-review-fg)',
          'done-bg':          'var(--status-done-bg)',
          'done-fg':          'var(--status-done-fg)',
          'archived-bg':      'var(--status-archived-bg)',
          'archived-fg':      'var(--status-archived-fg)'
        },
        log: {
          'debug-bg': 'var(--log-debug-bg)',
          'debug-fg': 'var(--log-debug-fg)',
          'info-bg':  'var(--log-info-bg)',
          'info-fg':  'var(--log-info-fg)',
          'warn-bg':  'var(--log-warn-bg)',
          'warn-fg':  'var(--log-warn-fg)',
          'error-bg': 'var(--log-error-bg)',
          'error-fg': 'var(--log-error-fg)'
        },
        review: {
          'bug-bg':     'var(--review-bug-bg)',
          'bug-fg':     'var(--review-bug-fg)',
          'risk-bg':    'var(--review-risk-bg)',
          'risk-fg':    'var(--review-risk-fg)',
          'quality-bg': 'var(--review-quality-bg)',
          'quality-fg': 'var(--review-quality-fg)'
        },
        graph: {
          process:    'var(--graph-node-process)',
          subprocess: 'var(--graph-node-subprocess)',
          task:       'var(--graph-node-task)',
          position:   'var(--graph-node-position)',
          employee:   'var(--graph-node-employee)',
          document:   'var(--graph-node-document)',
          concept:    'var(--graph-node-concept)',
          direction:  'var(--graph-node-direction)',
          defect:     'var(--graph-node-defect)'
        },
        priority: {
          'low-bg':       'var(--priority-low-bg)',
          'low-fg':       'var(--priority-low-fg)',
          'medium-bg':    'var(--priority-medium-bg)',
          'medium-fg':    'var(--priority-medium-fg)',
          'high-bg':      'var(--priority-high-bg)',
          'high-fg':      'var(--priority-high-fg)',
          'critical-bg': 'var(--priority-critical-bg)',
          'critical-fg': 'var(--priority-critical-fg)'
        },
        access: {
          'restricted-bg':     'var(--access-restricted-bg)',
          'restricted-fg':     'var(--access-restricted-fg)',
          'restricted-border': 'var(--access-restricted-border)'
        }
      },
      borderRadius: {
        'ds-sm':   '4px',
        'ds-md':   '8px',
        'ds-lg':   '14px',
        'ds-pill': '999px'
      },
      boxShadow: {
        'ds-1': 'var(--shadow-1)',
        'ds-2': 'var(--shadow-2)',
        'ds-3': 'var(--shadow-3)',
        'ds-4': 'var(--shadow-4)'
      },
      transitionTimingFunction: {
        'ds': 'cubic-bezier(0.2, 0.8, 0.2, 1)'
      },
      transitionDuration: {
        'ds-fast': '120ms',
        'ds-base': '180ms',
        'ds-slow': '320ms'
      }
    }
  },
  plugins: []
};
