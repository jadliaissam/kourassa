// Feedback (backend: internal/feedback, docs/specs/feedback.md): a
// professor sends the page and version they are on, a text and an optional
// screenshot; the platform admin lists it and marks it handled.
import { infiniteQueryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'

/** The screenshot's limits, as on the server: an image of at most 5 MiB. */
export const SCREENSHOT_TYPES = ['png', 'jpg', 'jpeg', 'webp']
export const SCREENSHOT_MAX_BYTES = 5 << 20
export const BODY_MAX = 4000

export interface FeedbackInput {
  page: string
  body: string
  screenshot?: File | null
}

/** Uploads the screenshot (if any), then sends the feedback with this build's revision. */
export async function sendFeedback({ page, body, screenshot }: FeedbackInput): Promise<void> {
  let file_id: string | undefined
  if (screenshot) file_id = (await uploadFile({ purpose: 'feedback_screenshot', file: screenshot })).id
  await api.post('/app/feedback', { page, body, app_sha: import.meta.env.VITE_REVISION || 'dev', file_id })
}

export interface FeedbackItem {
  id: string
  org_id: string
  org_name: string
  author_id: string
  author_name: string
  author_email: string
  page: string
  app_sha: string
  body: string
  /** The download route of the screenshot, or empty. */
  screenshot_url: string
  created_at: string
  handled_at: string | null
}

export type FeedbackStatus = 'open' | 'all'

interface FeedbackPage {
  feedback: FeedbackItem[]
  next_cursor: string
}

export const feedbackKeys = {
  all: ['admin', 'feedback'] as const,
  list: (status: FeedbackStatus) => ['admin', 'feedback', status] as const,
}

export const feedbackListQuery = (status: FeedbackStatus) =>
  infiniteQueryOptions({
    queryKey: feedbackKeys.list(status),
    queryFn: ({ pageParam, signal }) =>
      api.get<FeedbackPage>(`/app/admin/feedback?status=${status}${pageParam ? `&cursor=${encodeURIComponent(pageParam)}` : ''}`, { signal }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
  })

export async function setFeedbackHandled(qc: QueryClient, id: string, handled: boolean) {
  await api.put(`/app/admin/feedback/${encodeURIComponent(id)}/handled`, { handled })
  await qc.invalidateQueries({ queryKey: feedbackKeys.all })
}
