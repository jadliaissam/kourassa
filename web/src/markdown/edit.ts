// The Markdown editor's toolbar edits (M2-T01): pure, so they are tested on their own.

export type EditKind = 'bold' | 'list' | 'link' | 'code'

/**
 * The toolbar's edit of value on the selection [start, end): the new value
 * and the selection to restore. Bold and code wrap the selection (a
 * multi-line one becomes a fenced block); list prefixes each selected line;
 * link wraps the selection as the link text with a URL to fill in.
 */
export function applyEdit(value: string, start: number, end: number, kind: EditKind): { value: string; start: number; end: number } {
  const sel = value.slice(start, end)
  const before = value.slice(0, start)
  const after = value.slice(end)
  const wrap = (open: string, close: string, fallback: string) => {
    const text = sel || fallback
    return { value: before + open + text + close + after, start: start + open.length, end: start + open.length + text.length }
  }
  switch (kind) {
    case 'bold':
      return wrap('**', '**', 'texte')
    case 'code':
      return sel.includes('\n') ? wrap('```\n', '\n```', '') : wrap('`', '`', 'code')
    case 'link': {
      const text = sel || 'lien'
      const url = 'https://'
      const next = `${before}[${text}](${url})${after}`
      const at = start + text.length + 3
      return { value: next, start: at, end: at + url.length }
    }
    case 'list': {
      const lineStart = before.lastIndexOf('\n') + 1
      const block = value.slice(lineStart, end)
      const listed = block
        .split('\n')
        .map((l) => (l.startsWith('- ') ? l : `- ${l}`))
        .join('\n')
      return { value: value.slice(0, lineStart) + listed + after, start: lineStart, end: lineStart + listed.length }
    }
  }
}
