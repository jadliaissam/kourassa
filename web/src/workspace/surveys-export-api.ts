// A survey's export studio, the professor's side (SV-T06; server: SV-T05s,
// docs/specs/surveys.md §2 "Export" and §9): the configuration, the preview,
// the recipes and the file download. The file is a POST (the configuration is
// the body), so it is fetched as a blob and saved from an object URL.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { ApiError, NETWORK_ERROR, api } from '../api/client'
import type { MessageKey } from '../i18n/messages'

/** A dictionary key built from a server value (op names, options). */
export const msg = (key: string) => key as MessageKey

export const EXPORT_TYPES = ['text', 'integer', 'decimal', 'date', 'boolean'] as const
export type ExportType = (typeof EXPORT_TYPES)[number]

/** The server's bounds (§9). */
export const MAX_PIPELINE = 20
export const MAX_ROW_OPS = 10
export const MAX_CONDITIONS = 20
export const MAX_SORT_KEYS = 5
export const MAX_RULES = 50
export const MAX_PAIRS = 1000
export const MAX_TOKENS = 20
export const MAX_NAME = 100
export const MAX_RECIPE_NAME = 100
export const MAX_PAD = 1000

export interface MissingRule {
  empty?: 'spaces' | 'exact'
  tokens?: string[]
  action?: string
  value?: string
  order_by?: string
  flag?: boolean
}

export interface OneHot {
  prefix?: string
  separator?: string
  drop_first?: boolean
  min_count?: number
  other_label?: string
  missing_column?: boolean
}

export interface Pair {
  from: string
  to: string
}

export interface ReplaceRule {
  from: string
  to: string
  regex?: boolean
  ignore_case?: boolean
  first?: boolean
}

/** One pipeline step: `op` and the fields that op uses. */
export interface Op {
  op: string
  length?: number
  char?: string
  side?: string
  pattern?: string
  group?: number
  rules?: ReplaceRule[]
  pairs?: Pair[]
  ignore_case?: boolean
  default?: string
  value?: string
  decimals?: number
  min?: number
  max?: number
  method?: string
  multiply?: number
  add?: number
  edges?: number[]
  bins?: number
  labels?: string[]
  decimal?: string
  min_count?: number
  label?: string
  format?: string
  part?: string
  column?: string
  date?: string
  unit?: string
  true?: string
  false?: string
  mode?: string
}

export interface ColumnConfig {
  source: string
  include?: boolean
  name?: string
  type?: ExportType
  date_format?: string
  zone?: string
  missing?: MissingRule
  pipeline?: Op[]
  onehot?: OneHot
}

export interface RowCondition {
  column: string
  op: string
  value?: string
}

export interface RowOp {
  op: string
  columns?: string[]
  keep?: string
  combine?: string
  conditions?: RowCondition[]
  by?: { column: string; desc?: boolean }[]
  n?: number
}

export type FormatType = 'csv' | 'xlsx' | 'json'

export interface FormatConfig {
  type?: FormatType
  delimiter?: string
  quote?: string
  quote_all?: boolean
  bom?: boolean
  line_ending?: string
  decimal_comma?: boolean
  dictionary?: boolean
  log?: boolean
  lines?: boolean
}

export interface ExportConfig {
  layout?: 'wide' | 'long'
  multi?: 'joined' | 'expanded'
  separator?: string
  columns?: ColumnConfig[]
  rows?: RowOp[]
  format: FormatConfig
}

export interface AvailableColumn {
  id: string
  label: string
  kind: string
  question?: string
  identity?: boolean
  default: boolean
}

export interface PreviewColumn {
  name: string
  source: string
  type: string
}

export interface DictionaryEntry {
  name: string
  source: string
  label: string
  type: string
  steps: string[] | null
}

export interface LogEntry {
  column: string
  step: string
  count: number
}

export interface ExportCounts {
  responses: number
  class: number
  public: number
  anonymous: number
  withheld: number
}

export interface ExportPreview {
  columns: PreviewColumn[]
  rows: (string | number | boolean | null)[][]
  total_rows: number
  dictionary: DictionaryEntry[] | null
  log: LogEntry[] | null
  counts: ExportCounts
  min_anonymous: number
  available: AvailableColumn[]
  config: ExportConfig
}

export interface Recipe {
  id: string
  name: string
  config: ExportConfig
  created_at: string
  updated_at: string
}

export interface CopyableRecipe {
  id: string
  name: string
  survey_id: string
  survey_title: string
  class_id: string
  class_title: string
  updated_at: string
}

/** The results' filter the export takes (the source only, here). */
export type ExportSource = '' | 'class' | 'public'

const base = (classId: string, id: string) => `/app/classes/${encodeURIComponent(classId)}/surveys/${encodeURIComponent(id)}/export`
const withSource = (url: string, source: ExportSource) => (source === '' ? url : `${url}?${new URLSearchParams({ source })}`)

export const recipesKey = (classId: string, id: string) => ['classes', 'survey', classId, id, 'export-recipes'] as const
export const copyableKey = ['surveys', 'export-recipes'] as const

export const recipesQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: recipesKey(classId, id),
    queryFn: async ({ signal }) =>
      (
        await api.get<{ recipes: Recipe[] }>(`${base(classId, id)}/recipes`, {
          signal,
        })
      ).recipes,
  })

export const copyableQuery = () =>
  queryOptions({
    queryKey: copyableKey,
    queryFn: async ({ signal }) => (await api.get<{ recipes: CopyableRecipe[] }>('/app/surveys/export-recipes', { signal })).recipes,
  })

export const previewExport = (classId: string, id: string, config: ExportConfig | null, source: ExportSource, signal?: AbortSignal) =>
  api.post<{ preview: ExportPreview }>(withSource(`${base(classId, id)}/preview`, source), config ? { config } : {}, { signal }).then((r) => r.preview)

export async function saveRecipe(qc: QueryClient, classId: string, id: string, body: { name: string; config: ExportConfig } | { name: string; from: string }, replaceId?: string): Promise<Recipe> {
  const r = replaceId
    ? await api.put<{ recipe: Recipe }>(`${base(classId, id)}/recipes/${encodeURIComponent(replaceId)}`, body)
    : await api.post<{ recipe: Recipe }>(`${base(classId, id)}/recipes`, body)
  await qc.invalidateQueries({ queryKey: recipesKey(classId, id) })
  void qc.invalidateQueries({ queryKey: copyableKey })
  return r.recipe
}

export async function deleteRecipe(qc: QueryClient, classId: string, id: string, recipeId: string) {
  await api.delete(`${base(classId, id)}/recipes/${encodeURIComponent(recipeId)}`)
  await qc.invalidateQueries({ queryKey: recipesKey(classId, id) })
  void qc.invalidateQueries({ queryKey: copyableKey })
}

/** The file name the server gives (Content-Disposition), or a fallback by format. */
export function fileNameOf(header: string | null, format: FormatType, lines: boolean): string {
  const star = header?.match(/filename\*=UTF-8''([^;]+)/i)?.[1]
  if (star) {
    try {
      return decodeURIComponent(star)
    } catch {
      // fall through to the plain form
    }
  }
  const plain = header?.match(/filename="?([^";]+)"?/i)?.[1]
  if (plain) return plain
  return `enquete.${format === 'json' ? (lines ? 'jsonl' : 'json') : format}`
}

/** Asks for the file and saves it; rejects with the ApiError the server answered. */
export async function downloadExport(classId: string, id: string, config: ExportConfig, source: ExportSource): Promise<string> {
  let res: Response
  try {
    res = await fetch(withSource(base(classId, id), source), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: '*/*' },
      body: JSON.stringify({ config }),
      credentials: 'same-origin',
    })
  } catch (err) {
    throw new ApiError(0, NETWORK_ERROR, err instanceof Error ? err.message : 'network error')
  }
  if (!res.ok) {
    let code = `http_${res.status}`
    let message = res.statusText || code
    try {
      const err = (
        (await res.json()) as {
          error?: { code?: unknown; message?: unknown }
        } | null
      )?.error
      if (typeof err?.code === 'string') code = err.code
      if (typeof err?.message === 'string') message = err.message
    } catch {
      // not JSON
    }
    throw new ApiError(res.status, code, message)
  }
  const name = fileNameOf(res.headers.get('Content-Disposition'), config.format.type ?? 'csv', config.format.lines === true)
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
  return name
}

/** The messages of the codes the export answers (§2 Export). */
export const EXPORT_ERRORS: Partial<Record<string, MessageKey>> = {
  too_many_responses: 'surveys.export.error.tooManyResponses',
  too_many_columns: 'surveys.export.error.tooManyColumns',
  export_too_large: 'surveys.export.error.tooLarge',
  export_timeout: 'surveys.export.error.timeout',
  invalid_recipe: 'surveys.export.error.invalidRecipe',
  duplicate_column_name: 'surveys.export.error.duplicate',
  unknown_column: 'surveys.export.error.unknownColumn',
  identity_on_anonymous: 'surveys.export.error.identity',
  invalid_filter: 'surveys.export.error.filter',
  unknown_group: 'surveys.export.error.filter',
  recipe_name_taken: 'surveys.export.error.nameTaken',
  too_many_recipes: 'surveys.export.error.tooManyRecipes',
  bad_request: 'surveys.export.error.badRequest',
  class_read_only: 'surveys.error.readOnly',
  not_found: 'surveys.export.error.gone',
}

/** Codes whose server message names the failing path (shown after the translated text). */
export const DETAIL_CODES = new Set(['invalid_recipe', 'unknown_column', 'identity_on_anonymous', 'bad_request'])

// ---- The operations ----

export type ParamKind =
  | { k: 'int'; key: keyof Op; min: number; max: number; def: number }
  | { k: 'num'; key: keyof Op; optional?: boolean }
  | { k: 'text'; key: keyof Op; max?: number }
  | { k: 'bool'; key: keyof Op }
  | { k: 'select'; key: keyof Op; options: string[]; def: string }
  | { k: 'numbers'; key: keyof Op }
  | { k: 'strings'; key: keyof Op }
  | { k: 'pairs'; key: keyof Op }
  | { k: 'rules'; key: keyof Op }
  | { k: 'column'; key: keyof Op }

export type OpGroup = 'text' | 'number' | 'category' | 'date' | 'other'

export interface OpSpec {
  op: string
  group: OpGroup
  params: ParamKind[]
  /** Identity columns only. */
  identity?: boolean
  /** The step as first added. */
  init?: Partial<Op>
}

const sel = (key: keyof Op, options: string[]): ParamKind => ({
  k: 'select',
  key,
  options,
  def: options[0]!,
})

export const OP_SPECS: OpSpec[] = [
  { op: 'trim', group: 'text', params: [] },
  { op: 'collapse_whitespace', group: 'text', params: [] },
  { op: 'upper', group: 'text', params: [] },
  { op: 'lower', group: 'text', params: [] },
  { op: 'title', group: 'text', params: [] },
  { op: 'remove_accents', group: 'text', params: [] },
  { op: 'remove_punctuation', group: 'text', params: [] },
  { op: 'remove_digits', group: 'text', params: [] },
  {
    op: 'truncate',
    group: 'text',
    params: [{ k: 'int', key: 'length', min: 1, max: 32767, def: 50 }],
    init: { length: 50 },
  },
  {
    op: 'pad',
    group: 'text',
    params: [{ k: 'int', key: 'length', min: 1, max: MAX_PAD, def: 5 }, { k: 'text', key: 'char', max: 1 }, sel('side', ['left', 'right'])],
    init: { length: 5, char: '0', side: 'left' },
  },
  {
    op: 'regex_extract',
    group: 'text',
    params: [
      { k: 'text', key: 'pattern', max: 200 },
      { k: 'int', key: 'group', min: 0, max: 20, def: 0 },
      { k: 'bool', key: 'ignore_case' },
    ],
    init: { pattern: '', group: 0 },
  },
  {
    op: 'replace',
    group: 'text',
    params: [{ k: 'rules', key: 'rules' }],
    init: { rules: [{ from: '', to: '' }] },
  },
  {
    op: 'lookup',
    group: 'text',
    params: [
      { k: 'pairs', key: 'pairs' },
      { k: 'bool', key: 'ignore_case' },
    ],
    init: { pairs: [{ from: '', to: '' }] },
  },
  {
    op: 'round',
    group: 'number',
    params: [{ k: 'int', key: 'decimals', min: 0, max: 10, def: 0 }],
    init: { decimals: 0 },
  },
  { op: 'floor', group: 'number', params: [] },
  { op: 'ceil', group: 'number', params: [] },
  { op: 'abs', group: 'number', params: [] },
  {
    op: 'clamp',
    group: 'number',
    params: [
      { k: 'num', key: 'min', optional: true },
      { k: 'num', key: 'max', optional: true },
    ],
  },
  {
    op: 'scale',
    group: 'number',
    params: [sel('method', ['minmax', 'zscore'])],
    init: { method: 'minmax' },
  },
  {
    op: 'unit',
    group: 'number',
    params: [
      { k: 'num', key: 'multiply', optional: true },
      { k: 'num', key: 'add', optional: true },
    ],
    init: { multiply: 1, add: 0 },
  },
  {
    op: 'bin',
    group: 'number',
    params: [
      { k: 'numbers', key: 'edges' },
      { k: 'strings', key: 'labels' },
    ],
    init: { edges: [] },
  },
  {
    op: 'to_number',
    group: 'number',
    params: [sel('decimal', ['dot', 'comma'])],
    init: { decimal: 'dot' },
  },
  { op: 'label_encode', group: 'category', params: [] },
  {
    op: 'ordinal',
    group: 'category',
    params: [{ k: 'pairs', key: 'pairs' }],
    init: { pairs: [{ from: '', to: '' }] },
  },
  {
    op: 'map',
    group: 'category',
    params: [{ k: 'pairs', key: 'pairs' }, { k: 'bool', key: 'ignore_case' }, sel('default', ['keep', 'blank', 'value']), { k: 'text', key: 'value' }],
    init: { pairs: [{ from: '', to: '' }], default: 'keep' },
  },
  {
    op: 'group_rare',
    group: 'category',
    params: [
      { k: 'int', key: 'min_count', min: 2, max: 100000, def: 5 },
      { k: 'text', key: 'label' },
    ],
    init: { min_count: 5, label: '' },
  },
  {
    op: 'parse_date',
    group: 'date',
    params: [{ k: 'text', key: 'format', max: 50 }],
    init: { format: 'dd/MM/yyyy' },
  },
  {
    op: 'format_date',
    group: 'date',
    params: [{ k: 'text', key: 'format', max: 50 }],
    init: { format: 'dd/MM/yyyy' },
  },
  {
    op: 'extract',
    group: 'date',
    params: [sel('part', ['year', 'month', 'day', 'weekday', 'hour', 'minute'])],
    init: { part: 'year' },
  },
  {
    op: 'diff',
    group: 'date',
    params: [{ k: 'column', key: 'column' }, { k: 'text', key: 'date', max: 40 }, sel('unit', ['days', 'hours', 'minutes'])],
    init: { unit: 'days' },
  },
  {
    op: 'bool_map',
    group: 'other',
    params: [
      { k: 'text', key: 'true' },
      { k: 'text', key: 'false' },
    ],
    init: { true: 'yes', false: 'no' },
  },
  {
    op: 'anonymize',
    group: 'other',
    params: [sel('mode', ['pseudonym', 'drop'])],
    identity: true,
    init: { mode: 'pseudonym' },
  },
]

export const OP_SPEC = new Map(OP_SPECS.map((s) => [s.op, s]))

export const MISSING_ACTIONS = ['blank', 'placeholder', 'mean', 'median', 'min', 'max', 'mode', 'ffill', 'bfill', 'drop_row'] as const
export const CONDITION_OPS = ['eq', 'ne', 'lt', 'lte', 'gt', 'gte', 'contains', 'not_contains', 'empty', 'not_empty'] as const
export const ROW_OPS = ['dedupe', 'filter', 'sort', 'sample'] as const

/** A pairs textarea's lines ("from,to" or "from;to") as pairs; blank lines and a `from,to` header are skipped. */
export function parsePairs(text: string): Pair[] {
  const out: Pair[] = []
  for (const line of text.split(/\r?\n/)) {
    if (line.trim() === '') continue
    const i = line.search(/[,;]/)
    const from = (i < 0 ? line : line.slice(0, i)).trim()
    const to = i < 0 ? '' : line.slice(i + 1).trim()
    if (out.length === 0 && from.toLowerCase() === 'from' && to.toLowerCase() === 'to') continue
    out.push({ from, to })
  }
  return out
}

/** The configuration as sent: columns in order with their settings, empty parts left out. */
export function cleanConfig(c: ExportConfig): ExportConfig {
  const columns = (c.columns ?? []).map((col): ColumnConfig => {
    const o: ColumnConfig = {
      source: col.source,
      include: col.include !== false,
    }
    if (col.name) o.name = col.name
    if (col.type) {
      o.type = col.type
      if (col.type === 'date') {
        if (col.date_format) o.date_format = col.date_format
        if (col.zone) o.zone = col.zone
      }
    }
    if (col.missing && (col.missing.action || col.missing.flag || col.missing.tokens?.length || col.missing.empty)) o.missing = col.missing
    if (col.pipeline?.length) o.pipeline = col.pipeline
    if (col.onehot) o.onehot = col.onehot
    return o
  })
  const out: ExportConfig = {
    layout: c.layout ?? 'wide',
    multi: c.multi ?? 'joined',
    columns,
    format: c.format,
  }
  if (c.separator) out.separator = c.separator
  if (c.rows?.length) out.rows = c.rows
  return out
}
