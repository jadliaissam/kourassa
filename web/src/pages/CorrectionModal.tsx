import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { correctRecord, type RecordStatus, type RosterRow } from '../workspace/attendance-api'

// A correction (M1-T17): any status for a student of the session, open or
// closed, with a required reason (audited). Mounted with the page and opened
// for a row, so the focus goes back to it on close.

const STATUSES: RecordStatus[] = ['present', 'late', 'absent', 'excused']
const REASON_MAX = 500
const ERRORS: Record<string, MessageKey> = {
  invalid_reason: 'correction.error.reason',
  invalid_member: 'correction.error.member',
  session_not_open: 'attendance.error.notOpen',
  class_read_only: 'class.error.readOnly',
}

export function CorrectionModal({
  classId,
  sessionId,
  row,
  onClose,
  onSaved,
}: {
  classId: string
  sessionId: string
  row: RosterRow | null
  onClose: () => void
  /** After a save (the grid patches its cell, M1-T18). */
  onSaved?: (status: RecordStatus) => void
}) {
  const { t } = useI18n()
  return (
    <Modal testId="correction" open={row !== null} onClose={onClose} title={row ? t('correction.title', { name: row.name }) : ''} closeLabel={t('common.close')}>
      {row && <CorrectionForm key={`${sessionId}-${row.member_id}`} classId={classId} sessionId={sessionId} row={row} onClose={onClose} onSaved={onSaved} />}
    </Modal>
  )
}

function CorrectionForm({
  classId,
  sessionId,
  row,
  onClose,
  onSaved,
}: {
  classId: string
  sessionId: string
  row: RosterRow
  onClose: () => void
  onSaved?: (status: RecordStatus) => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [status, setStatus] = useState<RecordStatus>(row.status ?? 'present')
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: () => correctRecord(qc, classId, sessionId, row.member_id, status, reason.trim()),
    onSuccess: () => {
      onSaved?.(status)
      toast.push({ kind: 'success', message: t('correction.saved', { name: row.name, status: t(`checkIn.status.${status}`) }) })
      onClose()
    },
  })
  // A correction changes the status (the reason alone is not a correction).
  const valid = reason.trim().length > 0 && status !== row.status
  const err = save.error ? ((isApiError(save.error) && ERRORS[save.error.code]) || errorMessageKey(save.error)) : null
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (valid && !save.isPending) save.mutate()
  }
  return (
    <form data-testid="correction-form" onSubmit={submit} className="flex flex-col gap-4">
      <p data-testid="correction-current" className="text-sm text-fg-muted">
        {row.status ? t('correction.current', { status: t(`checkIn.status.${row.status}`) }) : t('correction.noRecord')}
      </p>
      <Select
        testId="correction-status"
        label={t('correction.status')}
        options={STATUSES.map((s) => ({ value: s, label: t(`checkIn.status.${s}`) }))}
        value={status}
        onChange={(e) => setStatus(e.target.value as RecordStatus)}
      />
      <Textarea
        testId="correction-reason"
        label={t('correction.reason')}
        hint={t('correction.reasonHint', { max: REASON_MAX })}
        maxLength={REASON_MAX}
        rows={3}
        required
        value={reason}
        onChange={(e) => setReason(e.target.value)}
      />
      {err && <FormError testId="correction-error" message={t(err)} />}
      <div data-testid="correction-actions" className="flex justify-end gap-2">
        <Button testId="correction-cancel" variant="ghost" onClick={onClose}>
          {t('common.cancel')}
        </Button>
        <Button testId="correction-submit" type="submit" disabled={!valid} loading={save.isPending}>
          {t('correction.submit')}
        </Button>
      </div>
    </form>
  )
}
