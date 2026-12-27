#!/usr/bin/env node
/**
 * Guard: no flex/grid layout declared against a content-projecting host.
 *
 * `<ds-card>` (and `<ds-modal>` / `<ds-section>`) render a wrapper element and
 * project into it. A `display: flex; gap: …` written against the *host* class
 * therefore lays out that single wrapper, and the gap between the children the
 * author meant to space silently resolves to zero.
 *
 * It fails quietly — block flow still stacks the children, so the card looks
 * structurally right and only the rhythm is missing — which is how four
 * components (the routines empty state, the wiki index cards, two document
 * screens) shipped with dead gap declarations at once.
 *
 * The fix is the primitive's own input: `<ds-card stack="md">`. Properties
 * that genuinely apply to the host (height, transform, transition, grid-area)
 * stay on the host class.
 *
 * Exits non-zero and prints every offending site.
 */
import fs from 'node:fs';
import path from 'node:path';
import process from 'node:process';

const ROOT = path.resolve(process.argv[2] ?? 'src');

/** Selectors whose component template wraps `<ng-content>` in an element. */
const HOSTS = ['ds-card', 'ds-modal', 'ds-section'];

/**
 * The same family of quiet failure, one element down: `display: flex` on a
 * `<td>` takes the cell out of the table's own layout. The row no longer
 * sizes it, so the bottom line a table draws per cell is painted around the
 * cell's content instead of across the row — the separators in a column of
 * chips end up at their own heights while the rest of the row keeps the
 * right one. It looks like a border bug and is a display bug.
 *
 * Flex belongs on an element inside the cell, never on the cell.
 */
const CELLS = ['td', 'th'];
const CELL_DISPLAY = /display:\s*(?!table-cell|revert|unset|initial)[a-z-]+/;

/** Properties that only make sense on the wrapper, never on the host. */
const LAYOUT = /display:\s*(inline-)?(flex|grid)\b/;
const GAP = /(^|[\s;])(gap|row-gap|column-gap|align-items|justify-content):/;

function walk(dir, acc = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(p, acc);
    else if (entry.name.endsWith('.ts') && !entry.name.endsWith('.spec.ts')) acc.push(p);
  }
  return acc;
}

const escape = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const findings = [];
const cells = [];

for (const file of walk(ROOT)) {
  const src = fs.readFileSync(file, 'utf8');
  const styles = [...src.matchAll(/styles:\s*\[`([\s\S]*?)`\]/g)].map((m) => m[1]).join('\n');
  if (!styles) continue;

  for (const host of HOSTS) {
    for (const tag of src.matchAll(new RegExp(`<${host}\\b[^>]*class="([^"]+)"`, 'g'))) {
      for (const cls of tag[1].split(/\s+/).filter(Boolean)) {
        if (cls.startsWith('ds-')) continue;
        // The rule for `.cls` as its own selector — not `.cls .child`.
        const rule = styles.match(new RegExp(`(?:^|[,{}\\n])\\s*\\.${escape(cls)}\\s*\\{([^}]*)\\}`, 'm'));
        if (!rule) continue;
        const body = rule[1];
        if (!LAYOUT.test(body) || !GAP.test(body)) continue;
        findings.push({
          file: path.relative(process.cwd(), file).replaceAll('\\', '/'),
          line: src.slice(0, tag.index).split('\n').length,
          host,
          cls,
          body: body.trim().replace(/\s+/g, ' ').slice(0, 100),
        });
      }
    }
  }
}

for (const file of walk(ROOT)) {
  const src = fs.readFileSync(file, 'utf8');
  const styles = [...src.matchAll(/styles:\s*\[`([\s\S]*?)`\]/g)].map((m) => m[1]).join('\n');
  if (!styles) continue;

  for (const cell of CELLS) {
    for (const tag of src.matchAll(new RegExp(`<${cell}\\b[^>]*class="([^"]+)"`, 'g'))) {
      for (const cls of tag[1].split(/\s+/).filter(Boolean)) {
        const rule = styles.match(new RegExp(`(?:^|[,{}\\n])\\s*\\.${escape(cls)}\\s*\\{([^}]*)\\}`, 'm'));
        if (!rule || !CELL_DISPLAY.test(rule[1])) continue;
        cells.push({
          file: path.relative(process.cwd(), file).replaceAll('\\', '/'),
          line: src.slice(0, tag.index).split('\n').length,
          cell,
          cls,
          body: rule[1].trim().replace(/\s+/g, ' ').slice(0, 100),
        });
      }
    }
  }
}

if (cells.length) {
  for (const f of cells) {
    console.error(`${f.file}:${f.line}  <${f.cell} class="${f.cls}"> — display on a table cell takes it out of the row`);
    console.error(`    .${f.cls} { ${f.body} }`);
  }
  console.error(`\n::error::${cells.length} table cell(s) with their own display — put the layout on an element inside the cell`);
  process.exit(1);
}

if (findings.length) {
  for (const f of findings) {
    console.error(`${f.file}:${f.line}  <${f.host} class="${f.cls}"> — layout on the host never reaches the projected children`);
    console.error(`    .${f.cls} { ${f.body} }`);
  }
  console.error(`\n::error::${findings.length} host-layout declaration(s) that resolve to nothing — use the primitive's stack input instead`);
  process.exit(1);
}

console.log('host-layout guard ok');
