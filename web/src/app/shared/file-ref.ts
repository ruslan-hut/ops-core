/**
 * A link to one of a task's attachments inside its description: "File #2",
 * pointing at `/file/<id>`. The task panel opens it — the viewer for a
 * picture, a download otherwise. A relative path, so Angular's sanitiser
 * keeps it at the [innerHTML] binding.
 */
const FILE_REF_PREFIX = '/file/';

export function fileRefPath(fileId: string): string {
  return FILE_REF_PREFIX + encodeURIComponent(fileId);
}

/** The file id of a file link clicked inside rendered HTML, or null. */
export function fileRefTarget(event: Event): string | null {
  const a = (event.target as Element | null)?.closest?.('a');
  const href = a?.getAttribute('href') ?? '';
  return href.startsWith(FILE_REF_PREFIX) ? decodeURIComponent(href.slice(FILE_REF_PREFIX.length)) : null;
}
