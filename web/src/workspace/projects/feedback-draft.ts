import type { ReportFeedbackStatus } from '../projects-api'

export interface FeedbackDraft {
  /** Empty until the professor chooses a verdict. */
  status: ReportFeedbackStatus | ''
  comment: string
}

export const EMPTY_FEEDBACK: FeedbackDraft = { status: '', comment: '' }
