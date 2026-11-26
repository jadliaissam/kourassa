// A milestone's create or edit form.
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useTimeZone } from '../../i18n/time-zone'
import { Button } from '../../ui/Button'
import { Input } from '../../ui/Input'
import { Select } from '../../ui/Select'
import { Textarea } from '../../ui/Textarea'
import { MILESTONE_STATUSES, milestoneError, type MilestoneField, type MilestoneStatus } from '../projects-api'
import type { MilestoneFormValues } from './milestone-form'

export function MilestoneForm({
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
  /** Appended to the test ids: `-{milestoneId}` when editing. */
  suffix: string
  value: MilestoneFormValues
  onChange: (next: MilestoneFormValues) => void
  error: unknown
  pending: boolean
  onSubmit: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const tz = useTimeZone()
  const err = error ? milestoneError(error) : null
  const errFor = (field: MilestoneField) => (err?.field === field ? t(err.key) : undefined)
  const id = (part: string) => `project-milestone-${mode}-${part}${suffix}`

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
          label={t('projects.milestones.field.title')}
          required
          maxLength={200}
          value={value.title}
          error={errFor('title')}
          onChange={(e) => onChange({ ...value, title: e.target.value })}
        />
        {mode === 'edit' && (
          <Select
            testId={id('status')}
            label={t('projects.milestones.field.status')}
            value={value.status}
            options={MILESTONE_STATUSES.map((s) => ({ value: s, label: t(`projects.milestones.status.${s}`) }))}
            error={errFor('status')}
            onChange={(e) => onChange({ ...value, status: e.target.value as MilestoneStatus })}
          />
        )}
        <div data-testid={id('due-wrap')} className={mode === 'edit' ? 'sm:col-span-2' : undefined}>
          <Input
            testId={id('due')}
            type="datetime-local"
            dir="ltr"
            label={t('projects.milestones.field.dueAt', { zone: tz ?? 'UTC' })}
            hint={t('projects.milestones.field.dueAtHint')}
            value={value.due_at}
            disabled={tz === null}
            error={errFor('due_at')}
            onChange={(e) => onChange({ ...value, due_at: e.target.value })}
          />
        </div>
        <div data-testid={id('description-wrap')} className="sm:col-span-2">
          <Textarea
            testId={id('description')}
            label={t('projects.milestones.field.description')}
            rows={3}
            maxLength={10000}
            value={value.description_md}
            error={errFor('description_md')}
            onChange={(e) => onChange({ ...value, description_md: e.target.value })}
          />
        </div>
      </div>
      {err && err.field === null && <FormError testId={id('error')} message={t(err.key)} />}
      <div data-testid={id('actions')} className="flex justify-end gap-2">
        <Button testId={id('cancel')} variant="secondary" size="sm" onClick={onCancel}>
          {t('projects.milestones.cancel')}
        </Button>
        <Button testId={id(mode === 'create' ? 'submit' : 'save')} type="submit" variant="primary" size="sm" loading={pending}>
          {mode === 'create' ? t('projects.milestones.create') : t('projects.milestones.save')}
        </Button>
      </div>
    </form>
  )
}
