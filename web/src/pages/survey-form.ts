// The form builder's pure side (SV-T03; docs/specs/surveys.md §3): the draft
// the builder edits (with local ids for React), its conversion to the body of
// PUT …/form, new questions with their defaults, derived keys, the operators
// of a rule per question type, a rule's evaluation (the preview) and the
// checks the web mirrors (the server stays the authority).
import type { BadgeTone } from '../ui/Badge'
import { wallClock } from '../workspace/attendance-api'
import {
  SURVEY_LABEL_MAX,
  SURVEY_MAX_OPTIONS,
  SURVEY_MAX_PAGES,
  SURVEY_MAX_QUESTIONS,
  type Condition,
  type FormOption,
  type FormPage,
  type FormQuestion,
  type QuestionType,
  type Rule,
  type Settings,
  type Survey,
  type SurveyForm,
  type SurveyInput,
  type SurveyState,
} from '../workspace/surveys-api'

export const STATE_TONE: Record<SurveyState, BadgeTone> = { draft: 'neutral', scheduled: 'accent', open: 'success', ended: 'warning', closed: 'neutral' }

export interface DOption extends FormOption {
  uid: string
}
export interface DQuestion extends Omit<FormQuestion, 'options' | 'rows'> {
  uid: string
  /** A new question's key follows its label until the professor types one. */
  keyAuto: boolean
  options: DOption[]
  rows: DOption[]
}
export interface DPage extends Omit<FormPage, 'questions'> {
  uid: string
  questions: DQuestion[]
}
export interface DForm {
  pages: DPage[]
}

let counter = 0
export const uid = () => `u${++counter}`

const option = (o: FormOption): DOption => ({ ...o, uid: o.id ?? uid() })

export function toDraft(form: SurveyForm | undefined): DForm {
  const pages = form?.pages ?? []
  return {
    pages: pages.map((p) => ({
      ...p,
      uid: p.id ?? uid(),
      logic: p.logic ?? null,
      questions: p.questions.map((q) => ({
        ...q,
        uid: q.id ?? uid(),
        keyAuto: false,
        settings: q.settings ?? {},
        options: (q.options ?? []).map(option),
        rows: (q.rows ?? []).map(option),
        logic: q.logic ?? null,
      })),
    })),
  }
}

const bare = (o: DOption): FormOption => (o.exclusive ? { id: o.id, value: o.value, label: o.label, exclusive: true } : { id: o.id, value: o.value, label: o.label })

/** The body of PUT …/form. */
export function toForm(d: DForm): SurveyForm {
  return {
    pages: d.pages.map((p) => ({
      id: p.id,
      title: p.title,
      description: p.description,
      logic: p.logic,
      questions: p.questions.map((q) => ({
        id: q.id,
        key: q.key,
        type: q.type,
        label: q.label,
        help: q.help,
        placeholder: q.placeholder,
        required: q.required,
        default_value: q.default_value === '' ? null : q.default_value,
        institutional_id: q.institutional_id,
        settings: q.settings,
        options: hasOptions(q.type) ? q.options.map(bare) : [],
        rows: q.type === 'likert' ? q.rows.map(bare) : [],
        logic: q.logic,
      })),
    })),
  }
}

export const CHOICE_TYPES: readonly QuestionType[] = ['single_choice', 'multiple_choice', 'likert', 'ranking']
export const hasOptions = (type: QuestionType) => CHOICE_TYPES.includes(type)
export const TEXT_TYPES: readonly QuestionType[] = ['short_text', 'long_text']

export const allQuestions = (d: DForm): DQuestion[] => d.pages.flatMap((p) => p.questions)

/** A machine name from a label: lowercase letters, digits and underscores, starting with a letter. */
export function deriveKey(label: string, taken: ReadonlySet<string>): string {
  const base =
    label
      .normalize('NFD')
      .replace(/[̀-ͯ]/g, '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^_+|_+$/g, '')
      .slice(0, 56)
      .replace(/^[0-9_]+/, '') || 'question'
  if (!taken.has(base)) return base
  for (let i = 2; ; i++) {
    const k = `${base}_${i}`
    if (!taken.has(k)) return k
  }
}

export const KEY_PATTERN = /^[a-z][a-z0-9_]{0,63}$/

/** The keys in use, except one question's own. */
export const keysExcept = (d: DForm, except?: string): Set<string> => new Set(allQuestions(d).filter((q) => q.uid !== except && q.key !== '').map((q) => q.key))

/** The smallest unused positive integer, as an option's value. */
function nextValue(opts: DOption[]): string {
  const used = new Set(opts.map((o) => o.value))
  for (let i = 1; ; i++) if (!used.has(String(i))) return String(i)
}

export const newOption = (opts: DOption[], label = ''): DOption => ({ uid: uid(), id: null, value: nextValue(opts), label })

export function newQuestion(type: QuestionType, label: string, d: DForm): DQuestion {
  const q: DQuestion = {
    uid: uid(),
    id: null,
    key: '',
    keyAuto: true,
    type,
    label,
    help: '',
    placeholder: '',
    required: false,
    default_value: null,
    institutional_id: false,
    settings: {},
    options: [],
    rows: [],
    logic: null,
  }
  q.key = deriveKey(label, keysExcept(d))
  if (type === 'single_choice' || type === 'multiple_choice' || type === 'ranking') q.options = [1, 2].map((n) => ({ uid: uid(), id: null, value: String(n), label: '' }))
  if (type === 'likert') {
    q.options = [1, 2, 3, 4, 5].map((n) => ({ uid: uid(), id: null, value: String(n), label: '' }))
    q.rows = [{ uid: uid(), id: null, value: '1', label: '' }]
  }
  if (type === 'yes_no' || type === 'statement') q.required = false
  return q
}

export const newPage = (): DPage => ({ uid: uid(), id: null, title: '', description: '', logic: null, questions: [] })

/** The operators a rule offers per question type (§3). */
export const OPS: Record<QuestionType, readonly string[]> = {
  short_text: ['equals', 'not_equals', 'in', 'not_in', 'is_empty', 'is_not_empty'],
  single_choice: ['equals', 'not_equals', 'in', 'not_in', 'is_empty', 'is_not_empty'],
  email: ['equals', 'not_equals', 'is_empty', 'is_not_empty'],
  number: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  rating: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  slider: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  date: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  time: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  datetime: ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'is_empty', 'is_not_empty'],
  multiple_choice: ['contains', 'not_contains', 'is_empty', 'is_not_empty'],
  yes_no: ['equals', 'not_equals', 'is_empty', 'is_not_empty'],
  long_text: ['is_empty', 'is_not_empty'],
  url: ['is_empty', 'is_not_empty'],
  phone: ['is_empty', 'is_not_empty'],
  likert: ['is_empty', 'is_not_empty'],
  ranking: ['is_empty', 'is_not_empty'],
  statement: [],
}

/** The questions a rule can name: the ones that take an answer. */
export const answerable = (q: DQuestion) => q.type !== 'statement' && q.key !== ''

export const isComparison = (c: Condition) => c.all === undefined && c.any === undefined

/** A comparison with no value (is_empty, is_not_empty). */
export const noValueOp = (op: string | undefined) => op === 'is_empty' || op === 'is_not_empty'

/** A rule the editor can show: one comparison, or one flat group of comparisons. */
export function isSimpleRule(r: Rule): boolean {
  const w = r.when
  if (isComparison(w)) return true
  const items = w.all ?? w.any ?? []
  return items.every(isComparison)
}

export function comparisons(r: Rule): { mode: 'all' | 'any'; items: Condition[] } {
  const w = r.when
  if (isComparison(w)) return { mode: 'all', items: [w] }
  return w.any ? { mode: 'any', items: w.any } : { mode: 'all', items: w.all ?? [] }
}

export function ruleOf(action: Rule['action'], mode: 'all' | 'any', items: Condition[]): Rule {
  return { action, when: items.length === 1 ? items[0]! : mode === 'any' ? { any: items } : { all: items } }
}

/** The condition keys a rule names. */
export function ruleKeys(c: Condition): string[] {
  if (c.all || c.any) return [...(c.all ?? []), ...(c.any ?? [])].flatMap(ruleKeys)
  return c.question ? [c.question] : []
}

function mapRule(r: Rule | null, f: (c: Condition) => Condition | null): Rule | null {
  if (!r) return null
  const walk = (c: Condition): Condition | null => {
    if (c.all || c.any) {
      const name = c.all ? 'all' : 'any'
      const items = (c.all ?? c.any ?? []).map(walk).filter((x): x is Condition => x !== null)
      return items.length === 0 ? null : { [name]: items }
    }
    return f(c)
  }
  const when = walk(r.when)
  return when ? { ...r, when } : null
}

/** Renames a key in every rule (the keys name the questions in a rule). */
export function renameKey(d: DForm, from: string, to: string): DForm {
  if (from === '' || from === to) return d
  const f = (c: Condition) => (c.question === from ? { ...c, question: to } : c)
  return { pages: d.pages.map((p) => ({ ...p, logic: mapRule(p.logic, f), questions: p.questions.map((q) => ({ ...q, logic: mapRule(q.logic, f) })) })) }
}

/** Removes the comparisons naming any of the keys (a deleted question); a rule left empty goes. */
export function dropKeys(d: DForm, keys: ReadonlySet<string>): DForm {
  const f = (c: Condition) => (c.question && keys.has(c.question) ? null : c)
  return { pages: d.pages.map((p) => ({ ...p, logic: mapRule(p.logic, f), questions: p.questions.map((q) => ({ ...q, logic: mapRule(q.logic, f) })) })) }
}

type Answers = Record<string, unknown>

const empty = (v: unknown) => v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0) || (typeof v === 'object' && !Array.isArray(v) && Object.keys(v as object).length === 0)

function compare(c: Condition, answers: Answers, types: Record<string, QuestionType>): boolean {
  if (c.all) return c.all.every((x) => compare(x, answers, types))
  if (c.any) return c.any.some((x) => compare(x, answers, types))
  const v = answers[c.question ?? '']
  const t = types[c.question ?? '']
  switch (c.op) {
    case 'is_empty':
      return empty(v)
    case 'is_not_empty':
      return !empty(v)
  }
  if (empty(v)) return c.op === 'not_equals' || c.op === 'not_in' || c.op === 'not_contains'
  const num = t === 'number' || t === 'rating' || t === 'slider'
  const a = num ? Number(v) : v
  const b = num ? Number(c.value) : c.value
  switch (c.op) {
    case 'equals':
      return a === b
    case 'not_equals':
      return a !== b
    case 'in':
      return Array.isArray(c.value) && c.value.includes(v)
    case 'not_in':
      return !(Array.isArray(c.value) && c.value.includes(v))
    case 'contains':
      return Array.isArray(v) && v.includes(c.value)
    case 'not_contains':
      return !(Array.isArray(v) && v.includes(c.value))
    case 'gt':
      return (a as number | string) > (b as number | string)
    case 'gte':
      return (a as number | string) >= (b as number | string)
    case 'lt':
      return (a as number | string) < (b as number | string)
    case 'lte':
      return (a as number | string) <= (b as number | string)
  }
  return false
}

/** Whether a rule shows its target given the answers (no rule: shown). */
export function shown(rule: Rule | null, answers: Answers, types: Record<string, QuestionType>): boolean {
  if (!rule) return true
  const hit = compare(rule.when, answers, types)
  return rule.action === 'show' ? hit : !hit
}

export type ProblemCode = 'pages' | 'questions' | 'label' | 'key' | 'key_taken' | 'options' | 'columns' | 'rows' | 'rule' | 'institutional' | 'option_label' | 'range'

export interface Problem {
  /** The question's (or page's) local id. */
  uid: string
  code: ProblemCode
}

/** The checks the builder mirrors; the server stays the authority. `anonymous` blocks an institutional-ID question. */
export function formProblems(d: DForm, ctx: { anonymous: boolean; publicAccess: boolean }): Problem[] {
  const out: Problem[] = []
  if (d.pages.length < 1 || d.pages.length > SURVEY_MAX_PAGES) out.push({ uid: '', code: 'pages' })
  if (allQuestions(d).length > SURVEY_MAX_QUESTIONS) out.push({ uid: '', code: 'questions' })
  const seen = new Set<string>()
  const before = new Set<string>()
  for (const p of d.pages) {
    const pageKeys = new Set(before)
    for (const k of ruleKeys(p.logic?.when ?? {})) if (!before.has(k)) out.push({ uid: p.uid, code: 'rule' })
    for (const q of p.questions) {
      if (q.label.trim() === '' || q.label.length > SURVEY_LABEL_MAX) out.push({ uid: q.uid, code: 'label' })
      if (q.key !== '' && !KEY_PATTERN.test(q.key)) out.push({ uid: q.uid, code: 'key' })
      if (q.key !== '' && seen.has(q.key)) out.push({ uid: q.uid, code: 'key_taken' })
      seen.add(q.key)
      if (q.type === 'single_choice' || q.type === 'multiple_choice') {
        if (q.options.length < 1) out.push({ uid: q.uid, code: 'options' })
      } else if (q.type === 'ranking') {
        if (q.options.length < 2) out.push({ uid: q.uid, code: 'options' })
      } else if (q.type === 'likert') {
        if (q.options.length < 2) out.push({ uid: q.uid, code: 'columns' })
        if (q.rows.length < 1) out.push({ uid: q.uid, code: 'rows' })
      }
      if (hasOptions(q.type) && [...q.options, ...(q.type === 'likert' ? q.rows : [])].some((o) => o.label.trim() === '')) out.push({ uid: q.uid, code: 'option_label' })
      if (q.options.length > SURVEY_MAX_OPTIONS || q.rows.length > SURVEY_MAX_OPTIONS) out.push({ uid: q.uid, code: 'options' })
      const lo = Number(q.settings.min)
      const hi = Number(q.settings.max)
      if (q.settings.min !== undefined && q.settings.max !== undefined && ['number', 'rating', 'slider'].includes(q.type) && lo > hi) out.push({ uid: q.uid, code: 'range' })
      for (const k of ruleKeys(q.logic?.when ?? {})) if (!pageKeys.has(k)) out.push({ uid: q.uid, code: 'rule' })
      if (q.institutional_id && (ctx.anonymous || ctx.publicAccess)) out.push({ uid: q.uid, code: 'institutional' })
      if (q.key !== '') pageKeys.add(q.key)
    }
    for (const q of p.questions) if (q.key !== '') before.add(q.key)
  }
  return out
}

export function setSetting(s: Settings, name: string, value: unknown): Settings {
  const rest = Object.fromEntries(Object.entries(s).filter(([k]) => k !== name))
  return value === undefined || value === '' || value === false ? rest : { ...rest, [name]: value }
}

/** The settings as the PUT wants them (every field replaced), from the survey as read. */
export function inputOf(s: Survey): SurveyInput {
  const zone = (at: string | null) => (at ? wallClock(at, s.timezone) : null)
  return {
    title: s.title,
    description: s.description,
    thanks_message: s.thanks_message,
    opens_at: zone(s.opens_at),
    closes_at: zone(s.closes_at),
    anonymous: s.anonymous,
    max_responses: s.max_responses,
    allow_edit: s.allow_edit,
    allow_draft: s.allow_draft,
    group_ids: s.group_ids,
    reminder_hours: s.reminder_hours,
  }
}

/** A stored answer as text, the options and grid rows by their labels. */
export function answerText(
  v: unknown,
  q: FormQuestion,
  yes: string,
  no: string,
): string {
  const opt = new Map(q.options.map((o) => [o.value, o.label]));
  const row = new Map(q.rows.map((o) => [o.value, o.label]));
  const one = (x: unknown): string =>
    typeof x === "boolean"
      ? x
        ? yes
        : no
      : typeof x === "string"
        ? (opt.get(x) ?? x)
        : String(x);
  if (v === null || v === undefined || v === "") return "";
  if (Array.isArray(v))
    return v.map(one).join(q.type === "ranking" ? " > " : ", ");
  if (typeof v === "object") {
    const o = v as Record<string, unknown>;
    if ("values" in o) {
      const vals = (Array.isArray(o.values) ? o.values : []).map(one);
      if (typeof o.other === "string" && o.other !== "") vals.push(o.other);
      return vals.join(", ");
    }
    return Object.entries(o)
      .map(([k, x]) => `${row.get(k) ?? k}: ${one(x)}`)
      .join("\n");
  }
  return one(v);
}

/** A global survey's validity date: 30 days by default, 366 at most (docs/specs/surveys.md §10). */
export const VALIDITY_DEFAULT_DAYS = 30
export const VALIDITY_MAX_DAYS = 366

const pad = (n: number) => String(n).padStart(2, '0')
/** A Date as a `datetime-local` value (YYYY-MM-DDTHH:MM, the browser's wall clock). */
export const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`

/** The prefilled validity: today + 30 days, end of that day. */
export function defaultValidity(now: Date = new Date()): string {
  const d = new Date(now)
  d.setDate(d.getDate() + VALIDITY_DEFAULT_DAYS)
  d.setHours(23, 59, 0, 0)
  return localInput(d)
}

/** Why a validity value cannot be saved: 'missing', 'passed' or 'tooFar' (more than 366 days after max(now, opens_at)); null when fine. */
export function validityProblem(value: string, opens: string | null, now: Date = new Date()): 'missing' | 'passed' | 'tooFar' | null {
  if (value === '') return 'missing'
  const here = localInput(now)
  if (value <= here) return 'passed'
  const from = opens && opens > here ? opens : here
  const limit = new Date(from)
  limit.setDate(limit.getDate() + VALIDITY_MAX_DAYS)
  return value > localInput(limit) ? 'tooFar' : null
}
