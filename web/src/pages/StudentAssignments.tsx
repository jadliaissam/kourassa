// A student's assignments on their class page (M5-T02a): the open ones,
// by due date; each opens its instructions and the student's submission:
// text and files (any type, under 10 MB, at most 5), saved as a new
// revision until the due date. After a 409 submission_changed (another
// device), the draft stays and the stored submission is shown above it.
import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import {
  changedSubmission,
  endsAt,
  saveSubmission,
  SUBMISSION_ERRORS,
  SUBMISSION_FILE_BYTES,
  SUBMISSION_FILES_MAX,
  SUBMISSION_TEXT_MAX,
  uploadSubmissionFile,
  type MyAssignment,
  type MySubmittedFile,
} from '../auth/student-assignments-api'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { useNow } from '../ui/useNow'

const Markdown = lazy(() => import('../markdown/Markdown'))

/** The page reads the list with the rest of its content (no layout shift) and hands it here. */
export function AssignmentsCard({ classId, data: list, readOnly }: { classId: string; data: UseQueryResult<MyAssignment[]>; readOnly: boolean }) {
  const { t } = useI18n()
  const [open, setOpen] = useState<string | null>(null)
  if (list.isPending || list.isError || list.data.length === 0) return null
  return (
    <Card testId="student-assignments" as="section" aria-labelledby="student-assignments-title" padding="none">
      <h2 id="student-assignments-title" data-testid="student-assignments-title" className="px-4 py-3 text-heading text-fg md:px-4.5">
        {t('assignments.studentTitle')}
      </h2>
      <ul data-testid="student-assignments-list">
        {list.data.map((a) => (
          <Item key={a.id} classId={classId} a={a} open={open === a.id} onToggle={() => setOpen(open === a.id ? null : a.id)} readOnly={readOnly} />
        ))}
      </ul>
    </Card>
  )
}

function Item({ classId, a, open, onToggle, readOnly }: { classId: string; a: MyAssignment; open: boolean; onToggle: () => void; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `student-assignment-${a.id}`
  // Re-rendered at the due date, or at the end of the student's extension (M5-T02c): the form closes on time.
  const end = endsAt(a)
  const now = useNow([end])
  const closed = end !== null && Date.parse(end) <= now
  const extended = !closed && end !== null && end !== a.closes_at
  return (
    <li data-testid={id} className="flex flex-col gap-3 border-t border-divider px-4 py-3 md:px-4.5">
      <button data-testid={`${id}-toggle`} type="button" aria-expanded={open} onClick={onToggle} className="flex w-full flex-wrap rounded-lg focus-visible:outline-2 focus-visible:outline-accent items-center gap-x-3 gap-y-1 text-start">
        <span data-testid={`${id}-title`} dir="auto" className="min-w-0 flex-1 text-heading text-fg">
          {a.title}
        </span>
        {a.submission ? (
          <Badge testId={`${id}-done`} tone="success">
            {t('assignments.submitted')}
          </Badge>
        ) : (
          <Badge testId={`${id}-todo`} tone={closed ? 'neutral' : 'warning'}>
            {t(closed ? 'assignments.missed' : 'assignments.toDo')}
          </Badge>
        )}
        {a.closes_at && (
          <span data-testid={`${id}-due`} className="text-xs text-fg-muted">
            {t('assignments.dueOn', { date: fmt.dateTime(a.closes_at, 'short') })}
          </span>
        )}
      </button>
      {extended && (
        <p data-testid={`${id}-extension`} className="rounded-lg bg-success-subtle px-3 py-2 text-sm text-success-fg">
          {t('assignments.extension.notice', { date: fmt.dateTime(end, 'short') })}
        </p>
      )}
      {open && (
        <>
          {a.body_md !== '' && (
            <Suspense fallback={<SkeletonText testId={`${id}-body-loading`} lines={3} />}>
              <Markdown testId={`${id}-body`} source={a.body_md} />
            </Suspense>
          )}
          {/* Keyed on the assignment, not its revision: a refetch never replaces a draft. */}
          <SubmissionForm key={a.id} classId={classId} a={a} disabled={closed || readOnly} />
        </>
      )}
    </li>
  )
}

function SubmissionForm({ classId, a, disabled }: { classId: string; a: MyAssignment; disabled: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const id = `student-assignment-${a.id}-form`
  const [text, setText] = useState(a.submission?.text_md ?? '')
  const [files, setFiles] = useState<MySubmittedFile[]>(a.submission?.files ?? [])
  // The revision the draft was edited from: after a conflict, the stored one (the next save replaces it).
  const [base, setBase] = useState(a.submission?.rev ?? 0)
  const [stored, setStored] = useState<{ text: string } | null>(null)
  const [tooLarge, setTooLarge] = useState(false)
  const upload = useMutation({ mutationFn: (f: File) => uploadSubmissionFile(f), onSuccess: (f) => setFiles((list) => [...list, { ...f, url: `/app/files/${f.id}` }]) })
  const save = useMutation({
    mutationFn: () => saveSubmission(qc, classId, a.id, { rev: base, text_md: text, file_ids: files.map((f) => f.id) }),
    onSuccess: (s) => {
      // The stored submission is now the student's own: the form follows it.
      setBase(s.rev)
      setText(s.text_md)
      setFiles(s.files)
      setStored(null)
      toast.push({ kind: 'success', message: t('assignments.saved') })
    },
    onError: (err) => {
      const cur = changedSubmission(err)
      if (cur !== undefined) {
        setBase(cur?.rev ?? 0)
        setStored(cur ? { text: cur.text_md } : null)
      }
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!save.isPending && !upload.isPending) save.mutate()
  }
  if (disabled) {
    return a.submission ? (
      <div data-testid={`${id}-readonly`} className="flex flex-col gap-1 text-sm">
        {a.submission.text_md && (
          <p data-testid={`${id}-readonly-text`} dir="auto" className="whitespace-pre-wrap">
            {a.submission.text_md}
          </p>
        )}
        {a.submission.files.map((f) => (
          <a key={f.id} data-testid={`${id}-readonly-file-${f.id}`} href={f.url} target="_blank" rel="noreferrer" dir="auto" className="font-medium text-accent hover:underline">
            {f.name}
          </a>
        ))}
      </div>
    ) : (
      <p data-testid={`${id}-none`} className="text-sm text-fg-muted">
        {t('assignments.noSubmission')}
      </p>
    )
  }
  return (
    <form data-testid={id} noValidate onSubmit={submit} className="flex flex-col gap-3">
      {stored && (
        <div data-testid={`${id}-stored`} className="rounded-lg bg-warning-subtle p-3 text-sm text-warning-fg">
          <p data-testid={`${id}-stored-note`}>{t('assignments.changedNote')}</p>
          <p data-testid={`${id}-stored-text`} dir="auto" className="mt-1 whitespace-pre-wrap">
            {stored.text}
          </p>
        </div>
      )}
      <Textarea testId={`${id}-text`} label={t('assignments.yourText')} dir="auto" rows={6} maxLength={SUBMISSION_TEXT_MAX} value={text} onChange={(e) => setText(e.target.value)} />
      <ul data-testid={`${id}-files`} className="flex flex-col gap-1">
        {files.map((f) => (
          <li key={f.id} data-testid={`${id}-file-${f.id}`} className="flex items-center gap-2 text-sm">
            <span data-testid={`${id}-file-${f.id}-name`} dir="auto" className="min-w-0 flex-1 truncate">
              {f.name} ({formatBytes(fmt, f.size)})
            </span>
            <Button testId={`${id}-file-${f.id}-remove`} variant="ghost" size="sm" onClick={() => setFiles((list) => list.filter((x) => x.id !== f.id))}>
              {t('assignments.removeFile')}
            </Button>
          </li>
        ))}
      </ul>
      {files.length < SUBMISSION_FILES_MAX && (
        <label data-testid={`${id}-add-field`} className="flex flex-col gap-1 text-sm font-medium">
          {t('assignments.addFile')}
          <input
            data-testid={`${id}-add`}
            type="file"
            disabled={upload.isPending}
            onChange={(e) => {
              const f = e.target.files?.[0]
              e.target.value = ''
              if (!f) return
              setTooLarge(f.size > SUBMISSION_FILE_BYTES)
              if (f.size <= SUBMISSION_FILE_BYTES) upload.mutate(f)
            }}
            className="text-sm"
          />
        </label>
      )}
      {tooLarge && <FormError testId={`${id}-too-large`} message={t('assignments.error.tooLarge')} />}
      {upload.isError && <FormError testId={`${id}-upload-error`} message={t(errorMessageKey(upload.error, SUBMISSION_ERRORS))} />}
      {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, SUBMISSION_ERRORS))} />}
      <div data-testid={`${id}-actions`} className="flex flex-wrap items-center gap-3">
        <Button testId={`${id}-save`} type="submit" loading={save.isPending} disabled={upload.isPending || (text.trim() === '' && files.length === 0)}>
          {t('assignments.submit')}
        </Button>
        {a.submission && (
          <span data-testid={`${id}-meta`} className="text-xs text-fg-muted">
            {t('assignments.lastSaved', { date: fmt.dateTime(a.submission.updated_at, 'short') })}
          </span>
        )}
      </div>
    </form>
  )
}
