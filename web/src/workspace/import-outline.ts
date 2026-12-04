// Import from pasted text (UX6-T07; docs/specs/courses.md "Import from pasted
// text"): the route's client and a TS copy of the server's parser rules
// (backend/internal/courses/import.go). The copy is not run in the screen
// (the server's dry run is the preview): it lets the tests check each LLM
// prompt's worked example against the shared fixtures' rules.
import type { QueryClient } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import { api } from '../api/client'
import { sectionsKey } from './sections-api'

export interface ImportedNode {
  id?: string
  title: string
  line: number
  has_body: boolean
  item_id?: string
  chapters?: ImportedNode[]
}

export interface ImportCounts {
  sections: number
  chapters: number
  items: number
}

export interface ImportOutline {
  sections: ImportedNode[]
  counts: ImportCounts
}

/** Previews (dryRun: nothing written) or appends the text; parentId null: the course level. */
export async function importSections(qc: QueryClient, courseId: string, text: string, parentId: string | null, dryRun: boolean): Promise<ImportOutline> {
  const out = await api.post<ImportOutline>(`/app/courses/${encodeURIComponent(courseId)}/sections/import`, {
    text,
    parent_id: parentId ?? undefined,
    dry_run: dryRun || undefined,
  })
  if (!dryRun) await qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
  return out
}

/** The ids an import created (sections and chapters), in order. */
export function createdIds(out: ImportOutline): string[] {
  return out.sections.flatMap((s) => [s.id, ...(s.chapters ?? []).map((c) => c.id)]).filter((id): id is string => !!id)
}

/** The `line` the server puts in the error body (`error.line`), or null. */
export function errorLine(err: unknown): number | null {
  const line = ((err as { body?: { error?: { line?: unknown } } } | null)?.body?.error?.line) as unknown
  return typeof line === 'number' && line > 0 ? line : null
}

export interface ParsedNode {
  title: string
  line: number
  body: string
  chapters?: ParsedNode[]
}

export class ParseError extends Error {
  readonly code: string
  readonly line: number
  constructor(code: string, line: number) {
    super(code)
    this.code = code
    this.line = line
  }
}

export const MAX_IMPORT_CHARS = 200000
export const MAX_PAGE_CHARS = 100000

const count = (s: string) => [...s].length
// Control characters (Unicode Cc) and format characters (Cf: bidi marks, BOM...).
const CONTROL = /\p{Cc}/u
const FORMAT = /\p{Cf}/u

function heading(line: string): { level: 1 | 2; raw: string } | null {
  if (line.startsWith('###')) return null
  const level = line.startsWith('##') ? 2 : line.startsWith('#') ? 1 : 0
  if (!level) return null
  const raw = line.slice(level)
  if (raw !== '' && raw[0] !== ' ' && raw[0] !== '\t') return null
  return { level, raw }
}

function title(raw: string, line: number): string {
  const t = raw.trim()
  if (t === '' || count(t) > 200 || CONTROL.test(t) || FORMAT.test(t)) throw new ParseError('invalid_title', line)
  return t
}

function body(lines: string[]): string {
  let i = 0
  while (i < lines.length && lines[i]!.trim() === '') i++
  return lines.slice(i).join('\n').replace(/[ \t\n]+$/, '')
}

/** The server's ParseOutline: chapters true is the section level (both `#` and `##` start a chapter). */
export function parseOutline(input: string, chapters: boolean): ParsedNode[] {
  const joined = input.replace(/\r\n|\r/g, '\n')
  const text = joined.charCodeAt(0) === 0xfeff ? joined.slice(1) : joined // a pasted byte-order mark
  if (count(text) > MAX_IMPORT_CHARS) throw new ParseError('too_long', 0)
  const out: ParsedNode[] = []
  let cur = null as ParsedNode | null
  let lines: string[] = []
  const flush = () => {
    if (!cur) return
    const md = body(lines)
    if (count(md) > MAX_PAGE_CHARS || /[\p{Cc}]/u.test(md.replace(/[\n\t]/g, ''))) throw new ParseError('invalid_body', cur.line)
    cur.body = md
    lines = []
  }
  text.split('\n').forEach((line, i) => {
    const n = i + 1
    const h = heading(line)
    if (!h) {
      if (!cur) {
        if (line.trim() !== '') throw new ParseError('invalid_structure', n)
        return
      }
      lines.push(line)
      return
    }
    flush()
    const node: ParsedNode = { title: title(h.raw, n), line: n, body: '' }
    if (chapters) {
      out.push(node)
    } else if (h.level === 1) {
      node.chapters = []
      out.push(node)
    } else {
      const last = out[out.length - 1]
      if (!last) throw new ParseError('invalid_structure', n)
      last.chapters!.push(node)
    }
    cur = node
  })
  flush()
  if (out.length === 0) throw new ParseError('invalid_structure', 1)
  return out
}

// The rows an import just created, highlighted briefly in the outline wherever it is drawn.
const FRESH_MS = 3000
let fresh: ReadonlySet<string> = new Set()
let freshTimer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())

export function markFresh(ids: string[]) {
  clearTimeout(freshTimer)
  fresh = new Set(ids)
  emit()
  freshTimer = setTimeout(() => {
    fresh = new Set()
    emit()
  }, FRESH_MS)
}

/** True for a few seconds after an import created the row. */
export function useIsFresh(id: string): boolean {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => fresh.has(id),
    () => false,
  )
}
