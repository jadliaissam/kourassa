// The public survey link (SV-T04; server: SV-T01s, docs/specs/surveys.md, §2
// Public): the form and its anonymous submit. No session: the address holds
// the token. The form token, the proof-of-work and the honeypot are the
// server's guards against bots (§5); the answer never names the class.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import type { SurveyForm } from '../workspace/surveys-api'

export interface PublicSurvey {
  title: string
  description: string
  thanks_message: string
  anonymous: true
  form: SurveyForm
  form_token: string
  /** Difficulty of the proof-of-work (0: none). */
  pow_bits: number
  /** The least time to answer: a sooner submit is refused. */
  min_fill_seconds: number
}

const path = (token: string) => `/public/surveys/${encodeURIComponent(token)}`

export const publicSurveyQuery = (token: string) =>
  queryOptions({
    queryKey: ['public', 'survey', token] as const,
    queryFn: async ({ signal }) => (await api.get<{ survey: PublicSurvey }>(path(token), { signal })).survey,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })

export interface PublicSubmit {
  answers: Record<string, unknown>
  form_token: string
  pow: string
  /** The honeypot: empty for a person. */
  website: string
}

export const submitPublic = (token: string, body: PublicSubmit) => api.post<{ status: string; thanks_message: string }>(`${path(token)}/responses`, body)

export const PUBLIC_SURVEY_ERRORS: Partial<Record<string, MessageKey>> = {
  not_found: 'surveys.public.gone',
  rate_limited: 'surveys.public.rateLimited',
  invalid_form_token: 'surveys.public.retry',
  form_token_used: 'surveys.public.retry',
  too_fast: 'surveys.public.retry',
  invalid_proof: 'surveys.public.retry',
  invalid_answers: 'surveys.form.invalidAnswers',
  already_answered: 'surveys.public.already',
}
