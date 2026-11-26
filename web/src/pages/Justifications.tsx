import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import {
  decideJustification,
  DECISION_NOTE_MAX,
  JUSTIFICATION_MAX_BYTES,
  JUSTIFICATION_NOTE_MAX,
  JUSTIFICATION_TYPES,
  justificationsQuery,
  myJustifiableQuery,
  submitJustification,
  type Justification,
  type MyJustifiable,
} from '../attendance/justifications-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { useFieldErrors } from '../ui/useFieldErrors'

// Absence justifications (M1-T21): the student's "Mes absences" on their
// class page (justify an absent or late record with a file and/or a note),
// and the professor's list with approve / reject (the Attendance tab and the
// student's page). Spec: docs/specs/attendance.md.

const J_TONE = { pending: 'warning', approved: 'success', rejected: 'danger' } as const
const STATUS_TONE = { present: 'success', late: 'warning', absent: 'danger', excused: 'brand' } as const

const SUBMIT_ERRORS: Record<string, MessageKey> = {
  justification_pending: 'justify.error.pending',
  not_justifiable: 'justify.error.notJustifiable',
  session_cancelled: 'attendance.error.cancelled',
  empty_justification: 'justify.error.empty',
  invalid_note: 'justify.error.note',
  file_too_large: 'justify.error.fileTooLarge',
  type_not_allowed: 'justify.error.fileType',
}

/** The student's absent and late records in the class, each with "Justifier" or its justification's status. */
export function MyAbsences({ classId, readOnly = false }: { classId: string; readOnly?: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const records = useQuery(myJustifiableQuery(classId)).data ?? []
  const [justifying, setJustifying] = useState<MyJustifiable | null>(null)
  if (records.length === 0) return null
  return (
    <section data-testid="my-absences" aria-labelledby="my-absences-title" className="mt-4 flex flex-col gap-2">
      <h3 data-testid="my-absences-title" id="my-absences-title" className="text-sm font-semibold">
        {t('justify.mine')}
      </h3>
      <ul data-testid="my-absences-list" className="flex flex-col divide-y divide-border">
        {records.map((r) => {
          const id = `my-absence-${r.session_id}`
          const canJustify = !readOnly && (r.status === 'absent' || r.status === 'late') && r.justification?.status !== 'pending'
          return (
            <li key={r.session_id} data-testid={id} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
              <div data-testid={`${id}-text`} className="min-w-0">
                <p data-testid={`${id}-when`}>
                  {fmt.dateTime(r.opened_at)} · {r.group_name || t('attendance.wholeClass')}
                </p>
                {r.justification && (
                  <p data-testid={`${id}-justification`} className="text-xs text-fg-muted">
                    {t(`justify.status.${r.justification.status}`)}
                    {r.justification.decision_note && ` · ${r.justification.decision_note}`}
                  </p>
                )}
              </div>
              <div data-testid={`${id}-actions`} className="flex items-center gap-2">
                <Badge testId={`${id}-status`} tone={STATUS_TONE[r.status]}>
                  {t(`checkIn.status.${r.status}`)}
                </Badge>
                {canJustify && (
                  <Button testId={`${id}-justify`} size="sm" variant="secondary" onClick={() => setJustifying(r)}>
                    {t('justify.action')}
                  </Button>
                )}
              </div>
            </li>
          )
        })}
      </ul>
      <Modal testId="justify" open={justifying !== null} onClose={() => setJustifying(null)} title={t('justify.title')} closeLabel={t('common.close')}>
        {justifying && <JustifyForm key={justifying.session_id} classId={classId} record={justifying} onDone={() => setJustifying(null)} />}
      </Modal>
    </section>
  )
}

const JUSTIFY_FIELDS = ['file', 'note'] as const
function checkJustification(field: 'file' | 'note', v: { note: string; file: File | null }): MessageKey | undefined {
  if (field === 'file') return v.file !== null && v.file.size > JUSTIFICATION_MAX_BYTES ? 'justify.error.fileTooLarge' : undefined
  return v.note.trim().length === 0 && v.file === null ? 'justify.error.empty' : undefined
}

function JustifyForm({ classId, record, onDone }: { classId: string; record: MyJustifiable; onDone: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const tooBig = file !== null && file.size > JUSTIFICATION_MAX_BYTES
  const send = useMutation({
    mutationFn: () => submitJustification(qc, classId, record.session_id, note, file),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('justify.sent') })
      onDone()
    },
  })
  // Checked on submit (the button stays enabled); a too large file is said as soon as it is picked.
  const fields = useFieldErrors({ note, file }, JUSTIFY_FIELDS, checkJustification)
  const noteError = fields.error('note')
  const err = send.error ? ((isApiError(send.error) && SUBMIT_ERRORS[send.error.code]) || errorMessageKey(send.error)) : null
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (fields.submit(e.currentTarget) && !send.isPending) send.mutate()
  }
  return (
    <form data-testid="justify-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
      <p data-testid="justify-record" className="text-sm text-fg-muted">
        {fmt.dateTime(record.opened_at)} · {t(`checkIn.status.${record.status}`)}
      </p>
      <div data-testid="justify-file" className="flex flex-col gap-1.5">
        <label data-testid="justify-file-label" htmlFor="justify-file-input" className="text-sm font-medium">
          {t('justify.file')}
        </label>
        <input
          ref={input}
          id="justify-file-input"
          data-testid="justify-file-input"
          type="file"
          accept={JUSTIFICATION_TYPES}
          aria-invalid={tooBig || undefined}
          aria-describedby="justify-file-hint"
          onChange={(e) => {
            const picked = e.target.files?.[0] ?? null
            setFile(picked)
            fields.input({ note, file: picked })
          }}
          className="text-sm file:me-3 file:rounded-lg file:border-0 file:bg-surface-muted file:px-3 file:py-1.5 file:text-sm"
        />
        <p data-testid="justify-file-hint" id="justify-file-hint" className={tooBig ? 'text-xs text-danger-fg' : 'text-xs text-fg-muted'}>
          {tooBig ? t('justify.error.fileTooLarge') : t('justify.fileHint')}
        </p>
      </div>
      <Textarea
        testId="justify-note"
        label={t('justify.note')}
        hint={t('justify.noteHint', { max: JUSTIFICATION_NOTE_MAX })}
        error={noteError && t(noteError)}
        maxLength={JUSTIFICATION_NOTE_MAX}
        rows={3}
        value={note}
        onChange={(e) => {
          setNote(e.target.value)
          fields.input({ note: e.target.value, file })
        }}
      />
      {err && <FormError testId="justify-error" message={t(err)} />}
      <div data-testid="justify-actions" className="flex justify-end gap-2">
        <Button testId="justify-cancel" variant="ghost" onClick={onDone}>
          {t('common.cancel')}
        </Button>
        <Button testId="justify-submit" type="submit" loading={send.isPending}>
          {t('justify.submit')}
        </Button>
      </div>
    </form>
  )
}

/**
 * The professor's justifications, pending first, with approve / reject: the
 * class's pending ones (the Présence tab), one student's (their page) or one
 * session's (its page, where the decided ones stay).
 */
export function JustificationsPanel({ classId, memberId = '', sessionId = '', readOnly = false }: { classId: string; memberId?: string; sessionId?: string; readOnly?: boolean }) {
  const { t } = useI18n()
  const scope = memberId ? 'member' : sessionId ? 'session' : 'class'
  const list = useQuery(justificationsQuery(classId, scope === 'member' ? { memberId } : scope === 'session' ? { sessionId } : { status: 'pending' })).data ?? []
  const [deciding, setDeciding] = useState<{ j: Justification; to: 'approve' | 'reject' } | null>(null)
  if (list.length === 0) return null
  return (
    <section data-testid={`justifications-${scope}`} aria-labelledby={`justifications-${scope}-title`} className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid={`justifications-${scope}-title`} id={`justifications-${scope}-title`} className="text-base font-semibold">
        {t(scope === 'class' ? 'justify.panelPending' : 'justify.panel')}
      </h2>
      <ul data-testid={`justifications-${scope}-list`} className="flex flex-col divide-y divide-border">
        {list.map((j) => (
          <JustificationRow key={j.id} j={j} showName={scope !== 'member'} showSession={scope !== 'session'} readOnly={readOnly} onDecide={(to) => setDeciding({ j, to })} />
        ))}
      </ul>
      <Modal
        testId={`justifications-${scope}-decide`}
        open={deciding !== null}
        onClose={() => setDeciding(null)}
        title={deciding ? t(deciding.to === 'approve' ? 'justify.approveTitle' : 'justify.rejectTitle', { name: deciding.j.name }) : ''}
        closeLabel={t('common.close')}
      >
        {deciding && <DecideForm key={deciding.j.id} classId={classId} j={deciding.j} to={deciding.to} testId={`justifications-${scope}-decide`} onDone={() => setDeciding(null)} />}
      </Modal>
    </section>
  )
}

function JustificationRow({
  j,
  showName,
  showSession,
  readOnly,
  onDecide,
}: {
  j: Justification
  showName: boolean
  showSession: boolean
  readOnly: boolean
  onDecide: (to: 'approve' | 'reject') => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `justification-${j.id}`
  return (
    <li data-testid={id} className="flex flex-col gap-2 py-3 text-sm">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <span data-testid={`${id}-what`} className="font-medium">
          {[showName && j.name, showSession && `${fmt.dateTime(j.opened_at)} · ${j.group_name || t('attendance.wholeClass')}`].filter(Boolean).join(' · ')}
        </span>
        <Badge testId={`${id}-status`} tone={J_TONE[j.status]}>
          {t(`justify.status.${j.status}`)}
        </Badge>
      </div>
      {j.note && (
        <p data-testid={`${id}-note`} className="break-words">
          {j.note}
        </p>
      )}
      {j.file_url && (
        <a data-testid={`${id}-file`} href={j.file_url} target="_blank" rel="noopener" className="text-accent hover:underline">
          {j.file_name ?? t('justify.fileLink')}
        </a>
      )}
      {j.decision_note && (
        <p data-testid={`${id}-decision`} className="text-xs text-fg-muted">
          {j.decision_note}
        </p>
      )}
      {j.status === 'pending' && !readOnly && (
        <div data-testid={`${id}-actions`} className="flex gap-2">
          <Button testId={`${id}-approve`} size="sm" onClick={() => onDecide('approve')}>
            {t('justify.approve')}
          </Button>
          <Button testId={`${id}-reject`} size="sm" variant="ghost" onClick={() => onDecide('reject')}>
            {t('justify.reject')}
          </Button>
        </div>
      )}
    </li>
  )
}

function DecideForm({ classId, j, to, testId, onDone }: { classId: string; j: Justification; to: 'approve' | 'reject'; testId: string; onDone: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState('')
  const decide = useMutation({
    mutationFn: () => decideJustification(qc, classId, j.id, to, note),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t(to === 'approve' ? 'justify.approved' : 'justify.rejected') })
      onDone()
    },
  })
  return (
    <form
      data-testid={`${testId}-form`}
      onSubmit={(e) => {
        e.preventDefault()
        if (!decide.isPending) decide.mutate()
      }}
      className="flex flex-col gap-4"
    >
      <p data-testid={`${testId}-effect`} className="text-sm text-fg-muted">
        {t(to === 'approve' ? 'justify.approveEffect' : 'justify.rejectEffect')}
      </p>
      <Textarea
        testId={`${testId}-note`}
        label={t('justify.decisionNote')}
        hint={t('justify.decisionNoteHint', { max: DECISION_NOTE_MAX })}
        maxLength={DECISION_NOTE_MAX}
        rows={2}
        value={note}
        onChange={(e) => setNote(e.target.value)}
      />
      {decide.isError && <FormError testId={`${testId}-error`} message={t(errorMessageKey(decide.error, { session_cancelled: 'attendance.error.cancelled' }))} />}
      <div data-testid={`${testId}-actions`} className="flex justify-end gap-2">
        <Button testId={`${testId}-cancel`} variant="ghost" onClick={onDone}>
          {t('common.cancel')}
        </Button>
        <Button testId={`${testId}-submit`} type="submit" variant={to === 'approve' ? 'primary' : 'danger'} loading={decide.isPending}>
          {t(to === 'approve' ? 'justify.approve' : 'justify.reject')}
        </Button>
      </div>
    </form>
  )
}
