// A class's surveys, the professor's side (SV-T03; server: SV-T01s,
// docs/specs/surveys.md §2): the list, the settings, the form, the access
// mode and the public link, open and close, duplicate, and the templates.
// Every write answers the whole survey, which replaces the one in the cache.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'

export const QUESTION_TYPES = [
  'short_text',
  'long_text',
  'number',
  'email',
  'url',
  'phone',
  'date',
  'time',
  'datetime',
  'single_choice',
  'multiple_choice',
  'yes_no',
  'rating',
  'likert',
  'ranking',
  'slider',
  'statement',
] as const
export type QuestionType = (typeof QUESTION_TYPES)[number]

/** The server's limits (docs/specs/surveys.md §1 and §3). */
export const SURVEY_TITLE_MAX = 200
export const SURVEY_DESCRIPTION_MAX = 10000
export const SURVEY_THANKS_MAX = 2000
export const SURVEY_MAX_PAGES = 20
export const SURVEY_MAX_QUESTIONS = 200
export const SURVEY_MAX_OPTIONS = 100
export const SURVEY_PAGE_TITLE_MAX = 200
export const SURVEY_PAGE_DESCRIPTION_MAX = 5000
export const SURVEY_LABEL_MAX = 10000
export const SURVEY_HELP_MAX = 2000
export const SURVEY_PLACEHOLDER_MAX = 200
export const SURVEY_OPTION_LABEL_MAX = 500
export const SURVEY_PUBLIC_CAP_MAX = 5000

export interface FormOption {
  id: string | null
  value: string
  label: string
  exclusive?: boolean
}

/** A rule's condition: a group (`all` or `any`) or a comparison naming an earlier question by key. */
export interface Condition {
  all?: Condition[]
  any?: Condition[]
  question?: string
  op?: string
  value?: unknown
}

export interface Rule {
  action: 'show' | 'hide'
  when: Condition
}

export type Settings = Record<string, unknown>

export interface FormQuestion {
  id: string | null
  key: string
  type: QuestionType
  label: string
  help: string
  placeholder: string
  required: boolean
  default_value: string | null
  institutional_id: boolean
  settings: Settings
  options: FormOption[]
  rows: FormOption[]
  logic: Rule | null
}

export interface FormPage {
  id: string | null
  title: string
  description: string
  logic: Rule | null
  questions: FormQuestion[]
}

export interface SurveyForm {
  pages: FormPage[]
}

export type SurveyStatus = 'draft' | 'open' | 'closed'
export type SurveyState = 'draft' | 'scheduled' | 'open' | 'ended' | 'closed'
export type SurveyAccess = 'signin' | 'public' | 'both'

export interface PublicLink {
  token: string
  /** The web's address of the form (`/s/{token}`). */
  path: string
  paused: boolean
  cap: number
  proof_of_work: boolean
  /** The link answers now (open, inside its window, not paused, under the cap). */
  answering: boolean
}

export interface Survey {
  id: string
  class_id: string
  title: string
  description: string
  thanks_message: string
  status: SurveyStatus
  state: SurveyState
  opens_at: string | null
  closes_at: string | null
  timezone: string
  anonymous: boolean
  max_responses: number
  allow_edit: boolean
  allow_draft: boolean
  group_ids: string[]
  reminder_hours: number | null
  access: SurveyAccess
  public_link: PublicLink | null
  public_allowed: boolean
  /** Has responses: only the wording of the form changes. */
  locked: boolean
  template: string | null
  counts: { class: number; public: number; drafts: number; questions: number }
  form?: SurveyForm
  opened_at: string | null
  closed_at: string | null
  created_at: string
  updated_at: string
}

export interface SurveyTemplate {
  key: string
  title: string
  description: string
  questions: number
}

/** The settings as sent (every field replaced); dates are the org's wall clock (YYYY-MM-DDTHH:MM) or null. */
export interface SurveyInput {
  title: string
  description: string
  thanks_message: string
  opens_at: string | null
  closes_at: string | null
  anonymous: boolean
  max_responses: number
  allow_edit: boolean
  allow_draft: boolean
  group_ids: string[]
  reminder_hours: number | null
}

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/surveys`
const one = (classId: string, id: string) => `${root(classId)}/${encodeURIComponent(id)}`

export const surveysKey = (classId: string) => ['classes', 'surveys', classId] as const
export const surveyKey = (classId: string, id: string) => ['classes', 'survey', classId, id] as const

export interface SurveyList {
  surveys: Survey[]
  public_allowed: boolean
}

export const surveysQuery = (classId: string) =>
  queryOptions({
    queryKey: surveysKey(classId),
    queryFn: ({ signal }) => api.get<SurveyList>(root(classId), { signal }),
  })

export const surveyQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: surveyKey(classId, id),
    queryFn: async ({ signal }) => (await api.get<{ survey: Survey }>(one(classId, id), { signal })).survey,
  })

export const templatesQuery = (locale: string) =>
  queryOptions({
    queryKey: ['surveys', 'templates', locale] as const,
    queryFn: async ({ signal }) => (await api.get<{ templates: SurveyTemplate[] }>(`/app/surveys/templates?locale=${encodeURIComponent(locale)}`, { signal })).templates,
    staleTime: 10 * 60_000,
  })

/** Puts a write's answer in the detail (keeping the form when the answer has none) and refreshes the list. */
function stored(qc: QueryClient, classId: string, s: Survey): Survey {
  qc.setQueryData<Survey>(surveyKey(classId, s.id), (old) => ({ ...s, form: s.form ?? old?.form }))
  void qc.invalidateQueries({ queryKey: surveysKey(classId) })
  if (!s.form) void qc.invalidateQueries({ queryKey: surveyKey(classId, s.id) })
  return s
}

const answered = async (qc: QueryClient, classId: string, req: Promise<{ survey: Survey }>) => stored(qc, classId, (await req).survey)

export interface CreateInput extends SurveyInput {
  template?: string
  locale?: string
}

export const createSurvey = (qc: QueryClient, classId: string, input: CreateInput) => answered(qc, classId, api.post(root(classId), input))

export const updateSurvey = (qc: QueryClient, classId: string, id: string, input: SurveyInput) => answered(qc, classId, api.put(one(classId, id), input))

export async function deleteSurvey(qc: QueryClient, classId: string, id: string) {
  await api.delete(one(classId, id))
  qc.removeQueries({ queryKey: surveyKey(classId, id) })
  await qc.invalidateQueries({ queryKey: surveysKey(classId) })
}

export const saveForm = (qc: QueryClient, classId: string, id: string, form: SurveyForm) => answered(qc, classId, api.put(`${one(classId, id)}/form`, form))

export const setAccess = (qc: QueryClient, classId: string, id: string, access: SurveyAccess, publicCap: number | null, proofOfWork: boolean) =>
  answered(qc, classId, api.put(`${one(classId, id)}/access`, { access, public_cap: publicCap, proof_of_work: proofOfWork }))

export const regenerateLink = (qc: QueryClient, classId: string, id: string) => answered(qc, classId, api.post(`${one(classId, id)}/public-link/token`))

export const setPaused = (qc: QueryClient, classId: string, id: string, paused: boolean) => answered(qc, classId, api.put(`${one(classId, id)}/public-link`, { paused }))

export const openSurvey = (qc: QueryClient, classId: string, id: string) => answered(qc, classId, api.post(`${one(classId, id)}/open`))

export const closeSurvey = (qc: QueryClient, classId: string, id: string) => answered(qc, classId, api.post(`${one(classId, id)}/close`))

export const duplicateSurvey = (qc: QueryClient, classId: string, id: string) => answered(qc, classId, api.post(`${one(classId, id)}/duplicate`))

/** The messages of the codes the server answers (docs/specs/surveys.md, §2). */
export const SURVEY_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_survey: 'surveys.error.invalid',
  unknown_group: 'surveys.error.group',
  unknown_template: 'surveys.error.template',
  too_many_surveys: 'surveys.error.tooMany',
  closes_at_required: 'surveys.error.closesRequired',
  closes_at_passed: 'surveys.error.closesPassed',
  survey_has_responses: 'surveys.error.hasResponses',
  invalid_form: 'surveys.error.invalidForm',
  public_forbidden_question: 'surveys.error.publicForbidden',
  anonymous_forbidden_question: 'surveys.error.anonymousForbidden',
  public_surveys_off: 'surveys.error.publicOff',
  invalid_access: 'surveys.error.access',
  not_public: 'surveys.error.notPublic',
  empty_survey: 'surveys.error.empty',
  not_open: 'surveys.error.notOpen',
  class_read_only: 'surveys.error.readOnly',
  not_found: 'surveys.error.gone',
}
