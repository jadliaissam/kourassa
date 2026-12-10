// A student's surveys in a class (SV-T04; server: SV-T01s,
// docs/specs/surveys.md, §2 Student): the open ones, one with its form, the
// draft, the responses and their edit. Every answer is the whole survey.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { SURVEY_ERRORS, type SurveyForm } from '../workspace/surveys-api'

export interface MyResponse {
  id: string
  submitted_at: string
  updated_at: string
  editable: boolean
  answers: Record<string, unknown>
}

export interface StudentSurvey {
  id: string
  class_id: string
  title: string
  description: string
  thanks_message: string
  closes_at: string | null
  timezone: string
  /** The response keeps no link to the student (told before the first question). */
  anonymous: boolean
  max_responses: number
  allow_edit: boolean
  allow_draft: boolean
  submitted: number
  can_submit: boolean
  has_draft: boolean
  form?: SurveyForm
  draft?: { answers: Record<string, unknown>; updated_at: string }
  responses?: MyResponse[]
}

const root = (classId: string) => `/app/me/classes/${encodeURIComponent(classId)}/surveys`
const one = (classId: string, id: string) => `${root(classId)}/${encodeURIComponent(id)}`

export const mySurveysKey = (classId: string) => ['me', 'classes', classId, 'surveys'] as const
export const mySurveyKey = (classId: string, id: string) => ['me', 'classes', classId, 'survey', id] as const

export const mySurveysQuery = (classId: string) =>
  queryOptions({
    queryKey: mySurveysKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ surveys: StudentSurvey[] }>(root(classId), { signal })).surveys,
  })

export const mySurveyQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: mySurveyKey(classId, id),
    queryFn: async ({ signal }) => (await api.get<{ survey: StudentSurvey }>(one(classId, id), { signal })).survey,
    // The form is filled once: no refetch under the student's hands.
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  })

function stored(qc: QueryClient, classId: string, s: StudentSurvey): StudentSurvey {
  qc.setQueryData<StudentSurvey>(mySurveyKey(classId, s.id), (old) => ({ ...s, form: s.form ?? old?.form }))
  void qc.invalidateQueries({ queryKey: mySurveysKey(classId) })
  return s
}

type Answers = Record<string, unknown>

/** Saves the draft (only the given answers are checked). */
export async function saveDraft(qc: QueryClient, classId: string, id: string, answers: Answers) {
  return stored(qc, classId, (await api.put<{ survey: StudentSurvey }>(`${one(classId, id)}/draft`, { answers })).survey)
}

export async function submitResponse(qc: QueryClient, classId: string, id: string, answers: Answers) {
  return stored(qc, classId, (await api.post<{ survey: StudentSurvey }>(`${one(classId, id)}/responses`, { answers })).survey)
}

export async function editResponse(qc: QueryClient, classId: string, id: string, responseId: string, answers: Answers) {
  return stored(qc, classId, (await api.put<{ survey: StudentSurvey }>(`${one(classId, id)}/responses/${encodeURIComponent(responseId)}`, { answers })).survey)
}

/** The messages of the codes the server answers to a student. */
export const MY_SURVEY_ERRORS: Partial<Record<string, MessageKey>> = {
  ...SURVEY_ERRORS,
  invalid_answers: 'surveys.form.invalidAnswers',
  drafts_off: 'surveys.form.draftsOff',
  already_answered: 'surveys.form.alreadyAnswered',
  survey_full: 'surveys.form.full',
  edit_off: 'surveys.form.editOff',
  not_found: 'surveys.form.gone',
}

/** The open polls the student has not answered yet and can still answer (the list's `submitted` and `can_submit`). */
export function pendingPolls(list: StudentSurvey[] | undefined): StudentSurvey[] {
  return (list ?? []).filter((s) => s.submitted === 0 && s.can_submit)
}

/** The soonest closing date among the polls (ISO), or null when none has one. */
export function soonestClosing(list: StudentSurvey[]): string | null {
  let best: string | null = null
  for (const s of list) if (s.closes_at && (best === null || Date.parse(s.closes_at) < Date.parse(best))) best = s.closes_at
  return best
}
