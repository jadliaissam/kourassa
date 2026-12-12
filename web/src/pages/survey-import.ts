// Import of a form from JSON (the builder's "Importer en JSON"): the
// professor pastes or picks a JSON file, often written by an AI from the
// prompt below, and its pages and questions join the draft. Nothing is saved
// until the builder's save; the builder's checks and the server stay the
// authority on what a form may hold. The import checks the shape: the types,
// the labels, the options and the settings each type takes.
import { QUESTION_TYPES, SURVEY_MAX_OPTIONS, SURVEY_MAX_PAGES, SURVEY_MAX_QUESTIONS, type Condition, type QuestionType, type Rule, type Settings } from '../workspace/surveys-api'
import { KEY_PATTERN, allQuestions, deriveKey, uid, type DForm, type DOption, type DPage, type DQuestion } from './survey-form'

/** The settings each type takes (docs/specs/surveys.md §3); any other is refused by the server. */
const SETTINGS: Record<QuestionType, readonly string[]> = {
  short_text: ['min_length', 'max_length', 'pattern', 'trim', 'charset'],
  long_text: ['min_length', 'max_length', 'pattern', 'trim', 'charset'],
  number: ['min', 'max', 'step', 'integer', 'decimals'],
  email: [],
  url: [],
  phone: [],
  date: ['min', 'max', 'no_past', 'no_future'],
  time: ['min', 'max'],
  datetime: ['min', 'max', 'no_past', 'no_future'],
  single_choice: ['display', 'allow_other', 'shuffle'],
  multiple_choice: ['min_count', 'max_count', 'allow_other', 'shuffle'],
  yes_no: [],
  rating: ['min', 'max', 'display', 'min_label', 'max_label'],
  likert: ['shuffle'],
  ranking: ['shuffle'],
  slider: ['min', 'max', 'step', 'min_label', 'max_label'],
  statement: [],
}

const OPTION_TYPES: readonly QuestionType[] = ['single_choice', 'multiple_choice', 'likert', 'ranking']
const VALUE_PATTERN = /^[A-Za-z0-9_.-]{1,64}$/

export type ImportErrorCode = 'json' | 'shape' | 'empty' | 'type' | 'label' | 'options' | 'option' | 'setting' | 'logic' | 'pages' | 'questions'

export interface ImportError {
  code: ImportErrorCode
  /** Where in the JSON, like `pages[0].questions[2].options[1]`. */
  path: string
  /** The type, the setting or the limit the message names. */
  detail?: string
}

export type ImportMode = 'append' | 'replace'

export type ImportResult = { ok: true; form: DForm; pages: number; questions: number } | { ok: false; error: ImportError }

class Refused extends Error {
  readonly error: ImportError
  constructor(error: ImportError) {
    super(error.code)
    this.error = error
  }
}

const refuse = (code: ImportErrorCode, path: string, detail?: string): never => {
  throw new Refused({ code, path, detail })
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)
const text = (v: unknown): string => (typeof v === 'string' ? v : typeof v === 'number' ? String(v) : '')

/** The pages of the JSON: `{pages: [...]}`, `{questions: [...]}` (one page) or a bare list of questions. */
function rawPages(data: unknown): { raw: unknown[]; base: string } {
  if (Array.isArray(data)) return { raw: [{ questions: data }], base: '' }
  if (isObject(data) && Array.isArray(data.pages)) return { raw: data.pages, base: 'pages' }
  if (isObject(data) && Array.isArray(data.questions)) return { raw: [data], base: '' }
  return refuse('shape', '')
}

function options(raw: unknown, path: string, exclusiveOk: boolean): DOption[] {
  if (raw === undefined) return []
  if (!Array.isArray(raw)) return refuse('options', path)
  if (raw.length > SURVEY_MAX_OPTIONS) refuse('options', path, String(SURVEY_MAX_OPTIONS))
  const used = new Set<string>()
  const out: DOption[] = []
  raw.forEach((o, i) => {
    const at = `${path}[${i}]`
    let label = ''
    let value = ''
    let exclusive = false
    if (typeof o === 'string' || typeof o === 'number') label = String(o)
    else if (isObject(o)) {
      label = text(o.label)
      value = text(o.value)
      exclusive = o.exclusive === true
      if (value !== '' && !VALUE_PATTERN.test(value)) refuse('option', at)
    } else refuse('option', at)
    if (label.trim() === '') refuse('option', at)
    if (value === '' || used.has(value)) {
      let n = i + 1
      while (used.has(String(n))) n++
      value = String(n)
    }
    used.add(value)
    out.push({ uid: uid(), id: null, value, label: label.trim(), ...(exclusive && exclusiveOk ? { exclusive: true } : {}) })
  })
  return out
}

function settings(raw: unknown, type: QuestionType, path: string): Settings {
  if (raw === undefined || raw === null) return {}
  if (!isObject(raw)) return refuse('setting', path)
  const allowed = SETTINGS[type]
  const out: Settings = {}
  for (const [k, v] of Object.entries(raw)) {
    if (!allowed.includes(k)) refuse('setting', `${path}.${k}`, k)
    if (!['string', 'number', 'boolean'].includes(typeof v)) refuse('setting', `${path}.${k}`, k)
    out[k] = v
  }
  return out
}

function rule(raw: unknown, path: string): Rule | null {
  if (raw === undefined || raw === null) return null
  if (!isObject(raw) || (raw.action !== 'show' && raw.action !== 'hide') || !isObject(raw.when)) return refuse('logic', path)
  return { action: raw.action, when: raw.when as Condition }
}

/** Renames the keys a rule names (an imported key taken by the form gets a new one). */
function remap(c: Condition, keys: Map<string, string>): Condition {
  if (c.all) return { ...c, all: c.all.map((x) => remap(x, keys)) }
  if (c.any) return { ...c, any: c.any.map((x) => remap(x, keys)) }
  return c.question !== undefined && keys.has(c.question) ? { ...c, question: keys.get(c.question) } : c
}

function defaultValue(v: unknown): string | null {
  if (v === undefined || v === null || v === '') return null
  if (typeof v === 'boolean') return v ? 'yes' : 'no'
  return text(v) || null
}

/** Reads the JSON and builds the form the import leaves: the draft's pages then the new ones (append), or the new ones alone (replace). */
export function importForm(json: string, current: DForm, mode: ImportMode): ImportResult {
  try {
    let data: unknown
    try {
      data = JSON.parse(json)
    } catch {
      return refuse('json', '')
    }
    const { raw, base } = rawPages(data)
    const keep = mode === 'replace' ? [] : current.pages.filter((p) => p.questions.length > 0 || p.title.trim() !== '' || p.description.trim() !== '')
    const taken = new Set(mode === 'replace' ? [] : allQuestions(current).map((q) => q.key).filter((k) => k !== ''))
    const renamed = new Map<string, string>()
    const pages: DPage[] = raw.map((p, i) => {
      const pPath = base ? `${base}[${i}]` : ''
      if (!isObject(p)) return refuse('shape', pPath)
      if (!Array.isArray(p.questions)) return refuse('shape', `${pPath ? `${pPath}.` : ''}questions`)
      const questions: DQuestion[] = p.questions.map((q, j) => {
        const at = `${pPath ? `${pPath}.` : ''}questions[${j}]`
        if (!isObject(q)) return refuse('shape', at)
        const type = q.type as QuestionType
        if (!QUESTION_TYPES.includes(type)) return refuse('type', `${at}.type`, text(q.type))
        const label = text(q.label).trim()
        if (label === '') return refuse('label', `${at}.label`)
        const wanted = text(q.key)
        const key = KEY_PATTERN.test(wanted) && !taken.has(wanted) ? wanted : deriveKey(wanted || label, taken)
        if (wanted !== '' && wanted !== key) renamed.set(wanted, key)
        taken.add(key)
        const hasOpts = OPTION_TYPES.includes(type)
        return {
          uid: uid(),
          id: null,
          key,
          keyAuto: false,
          type,
          label,
          help: text(q.help),
          placeholder: text(q.placeholder),
          required: type === 'statement' ? false : q.required === true,
          default_value: defaultValue(q.default_value),
          institutional_id: type === 'short_text' && q.institutional_id === true,
          settings: settings(q.settings, type, `${at}.settings`),
          options: hasOpts ? options(q.options ?? (type === 'likert' ? q.columns : undefined), `${at}.options`, type === 'multiple_choice') : [],
          rows: type === 'likert' ? options(q.rows, `${at}.rows`, false) : [],
          logic: rule(q.logic, `${at}.logic`),
        }
      })
      return { uid: uid(), id: null, title: text(p.title), description: text(p.description), logic: rule(p.logic, `${pPath ? `${pPath}.` : ''}logic`), questions }
    })
    const added = pages.reduce((n, p) => n + p.questions.length, 0)
    if (added === 0) return refuse('empty', '')
    const fixed = renamed.size === 0 ? pages : pages.map((p) => ({ ...p, logic: p.logic && { ...p.logic, when: remap(p.logic.when, renamed) }, questions: p.questions.map((q) => (q.logic ? { ...q, logic: { ...q.logic, when: remap(q.logic.when, renamed) } } : q)) }))
    const form: DForm = { pages: [...keep, ...fixed] }
    if (form.pages.length > SURVEY_MAX_PAGES) return refuse('pages', '', String(SURVEY_MAX_PAGES))
    const total = allQuestions(form).length
    if (total > SURVEY_MAX_QUESTIONS) return refuse('questions', '', String(SURVEY_MAX_QUESTIONS))
    return { ok: true, form, pages: pages.length, questions: added }
  } catch (e) {
    if (e instanceof Refused) return { ok: false, error: e.error }
    throw e
  }
}

/**
 * The prompt to give an AI so it writes JSON this import reads. In French
 * (the platform's language for professors); `language` is the language of
 * the questions themselves, and `topic` what the survey is about.
 */
export function aiPrompt({ topic, language, count }: { topic: string; language: 'fr' | 'ar'; count: number }): string {
  const lang = language === 'ar' ? 'en arabe' : 'en français'
  const subject = topic.trim() || '[décrivez ici le sujet, le public visé et ce que vous voulez apprendre]'
  return `Tu es un expert en conception de questionnaires. Rédige un sondage sur le sujet suivant : ${subject}

Contraintes :
- Environ ${count} questions, regroupées en pages logiques (1 à ${SURVEY_MAX_PAGES} pages, ${SURVEY_MAX_QUESTIONS} questions au plus).
- Les textes (titres, questions, options) sont ${lang}, clairs et neutres, sans question orientée.
- Réponds UNIQUEMENT avec un objet JSON valide, sans texte avant ni après, sans commentaires et sans bloc de code.

Structure attendue :
{
  "pages": [
    {
      "title": "Titre de la page (facultatif)",
      "description": "Texte d'introduction de la page (facultatif)",
      "questions": [ /* questions, dans l'ordre */ ]
    }
  ]
}

Chaque question est un objet :
- "type" (obligatoire) : l'un de short_text, long_text, number, email, url, phone, date, time, datetime, single_choice, multiple_choice, yes_no, rating, likert, ranking, slider, statement.
- "label" (obligatoire) : l'énoncé de la question. Pour "statement", c'est un texte d'information en Markdown, sans réponse.
- "key" (facultatif) : identifiant unique en minuscules, chiffres et _ (commence par une lettre, 64 caractères au plus), ex. "satisfaction_globale". Utile pour les règles d'affichage.
- "required" (facultatif) : true si la réponse est obligatoire (false par défaut).
- "help" (facultatif) : aide affichée sous la question (2 000 caractères au plus).
- "placeholder" (facultatif) : exemple affiché dans le champ (200 caractères au plus).
- "options" : obligatoire pour single_choice, multiple_choice et ranking (au moins 2 pour ranking), et pour likert où ce sont les colonnes de l'échelle (au moins 2). Une liste de textes, ex. ["Oui", "Non", "Je ne sais pas"]. Pour multiple_choice, une option peut être exclusive : {"label": "Aucune", "exclusive": true}.
- "rows" : obligatoire pour likert, les affirmations à évaluer, ex. ["Le cours est clair", "Le rythme est adapté"].
- "settings" (facultatif), uniquement ces réglages selon le type :
  - short_text, long_text : min_length, max_length (1 à 1000 pour short_text, 1 à 10000 pour long_text)
  - number : min, max, step, integer (true/false), decimals (0 à 10)
  - date, datetime : min, max (format YYYY-MM-DD ou YYYY-MM-DDTHH:MM), no_past, no_future (true/false, pas les deux)
  - time : min, max (format HH:MM)
  - single_choice : display ("radio" ou "dropdown"), allow_other (true/false), shuffle (true/false)
  - multiple_choice : min_count, max_count, allow_other, shuffle
  - rating : min (0 ou 1), max (2 à 10), display ("stars" ou "numbers"), min_label, max_label
  - slider : min, max, step, min_label, max_label
  - likert, ranking : shuffle
  - email, url, phone, yes_no, statement : aucun réglage
- "logic" (facultatif) : affiche ou masque la question selon une réponse précédente :
  {"action": "show", "when": {"question": "key_d_une_question_precedente", "op": "equals", "value": "Oui"}}
  - "action" : "show" ou "hide".
  - "when" : une comparaison {question, op, value}, ou un groupe {"all": [...]} ou {"any": [...]} de comparaisons.
  - La question nommée doit venir avant (sur la même page ou une page précédente) et avoir une "key".
  - Opérateurs : equals, not_equals, in, not_in (short_text, single_choice) ; gt, gte, lt, lte en plus (number, rating, slider, date, time, datetime) ; contains, not_contains (multiple_choice) ; is_empty, is_not_empty (tous). Pour yes_no, value vaut true ou false.
  - Pour un choix, "value" est le rang de l'option à partir de 1, en texte : "1" pour la première option.

Exemple complet :
{
  "pages": [
    {
      "title": "Votre avis",
      "questions": [
        {"type": "rating", "key": "note", "label": "Quelle note donnez-vous au cours ?", "required": true, "settings": {"min": 1, "max": 5, "min_label": "Faible", "max_label": "Excellent"}},
        {"type": "single_choice", "key": "recommande", "label": "Recommanderiez-vous ce cours ?", "options": ["Oui", "Non"]},
        {"type": "long_text", "label": "Pourquoi ne le recommanderiez-vous pas ?", "logic": {"action": "show", "when": {"question": "recommande", "op": "equals", "value": "2"}}}
      ]
    },
    {
      "title": "Le contenu",
      "questions": [
        {"type": "likert", "label": "Indiquez votre accord", "rows": ["Les exemples sont utiles", "Les exercices sont adaptés"], "options": ["Pas du tout d'accord", "Plutôt pas d'accord", "Plutôt d'accord", "Tout à fait d'accord"]},
        {"type": "multiple_choice", "label": "Quels supports utilisez-vous ?", "options": ["Diapositives", "Vidéos", "Exercices", {"label": "Aucun", "exclusive": true}]}
      ]
    }
  ]
}`
}
