// PhD yearly progress reports (M13-T03b): the card on the student and the
// professor PhD detail pages. The student submits and revises while
// "submitted"; the supervisor reviews; a co-supervisor reads and downloads.
// Spec: docs/specs/phd.md "Yearly progress reports (M13-T03a)".
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  MAX_PHD_REPORTS,
  MAX_PHD_REPORT_FILES,
  MAX_PHD_REPORT_TEXT,
  myPhdKeys,
  myPhdReportFileUrl,
  myPhdReportsQuery,
  phdReportError,
  phdReportFileUrl,
  phdReportsQuery,
  reviewPhdReport,
  submitPhdReport,
  updatePhdReport,
  uploadPhdReportFile,
  type PhdReport,
  type PhdReportFile,
  type PhdReportState,
} from '../workspace/phd-api'

const STATE_TONE: Record<PhdReportState, BadgeTone> = {
  submitted: 'accent',
  reviewed: 'success',
}

type StagedFile = Pick<PhdReportFile, 'id' | 'name' | 'size'>

/** The student's form: a new report, or the revision of `report`. */
function ReportForm({ phdId, report, onClose }: { phdId: string; report?: PhdReport; onClose: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const testId = report ? `student-phd-report-edit-${report.id}` : 'student-phd-report-create'

  // The report as it was when the form opened: only what the student changed is sent.
  const [initial] = useState(report)
  const [year, setYear] = useState('')
  const [summary, setSummary] = useState(report?.summary_md ?? '')
  const [files, setFiles] = useState<StagedFile[]>(report?.files ?? [])
  const [uploadPct, setUploadPct] = useState(0)

  const upload = useMutation({
    mutationFn: (file: File) => uploadPhdReportFile(file, (sent) => setUploadPct(Math.round(sent * 100))),
    onSuccess: (f) => setFiles((prev) => [...prev, f]),
  })

  const save = useMutation({
    mutationFn: () => {
      const ids = files.map((f) => f.id)
      if (!initial) return submitPhdReport(qc, phdId, { year_label: year.trim(), summary_md: summary, file_ids: ids })
      const sameFiles = ids.join() === initial.files.map((f) => f.id).join()
      return updatePhdReport(qc, phdId, initial.id, {
        summary_md: summary === initial.summary_md ? undefined : summary,
        file_ids: sameFiles ? undefined : ids,
      })
    },
    onSuccess: () => {
      toast.push({ kind: 'success', message: t(initial ? 'phd.reports.saved' : 'phd.reports.submitted') })
      onClose()
    },
    onError: (err) => {
      // Reviewed meanwhile: show the review behind the form.
      if (isApiError(err) && err.code === 'report_reviewed') void qc.invalidateQueries({ queryKey: myPhdKeys.reports(phdId) })
    },
  })

  const err = save.isError ? phdReportError(save.error) : null
  const ready = summary.trim() !== '' && (initial !== undefined || year.trim() !== '') && !upload.isPending

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }

  return (
    <form
      data-testid={`${testId}-form`}
      noValidate
      onSubmit={onSubmit}
      className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
    >
      {!initial && (
        <Input
          testId={`${testId}-year`}
          label={t('phd.reports.yearLabel')}
          hint={t('phd.reports.yearHint')}
          dir="ltr"
          maxLength={9}
          value={year}
          error={err?.field === 'year_label' ? t(err.key) : undefined}
          onChange={(e) => setYear(e.target.value)}
        />
      )}
      <Textarea
        testId={`${testId}-summary`}
        label={t('phd.reports.summaryLabel')}
        dir="auto"
        rows={5}
        maxLength={MAX_PHD_REPORT_TEXT}
        value={summary}
        error={err?.field === 'summary_md' ? t(err.key) : undefined}
        onChange={(e) => setSummary(e.target.value)}
      />

      <div data-testid={`${testId}-files`} className="flex flex-col gap-2">
        <span data-testid={`${testId}-files-label`} className="text-body-sm font-medium text-fg">
          {t('phd.reports.filesLabel')}
        </span>
        {files.length > 0 && (
          <ul data-testid={`${testId}-staged`} className="flex flex-col gap-1.5">
            {files.map((f) => (
              <li
                key={f.id}
                data-testid={`${testId}-staged-file-${f.id}`}
                className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface px-3 py-1.5 text-body-sm"
              >
                <span data-testid={`${testId}-staged-name-${f.id}`} dir="auto" className="min-w-0 flex-1 truncate text-fg">
                  {f.name} ({formatBytes(fmt, f.size)})
                </span>
                <Button
                  testId={`${testId}-staged-remove-${f.id}`}
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={save.isPending}
                  onClick={() => setFiles((prev) => prev.filter((x) => x.id !== f.id))}
                >
                  {t('phd.reports.removeFile')}
                </Button>
              </li>
            ))}
          </ul>
        )}
        {files.length < MAX_PHD_REPORT_FILES && (
          <label data-testid={`${testId}-add-file`} className="flex flex-col gap-1 text-body-sm text-fg-secondary">
            <span data-testid={`${testId}-add-file-text`}>
              {t('phd.reports.addFile', { count: files.length, max: MAX_PHD_REPORT_FILES })}
            </span>
            <input
              data-testid={`${testId}-file-input`}
              type="file"
              accept=".pdf,.docx"
              disabled={upload.isPending || save.isPending}
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (!f) return
                setUploadPct(0)
                upload.mutate(f)
              }}
              className="text-body-sm"
            />
          </label>
        )}
        {upload.isPending && (
          <p data-testid={`${testId}-upload-progress`} className="text-caption tabular-nums text-fg-muted">
            {t('phd.reports.uploading', { pct: uploadPct })}
          </p>
        )}
        {upload.isError && <FormError testId={`${testId}-upload-error`} message={t(phdReportError(upload.error).key)} />}
      </div>

      {err && (err.field === null || err.field === 'file_ids') && (
        <FormError testId={`${testId}-error`} message={t(err.key)} />
      )}

      <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center justify-end gap-2">
        <Button testId={`${testId}-cancel`} type="button" variant="ghost" size="sm" onClick={onClose}>
          {t('phd.reports.cancel')}
        </Button>
        <Button testId={`${testId}-submit`} type="submit" variant="primary" size="sm" disabled={!ready} loading={save.isPending}>
          {t(initial ? 'phd.reports.save' : 'phd.reports.submit')}
        </Button>
      </div>
    </form>
  )
}

/** The supervisor's review: a first review, or a new note on a reviewed report. */
function ReviewForm({ phdId, report, onClose }: { phdId: string; report: PhdReport; onClose?: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState(report.reviewer_note_md)
  const testId = `phd-report-review-${report.id}`

  const review = useMutation({
    mutationFn: () => reviewPhdReport(qc, phdId, report.id, note),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.reports.reviewSaved') })
      onClose?.()
    },
  })
  const err = review.isError ? phdReportError(review.error) : null

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!review.isPending) review.mutate()
  }

  return (
    <form data-testid={`${testId}-form`} noValidate onSubmit={onSubmit} className="flex flex-col gap-2">
      <Textarea
        testId={`${testId}-note`}
        label={t('phd.reports.noteLabel')}
        dir="auto"
        rows={3}
        maxLength={MAX_PHD_REPORT_TEXT}
        value={note}
        error={err?.field === 'reviewer_note_md' ? t(err.key) : undefined}
        onChange={(e) => setNote(e.target.value)}
      />
      {err && err.field === null && <FormError testId={`${testId}-error`} message={t(err.key)} />}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center justify-end gap-2">
        {onClose && (
          <Button testId={`${testId}-cancel`} type="button" variant="ghost" size="sm" onClick={onClose}>
            {t('phd.reports.cancel')}
          </Button>
        )}
        <Button testId={`${testId}-submit`} type="submit" variant="secondary" size="sm" loading={review.isPending}>
          {t(report.state === 'reviewed' ? 'phd.reports.saveNote' : 'phd.reports.review')}
        </Button>
      </div>
    </form>
  )
}

/** One report as everybody reads it; `prefix` keeps the testids per app. */
function ReportItem({
  prefix,
  report,
  fileUrl,
  action,
  editor,
  children,
}: {
  prefix: string
  report: PhdReport
  fileUrl: (fileId: string) => string
  action?: ReactNode
  /** Takes the place of the report's text and files while it is revised. */
  editor?: ReactNode
  children?: ReactNode
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = report.id

  return (
    <li data-testid={`${prefix}-${id}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
      <div data-testid={`${prefix}-head-${id}`} className="flex flex-wrap items-center gap-2">
        <h3 data-testid={`${prefix}-year-${id}`} dir="ltr" className="font-medium tabular-nums text-fg">
          {report.year_label}
        </h3>
        <StatusPill testId={`${prefix}-state-${id}`} tone={STATE_TONE[report.state]}>
          {t(`phd.reports.state.${report.state}`)}
        </StatusPill>
        <span data-testid={`${prefix}-date-${id}`} className="text-caption tabular-nums text-fg-muted">
          {t('phd.reports.submittedOn', { date: fmt.dateTime(report.created_at, 'short') })}
        </span>
        {action && (
          <div data-testid={`${prefix}-head-action-${id}`} className="ms-auto">
            {action}
          </div>
        )}
      </div>

      {editor ?? (
        <>
          <p data-testid={`${prefix}-summary-${id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg-secondary">
            {report.summary_md}
          </p>
          {report.files.length > 0 && (
            <ul data-testid={`${prefix}-files-${id}`} className="flex flex-wrap gap-2">
              {report.files.map((f) => (
                <li key={f.id} data-testid={`${prefix}-file-${id}-${f.id}`}>
                  <a
                    data-testid={`${prefix}-file-link-${id}-${f.id}`}
                    href={fileUrl(f.id)}
                    target="_blank"
                    rel="noreferrer"
                    dir="auto"
                    className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-muted px-2.5 py-1 text-caption font-medium text-link hover:border-border-strong hover:text-link-hover"
                  >
                    <span data-testid={`${prefix}-file-name-${id}-${f.id}`}>{f.name}</span>
                    <span data-testid={`${prefix}-file-size-${id}-${f.id}`} className="tabular-nums text-fg-muted">
                      ({formatBytes(fmt, f.size)})
                    </span>
                  </a>
                </li>
              ))}
            </ul>
          )}
        </>
      )}

      {report.state === 'reviewed' && (
        <div data-testid={`${prefix}-review-${id}`} className="space-y-1 border-s-2 border-border ps-3">
          {report.reviewed_at && (
            <p data-testid={`${prefix}-reviewer-${id}`} className="text-caption tabular-nums text-fg-muted">
              {t('phd.reports.reviewedBy', { name: report.reviewer_name, date: fmt.dateTime(report.reviewed_at, 'short') })}
            </p>
          )}
          {report.reviewer_note_md && (
            <>
              <p data-testid={`${prefix}-note-title-${id}`} className="text-caption font-medium text-fg">
                {t('phd.reports.noteTitle')}
              </p>
              <p data-testid={`${prefix}-note-${id}`} dir="auto" className="whitespace-pre-wrap text-body-sm text-fg">
                {report.reviewer_note_md}
              </p>
            </>
          )}
        </div>
      )}

      {children}
    </li>
  )
}

function CountBadge({ testId, count }: { testId: string; count: number }) {
  const { t } = useI18n()
  return (
    <Badge testId={testId} tone="neutral">
      {t('phd.reports.count', { count, max: MAX_PHD_REPORTS })}
    </Badge>
  )
}

export function StudentPhdReportsCard({ phdId, readOnly }: { phdId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const list = useQuery(myPhdReportsQuery(phdId))
  const reports = list.data ?? []
  const [creating, setCreating] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const atLimit = reports.length >= MAX_PHD_REPORTS

  return (
    <Card testId="student-phd-reports-card" as="section">
      <CardHeader
        testId="student-phd-reports-header"
        title={t('phd.reports.title')}
        action={
          <div data-testid="student-phd-reports-header-actions" className="flex items-center gap-2">
            <CountBadge testId="student-phd-reports-count" count={reports.length} />
            {!readOnly && !atLimit && !creating && list.isSuccess && (
              <Button testId="student-phd-report-new" variant="secondary" size="sm" icon="plus" onClick={() => setCreating(true)}>
                {t('phd.reports.new')}
              </Button>
            )}
          </div>
        }
        className="mb-3"
      />

      {!readOnly && atLimit && (
        <div data-testid="student-phd-reports-limit-wrap" className="mb-4">
          <InfoBanner testId="student-phd-reports-limit" tone="warning" live="none">
            {t('phd.reports.limitReached')}
          </InfoBanner>
        </div>
      )}

      {!readOnly && creating && (
        <div data-testid="student-phd-report-create-wrap" className="mb-4">
          <ReportForm phdId={phdId} onClose={() => setCreating(false)} />
        </div>
      )}

      {list.isPending ? (
        <SkeletonText testId="student-phd-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-phd-reports-error" message={t(phdReportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="student-phd-reports-empty" className="text-body-sm text-fg-muted">
          {t('phd.reports.empty')}
        </p>
      ) : (
        <ul data-testid="student-phd-reports-list" className="divide-y divide-divider">
          {reports.map((r) => {
            const editing = !readOnly && editingId === r.id
            return (
              <ReportItem
                key={r.id}
                prefix="student-phd-report"
                report={r}
                fileUrl={(fileId) => myPhdReportFileUrl(phdId, fileId)}
                action={
                  !readOnly && !editing && r.state === 'submitted' ? (
                    <Button testId={`student-phd-report-edit-toggle-${r.id}`} variant="ghost" size="sm" onClick={() => setEditingId(r.id)}>
                      {t('phd.reports.edit')}
                    </Button>
                  ) : undefined
                }
                editor={editing ? <ReportForm phdId={phdId} report={r} onClose={() => setEditingId(null)} /> : undefined}
              />
            )
          })}
        </ul>
      )}
    </Card>
  )
}

/** `readOnly`: a co-supervisor, an archived or read-only record, or impersonation. */
export function PhdReportsCard({ phdId, readOnly }: { phdId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const list = useQuery(phdReportsQuery(phdId))
  const reports = list.data ?? []
  const [editingId, setEditingId] = useState<string | null>(null)

  return (
    <Card testId="phd-reports-card" as="section">
      <CardHeader
        testId="phd-reports-header"
        title={t('phd.reports.title')}
        action={<CountBadge testId="phd-reports-count" count={reports.length} />}
        className="mb-3"
      />

      {list.isPending ? (
        <SkeletonText testId="phd-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="phd-reports-error" message={t(phdReportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="phd-reports-empty" className="text-body-sm text-fg-muted">
          {t('phd.reports.empty')}
        </p>
      ) : (
        <ul data-testid="phd-reports-list" className="divide-y divide-divider">
          {reports.map((r) => {
            const editing = !readOnly && editingId === r.id
            return (
              <ReportItem
                key={r.id}
                prefix="phd-report"
                report={r}
                fileUrl={(fileId) => phdReportFileUrl(phdId, fileId)}
                action={
                  !readOnly && !editing && r.state === 'reviewed' ? (
                    <Button testId={`phd-report-note-edit-${r.id}`} variant="ghost" size="sm" onClick={() => setEditingId(r.id)}>
                      {t('phd.reports.editNote')}
                    </Button>
                  ) : undefined
                }
              >
                {!readOnly && r.state === 'submitted' && <ReviewForm phdId={phdId} report={r} />}
                {editing && r.state === 'reviewed' && <ReviewForm phdId={phdId} report={r} onClose={() => setEditingId(null)} />}
              </ReportItem>
            )
          })}
        </ul>
      )}
    </Card>
  )
}
