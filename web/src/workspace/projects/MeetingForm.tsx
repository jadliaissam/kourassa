// A meeting's create or full edit form.
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useTimeZone } from '../../i18n/time-zone'
import { Button } from '../../ui/Button'
import { Input } from '../../ui/Input'
import { Select } from '../../ui/Select'
import { Textarea } from '../../ui/Textarea'
import { MEETING_STATES, meetingError, type MeetingField, type MeetingState } from '../projects-api'
import type { MeetingFormValues } from './meeting-form'

export function MeetingForm({
  mode,
  suffix,
  value,
  onChange,
  error,
  pending,
  onSubmit,
  onCancel,
}: {
  mode: 'create' | 'edit'
  /** Appended to the test ids: `-{meetingId}` when editing. */
  suffix: string
  value: MeetingFormValues
  onChange: (next: MeetingFormValues) => void
  error: unknown
  pending: boolean
  onSubmit: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const tz = useTimeZone()
  const err = error ? meetingError(error) : null
  const errFor = (field: MeetingField) => (err?.field === field ? t(err.key) : undefined)
  const id = (part: string) => `project-meeting-${mode}-${part}${suffix}`

  return (
    <form
      data-testid={id('form')}
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
      className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
    >
      <div data-testid={id('fields')} className="grid gap-3 sm:grid-cols-2">
        <Input
          testId={id('title')}
          label={t('projects.meetings.field.title')}
          required
          maxLength={200}
          value={value.title}
          error={errFor('title')}
          onChange={(e) => onChange({ ...value, title: e.target.value })}
        />
        {mode === 'edit' && (
          <Select
            testId={id('state')}
            label={t('projects.meetings.field.state')}
            value={value.state}
            options={MEETING_STATES.map((s) => ({ value: s, label: t(`projects.meetings.state.${s}`) }))}
            error={errFor('state')}
            onChange={(e) => onChange({ ...value, state: e.target.value as MeetingState })}
          />
        )}
        <Input
          testId={id('scheduled')}
          type="datetime-local"
          dir="ltr"
          required
          label={t('projects.meetings.field.scheduledAt', { zone: tz ?? 'UTC' })}
          value={value.scheduled_at}
          disabled={tz === null}
          error={errFor('scheduled_at')}
          onChange={(e) => onChange({ ...value, scheduled_at: e.target.value })}
        />
        <div data-testid={id('location-wrap')} className={mode === 'create' ? 'sm:col-span-2' : undefined}>
          <Input
            testId={id('location')}
            label={t('projects.meetings.field.location')}
            maxLength={200}
            value={value.location}
            error={errFor('location')}
            onChange={(e) => onChange({ ...value, location: e.target.value })}
          />
        </div>
        <div data-testid={id('agenda-wrap')} className="sm:col-span-2">
          <Textarea
            testId={id('agenda')}
            label={t('projects.meetings.field.agenda')}
            rows={3}
            maxLength={10000}
            value={value.agenda_md}
            error={errFor('agenda_md')}
            onChange={(e) => onChange({ ...value, agenda_md: e.target.value })}
          />
        </div>
        {mode === 'edit' && (
          <div data-testid={id('minutes-wrap')} className="sm:col-span-2">
            <Textarea
              testId={id('minutes')}
              label={t('projects.meetings.field.minutes')}
              rows={4}
              maxLength={20000}
              value={value.minutes_md}
              error={errFor('minutes_md')}
              onChange={(e) => onChange({ ...value, minutes_md: e.target.value })}
            />
          </div>
        )}
      </div>
      {err && err.field === null && <FormError testId={id('error')} message={t(err.key)} />}
      <div data-testid={id('actions')} className="flex justify-end gap-2">
        <Button testId={id('cancel')} variant="secondary" size="sm" onClick={onCancel}>
          {t('projects.meetings.cancel')}
        </Button>
        <Button testId={id(mode === 'create' ? 'submit' : 'save')} type="submit" variant="primary" size="sm" loading={pending}>
          {mode === 'create' ? t('projects.meetings.create') : t('projects.meetings.save')}
        </Button>
      </div>
    </form>
  )
}
