// The state of the grading screen's copy (UX9-T05): the view of each student
// (version, file, page, zoom, the annotation being written) and what the
// screen derives from it (the version's files, the PDF open, its annotations
// past the document's last page hidden). Components: SubmissionReview.tsx.
import { useQuery } from '@tanstack/react-query'
import type { useI18n } from '../i18n/i18n-context'
import { annotationsQuery, submissionQuery, type Annotation, type GradingRow, type SubmittedFile } from './assignments-api'
import type { PaneRect } from './PdfPane'

export interface ReviewView {
  /** The version shown; null: the latest. */
  rev: number | null
  fileId: string | null
  page: number
  zoom: number
  /** The page count of each PDF, once read. */
  pages: Record<string, number>
  /** The annotation open for editing. */
  selected: string | null
  /** The annotation being written (not stored yet). */
  draft: (PaneRect & { page: number }) | null
  /** PDFs that could not be drawn. */
  failed: Record<string, true>
}

export const EMPTY_VIEW: ReviewView = { rev: null, fileId: null, page: 1, zoom: 1, pages: {}, selected: null, draft: null, failed: {} }

export interface ReviewCtx {
  classId: string
  assignmentId: string
  /** An archived class, or one not read yet: annotations are read, not written. */
  readOnly: boolean
  view: ReviewView
  patch: (p: Partial<ReviewView> | ((v: ReviewView) => Partial<ReviewView>)) => void
}

export const ZOOMS = [0.75, 1, 1.25, 1.5, 2]
export const isPdf = (f: SubmittedFile) => f.mime === 'application/pdf'

/** "+1 h 52": a lateness in minutes as people say it. */
export function lateDuration(t: ReturnType<typeof useI18n>['t'], minutes: number): string {
  if (minutes < 60) return t('grader.duration.min', { m: minutes })
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h < 24) return t('grader.duration.hm', { h, m: String(m).padStart(2, '0') })
  return t('grader.duration.dh', { d: Math.floor(h / 24), h: h % 24 })
}

/** What the screen shows of a student's copy: the version, its files, the PDF open and its annotations (past the document's last page: hidden). */
export function useReview(row: GradingRow, ctx: ReviewCtx) {
  const { classId, assignmentId, view } = ctx
  const sub = row.submission
  const revs = useQuery({ ...submissionQuery(classId, assignmentId, sub?.id ?? ''), enabled: sub !== null && sub.rev > 1 })
  const latest = sub?.rev ?? 0
  const rev = view.rev !== null && view.rev <= latest ? view.rev : latest
  const content = !sub ? null : rev === sub.rev ? { text_md: sub.text_md, files: sub.files } : (revs.data?.revisions.find((r) => r.rev === rev) ?? null)
  const files = content?.files ?? []
  const file = files.find((f) => f.id === view.fileId) ?? files.find(isPdf) ?? files[0] ?? null
  const pdf = file && isPdf(file) ? file : null
  const notes = useQuery({ ...annotationsQuery(classId, assignmentId, sub?.id ?? '', rev), enabled: sub !== null && pdf !== null })
  const numPages = pdf ? view.pages[pdf.id] : undefined
  const shown: Annotation[] = pdf && numPages ? (notes.data?.annotations ?? []).filter((a) => a.file_id === pdf.id && a.page <= numPages) : []
  const versions = revs.data?.revisions ?? []
  return { sub, latest, rev, content, files, file, pdf, numPages, shown, versions, notes }
}
export type Review = ReturnType<typeof useReview>

