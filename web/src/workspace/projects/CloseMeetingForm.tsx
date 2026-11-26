// "Close meeting": the minutes, and the meeting becomes held.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { Button } from '../../ui/Button'
import { Textarea } from '../../ui/Textarea'
import { useToast } from '../../ui/toast-context'
import { meetingError, updateProjectMeeting } from '../projects-api'

export function CloseMeetingForm({
  projectId,
  meetingId,
  minutes,
  onMinutes,
  onClosed,
  onCancel,
}: {
  projectId: string
  meetingId: string
  minutes: string
  onMinutes: (next: string) => void
  onClosed: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const input = useRef<HTMLTextAreaElement>(null)
  useEffect(() => input.current?.focus(), [])

  const close = useMutation({
    mutationFn: () => updateProjectMeeting(qc, projectId, meetingId, { minutes_md: minutes, state: 'held' }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('projects.meetings.closed') })
      onClosed()
    },
  })
  const err = close.isError ? meetingError(close.error) : null

  return (
    <form
      data-testid={`project-meeting-close-form-${meetingId}`}
      onSubmit={(e) => {
        e.preventDefault()
        if (!close.isPending) close.mutate()
      }}
      className="mt-2 flex flex-col gap-2.5 rounded-lg border border-border bg-surface-muted p-3"
    >
      <Textarea
        ref={input}
        testId={`project-meeting-close-minutes-${meetingId}`}
        label={t('projects.meetings.field.minutes')}
        dir="auto"
        rows={4}
        maxLength={20000}
        value={minutes}
        error={err?.field === 'minutes_md' ? t(err.key) : undefined}
        onChange={(e) => {
          onMinutes(e.target.value)
          if (close.isError) close.reset()
        }}
      />
      {err && err.field !== 'minutes_md' && <FormError testId={`project-meeting-close-error-${meetingId}`} message={t(err.key)} />}
      <div data-testid={`project-meeting-close-actions-${meetingId}`} className="flex justify-end gap-2">
        <Button testId={`project-meeting-close-cancel-${meetingId}`} variant="ghost" size="sm" onClick={onCancel}>
          {t('projects.meetings.cancel')}
        </Button>
        <Button testId={`project-meeting-close-submit-${meetingId}`} type="submit" variant="primary" size="sm" loading={close.isPending}>
          {t('projects.meetings.closeSubmit')}
        </Button>
      </div>
    </form>
  )
}
