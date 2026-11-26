import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { useFieldErrors } from '../ui/useFieldErrors'
import { cancelSession, sessionError } from '../workspace/attendance-api'
import { attendanceKeys } from './session-event'

// Cancelling a session (H-T01s): final, with a required reason the students
// never see. Its callers mount it only while it is open. Spec:
// docs/specs/attendance.md.

const REASON_MAX = 500
/** The session is no longer cancellable: say why and read it again. */
const GONE = new Set(['session_ended', 'session_closed', 'session_cancelled', 'not_found'])

const FIELDS = ['reason'] as const
const check = (_: 'reason', reason: string): MessageKey | undefined => (reason.trim() ? undefined : 'attendance.cancel.error.reason')

export function CancelSessionDialog({ testId, classId, sessionId, onClose }: { testId: string; classId: string; sessionId: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [reason, setReason] = useState('')
  const input = useRef<HTMLTextAreaElement>(null)
  const run = useMutation({
    mutationFn: () => cancelSession(qc, classId, sessionId, reason.trim()),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('attendance.cancel.done') })
      onClose()
    },
    onError: (err) => {
      if (!isApiError(err) || !GONE.has(err.code)) return
      toast.push({ kind: 'error', message: t(sessionError(err)!.key) })
      void qc.invalidateQueries({ queryKey: attendanceKeys.current(classId) })
      void qc.invalidateQueries({ queryKey: attendanceKeys.roster(sessionId) })
      onClose()
    },
  })
  const fields = useFieldErrors(reason, FIELDS, check)
  const local = fields.error('reason')
  const refused = sessionError(run.error)
  const invalid = isApiError(run.error) && run.error.code === 'invalid_reason'
  const fieldError = local ?? (invalid ? 'attendance.cancel.error.reason' : undefined)
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (fields.submit(e.currentTarget) && !run.isPending) run.mutate()
  }
  const form = `${testId}-form`
  return (
    <Modal
      testId={testId}
      open
      onClose={onClose}
      busy={run.isPending}
      initialFocus={input}
      title={t('attendance.cancel.action')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-keep`} variant="ghost" disabled={run.isPending} onClick={onClose}>
            {t('attendance.cancel.keep')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" form={form} variant="danger" loading={run.isPending}>
            {t('attendance.cancel.action')}
          </Button>
        </>
      }
    >
      <form id={form} data-testid={form} noValidate onSubmit={submit} className="flex flex-col gap-3">
        <p data-testid={`${testId}-message`} className="text-sm text-fg-muted">
          {t('attendance.cancel.body')}
        </p>
        <Textarea
          ref={input}
          testId={`${testId}-reason`}
          label={t('attendance.cancel.reason')}
          hint={t('attendance.cancel.reasonHint', { max: REASON_MAX })}
          maxLength={REASON_MAX}
          rows={3}
          required
          error={fieldError && t(fieldError)}
          value={reason}
          onChange={(e) => {
            setReason(e.target.value)
            fields.input(e.target.value)
            if (run.isError) run.reset()
          }}
          onBlur={() => fields.blur('reason', reason.length > 0)}
        />
        {refused && !invalid && <FormError testId={`${testId}-error`} message={t(refused.key)} />}
      </form>
    </Modal>
  )
}
