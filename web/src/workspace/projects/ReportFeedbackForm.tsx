// The professor's feedback on one report version. The draft is the caller's,
// so it stays while the form is closed.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { Button } from '../../ui/Button'
import { Select } from '../../ui/Select'
import { Textarea } from '../../ui/Textarea'
import { useToast } from '../../ui/toast-context'
import {
  FEEDBACK_STATUSES,
  MAX_REPORT_FEEDBACK_COMMENT,
  postProjectReportFeedback,
  reportFeedbackError,
  type ProjectReport,
  type ReportFeedbackStatus,
} from '../projects-api'
import type { FeedbackDraft } from './feedback-draft'

export function ReportFeedbackForm({
  projectId,
  report,
  draft,
  onDraft,
  onSaved,
  onCancel,
}: {
  projectId: string
  report: ProjectReport
  draft: FeedbackDraft
  onDraft: (next: FeedbackDraft) => void
  onSaved: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const { status, comment } = draft
  const [statusError, setStatusError] = useState<string | null>(null)
  const [clientError, setClientError] = useState<string | null>(null)
  const select = useRef<HTMLSelectElement>(null)
  useEffect(() => select.current?.focus(), [])

  const mutation = useMutation({
    mutationFn: (verdict: ReportFeedbackStatus) =>
      postProjectReportFeedback(qc, projectId, report.id, {
        status: verdict,
        comment_md: comment.trim() ? comment : undefined,
      }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.reports.feedback.saved') })
      onSaved()
    },
  })

  const err = mutation.isError ? reportFeedbackError(mutation.error) : null

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (mutation.isPending) return
    if (status === '') {
      setStatusError(t('projects.reports.feedback.error.statusRequired'))
      return
    }
    if (status === 'commented' && comment.trim() === '') {
      setClientError(t('projects.reports.feedback.error.commentRequired'))
      return
    }
    setClientError(null)
    mutation.mutate(status)
  }

  return (
    <form
      data-testid={`project-report-feedback-form-${report.id}`}
      noValidate
      onSubmit={onSubmit}
      className="mt-2 flex flex-col gap-2.5 rounded-lg border border-border bg-surface-muted p-3"
    >
      <div
        data-testid={`project-report-feedback-form-fields-${report.id}`}
        className="grid gap-2.5 sm:grid-cols-[minmax(10rem,14rem)_1fr]"
      >
        <Select
          ref={select}
          testId={`project-report-feedback-status-select-${report.id}`}
          label={t('projects.reports.feedback.statusLabel')}
          placeholder={t('projects.reports.feedback.statusPlaceholder')}
          value={status}
          options={FEEDBACK_STATUSES.map((s) => ({ value: s, label: t(`projects.reports.feedback.status.${s}`) }))}
          error={statusError ?? (err?.field === 'status' ? t(err.key) : undefined)}
          onChange={(e) => {
            onDraft({ status: e.target.value as ReportFeedbackStatus | '', comment })
            setStatusError(null)
            setClientError(null)
            if (mutation.isError) mutation.reset()
          }}
        />
        <Textarea
          testId={`project-report-feedback-comment-input-${report.id}`}
          label={
            status === 'commented'
              ? t('projects.reports.feedback.commentRequiredLabel')
              : t('projects.reports.feedback.commentLabel')
          }
          placeholder={t('projects.reports.feedback.commentPlaceholder')}
          dir="auto"
          rows={2}
          maxLength={MAX_REPORT_FEEDBACK_COMMENT}
          value={comment}
          error={clientError ?? (err?.field === 'comment_md' ? t(err.key) : undefined)}
          onChange={(e) => {
            onDraft({ status, comment: e.target.value })
            if (clientError) setClientError(null)
            if (mutation.isError) mutation.reset()
          }}
        />
      </div>
      {err && err.field === null && (
        <FormError testId={`project-report-feedback-error-${report.id}`} message={t(err.key)} />
      )}
      <div data-testid={`project-report-feedback-form-actions-${report.id}`} className="flex justify-end gap-2">
        <Button testId={`project-report-feedback-cancel-${report.id}`} variant="ghost" size="sm" onClick={onCancel}>
          {t('projects.cancel')}
        </Button>
        <Button
          testId={`project-report-feedback-submit-${report.id}`}
          type="submit"
          variant="secondary"
          size="sm"
          loading={mutation.isPending}
        >
          {t('projects.reports.feedback.submit')}
        </Button>
      </div>
    </form>
  )
}
