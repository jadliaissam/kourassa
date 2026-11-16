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

export const PAGE_MAX = 500

export interface FeedbackInput {
  page: string
  body: string
  /** An uploaded screenshot's id (`uploadScreenshot`), kept across retries. */
  fileId?: string
}

/** Uploads a screenshot; its id is then sent with the feedback. */
export async function uploadScreenshot(file: File): Promise<string> {
  return (await uploadFile({ purpose: 'feedback_screenshot', file })).id
}

/** Sends the feedback with this build's revision (the page cut to the server's 500 characters). */
export async function sendFeedback({ page, body, fileId }: FeedbackInput): Promise<void> {
  await api.post('/app/feedback', { page: page.slice(0, PAGE_MAX), body, app_sha: import.meta.env.VITE_REVISION || 'dev', file_id: fileId })
}

export interface FeedbackItem {
  id: string
  org_id: string
  org_name: string
  /** The org's IANA zone (M7-T09): the dates are shown in it. */
  org_timezone: string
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
