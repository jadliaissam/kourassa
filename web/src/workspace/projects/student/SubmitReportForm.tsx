// A new report version: a note and 1 to 5 files, several chosen at once if
// wished. Cancel drops the draft and stops an upload in progress.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../../../admin/period-ui'
import type { FileView } from '../../../api/files'
import { formatBytes } from '../../../i18n/format'
import { useI18n } from '../../../i18n/i18n-context'
import { useFormat } from '../../../i18n/time-zone'
import { Button } from '../../../ui/Button'
import { Textarea } from '../../../ui/Textarea'
import { useToast } from '../../../ui/toast-context'
import {
  MAX_PROJECT_REPORT_FILES,
  MAX_PROJECT_REPORT_NOTE,
  reportError,
  submitProjectReport,
  uploadProjectReportFile,
} from '../../projects-api'

export function SubmitReportForm({ projectId, onClose }: { projectId: string; onClose: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState('')
  const [files, setFiles] = useState<FileView[]>([])
  const [progress, setProgress] = useState<{ name: string; pct: number } | null>(null)
  const [failed, setFailed] = useState<{ name: string; error: unknown }[]>([])
  const [tooMany, setTooMany] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const abort = useRef<AbortController | null>(null)

  useEffect(() => {
    inputRef.current?.focus()
    return () => abort.current?.abort()
  }, [])

  // One file after the other; a refused one does not stop the next ones.
  const upload = useMutation({
    mutationFn: async (batch: File[]) => {
      const controller = new AbortController()
      abort.current = controller
      const { signal } = controller
      for (const file of batch) {
        if (signal.aborted) return
        setProgress({ name: file.name, pct: 0 })
        try {
          const uploaded = await uploadProjectReportFile(file, signal, (sent) => setProgress({ name: file.name, pct: Math.round(sent * 100) }))
          setFiles((prev) => [...prev, uploaded])
        } catch (error) {
          if (!signal.aborted) setFailed((prev) => [...prev, { name: file.name, error }])
        }
      }
    },
    onSettled: () => setProgress(null),
  })

  const submit = useMutation({
    mutationFn: () => submitProjectReport(qc, projectId, { note_md: note.trim() ? note : undefined, file_ids: files.map((f) => f.id) }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.reports.submitted') })
      onClose()
    },
  })
  const submitErr = submit.isError ? reportError(submit.error) : null

  const choose = (chosen: File[]) => {
    if (chosen.length === 0) return
    const room = MAX_PROJECT_REPORT_FILES - files.length
    setTooMany(chosen.length > room)
    setFailed([])
    upload.mutate(chosen.slice(0, room))
  }

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!submit.isPending && !upload.isPending && files.length > 0) submit.mutate()
  }

  return (
    <form data-testid="student-project-report-form" noValidate onSubmit={onSubmit} className="mb-4 flex flex-col gap-3 border-b border-divider pb-4">
      <div data-testid="student-project-report-files-section" className="flex flex-col gap-2">
        <span data-testid="student-project-report-files-label" className="text-body-sm font-medium text-fg">
          {t('projects.reports.filesLabel')}
        </span>
        {files.length > 0 && (
          <ul data-testid="student-project-report-staged-files" className="flex flex-col gap-1.5">
            {files.map((f) => (
              <li
                key={f.id}
                data-testid={`student-project-report-staged-file-${f.id}`}
                className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-muted px-3 py-1.5 text-body-sm"
              >
                <span data-testid={`student-project-report-staged-file-name-${f.id}`} dir="auto" className="min-w-0 flex-1 truncate text-fg">
                  {f.name} ({formatBytes(fmt, f.size)})
                </span>
                <Button
                  testId={`student-project-report-staged-file-remove-${f.id}`}
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={submit.isPending}
                  onClick={() => {
                    setTooMany(false)
                    setFiles((prev) => prev.filter((x) => x.id !== f.id))
                  }}
                >
                  {t('projects.reports.removeFile')}
                </Button>
              </li>
            ))}
          </ul>
        )}

        {files.length < MAX_PROJECT_REPORT_FILES ? (
          <label data-testid="student-project-report-add-file-label" className="flex flex-col gap-1 text-body-sm text-fg-secondary">
            <span data-testid="student-project-report-add-file-text">{t('projects.reports.addFiles')}</span>
            <input
              ref={inputRef}
              data-testid="student-project-report-file-input"
              type="file"
              multiple
              disabled={upload.isPending || submit.isPending}
              onChange={(e) => {
                // Copied before the reset, which empties the list.
                const chosen = Array.from(e.target.files ?? [])
                e.target.value = ''
                choose(chosen)
              }}
              className="max-w-full text-body-sm"
            />
          </label>
        ) : (
          <p data-testid="student-project-report-files-max" className="text-caption text-fg-muted">
            {t('projects.reports.filesMax', { max: MAX_PROJECT_REPORT_FILES })}
          </p>
        )}

        {tooMany && (
          <p data-testid="student-project-report-too-many" role="status" className="text-caption text-warning-fg">
            {t('projects.reports.tooManyFiles', { max: MAX_PROJECT_REPORT_FILES })}
          </p>
        )}

        {progress && (
          <p data-testid="student-project-report-upload-progress" className="text-caption break-all text-fg-muted tabular-nums">
            <bdi data-testid="student-project-report-upload-name">{progress.name}</bdi>{' '}
            {t('projects.reports.uploading', { pct: progress.pct })}
          </p>
        )}

        {failed.map((f, i) => (
          <FormError
            key={i}
            testId={`student-project-report-upload-error-${i}`}
            message={t('projects.reports.uploadFailed', { name: f.name, error: t(reportError(f.error).key) })}
          />
        ))}
      </div>

      <Textarea
        testId="student-project-report-note"
        label={t('projects.reports.noteLabel')}
        placeholder={t('projects.reports.notePlaceholder')}
        dir="auto"
        rows={3}
        maxLength={MAX_PROJECT_REPORT_NOTE}
        value={note}
        error={submitErr?.field === 'note_md' ? t(submitErr.key) : undefined}
        onChange={(e) => setNote(e.target.value)}
      />

      {submitErr && submitErr.field !== 'note_md' && <FormError testId="student-project-report-submit-error" message={t(submitErr.key)} />}

      <div data-testid="student-project-report-form-actions" className="flex flex-wrap items-center gap-2">
        <Button
          testId="student-project-report-submit"
          type="submit"
          variant="primary"
          size="sm"
          loading={submit.isPending}
          disabled={files.length === 0 || upload.isPending}
        >
          {t('projects.reports.submit')}
        </Button>
        <Button testId="student-project-report-cancel" type="button" variant="ghost" size="sm" disabled={submit.isPending} onClick={onClose}>
          {t('projects.cancel')}
        </Button>
      </div>
    </form>
  )
}
