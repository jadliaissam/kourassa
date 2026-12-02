// The professor's prompt layers and the section generation (M9-T09; server:
// docs/specs/ai.md "Prompts (M9-T09s)"). Three optional texts of at most 4,000
// characters: the professor's, the class's (the caller's own) and the
// section's (the course owner's). "Générer le contenu" answers 202; the draft
// (Markdown) is read from the section's drafts, live through
// `ai.request_done` (app/ai-api). Nothing is saved or published by the AI.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { Provider } from '../app/ai-api'
import type { MessageKey } from '../i18n/messages'

export const PROMPT_MAX = 4000

export interface PromptSource {
  /** The query key (under ['ai', 'prompts'] so a sign-out clears nothing special). */
  key: readonly unknown[]
  path: string
}

export const professorPrompt: PromptSource = { key: ['ai', 'prompts', 'professor'], path: '/app/ai/prompt' }
export const classPrompt = (classId: string): PromptSource => ({ key: ['ai', 'prompts', 'class', classId], path: `/app/classes/${encodeURIComponent(classId)}/ai/prompt` })
export const sectionPrompt = (courseId: string, sectionId: string): PromptSource => ({
  key: ['ai', 'prompts', 'section', courseId, sectionId],
  path: `/app/courses/${encodeURIComponent(courseId)}/sections/${encodeURIComponent(sectionId)}/ai/prompt`,
})

export const promptQuery = (s: PromptSource) =>
  queryOptions({
    queryKey: s.key,
    queryFn: async ({ signal }) => (await api.get<{ prompt: string }>(s.path, { signal })).prompt,
    retry: false,
  })

export const savePrompt = async (qc: QueryClient, s: PromptSource, prompt: string) => {
  const res = await api.put<{ prompt: string }>(s.path, { prompt })
  qc.setQueryData(s.key, res.prompt)
  return res.prompt
}

/** The refusals of a prompt save. */
export const PROMPT_ERRORS: Partial<Record<string, MessageKey>> = {
  prompt_too_long: 'aiPrompt.error.tooLong',
  invalid_prompt: 'aiPrompt.error.invalid',
  class_read_only: 'classAi.readOnly',
}

export interface SectionDraft {
  id: string
  class_id: string | null
  language: string | null
  provider: Provider
  status: 'queued' | 'running' | 'done' | 'failed' | 'canceled'
  error_code: string | null
  provider_code: string | null
  tokens_in: number
  tokens_out: number
  markdown: string | null
  created_at: string
  finished_at: string | null
  expires_at: string
}

const section = (courseId: string, sectionId: string) => `/app/courses/${encodeURIComponent(courseId)}/sections/${encodeURIComponent(sectionId)}/ai`

export const sectionDraftsKey = (courseId: string, sectionId: string) => ['ai', 'drafts', 'section', courseId, sectionId] as const

export const sectionDraftsQuery = (courseId: string, sectionId: string) =>
  queryOptions({
    queryKey: sectionDraftsKey(courseId, sectionId),
    queryFn: async ({ signal }) => (await api.get<{ drafts: SectionDraft[] }>(`${section(courseId, sectionId)}/drafts`, { signal })).drafts,
    retry: false,
  })

export async function generateSection(qc: QueryClient, courseId: string, sectionId: string, input: { provider: Provider; class_id: string }) {
  const res = await api.post<{ id: string; status: string }>(`${section(courseId, sectionId)}/generate`, input)
  await qc.invalidateQueries({ queryKey: sectionDraftsKey(courseId, sectionId) })
  void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
  return res
}
