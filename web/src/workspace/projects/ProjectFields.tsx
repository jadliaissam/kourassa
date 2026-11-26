// The fields of a project, for the create dialog and the edit form.
import { useQuery } from '@tanstack/react-query'
import { useI18n } from '../../i18n/i18n-context'
import { Input } from '../../ui/Input'
import { Select } from '../../ui/Select'
import { Textarea } from '../../ui/Textarea'
import { orgYearsQuery } from '../classes-api'
import { PROJECT_KINDS, type ProjectField, type ProjectKind } from '../projects-api'
import type { ProjectFormValues } from './project-form'

export function ProjectFields({
  testId,
  value,
  onChange,
  disabled,
  errorField,
  errorText,
  showSemesters,
}: {
  testId: string
  value: ProjectFormValues
  onChange: (next: ProjectFormValues) => void
  disabled?: boolean
  errorField: ProjectField | null
  errorText?: string
  showSemesters: boolean
}) {
  const { t } = useI18n()
  const years = useQuery({ ...orgYearsQuery, enabled: showSemesters })
  const semesterOptions = (years.data ?? []).flatMap((y) =>
    y.semesters.map((s) => ({ value: s.id, label: `${y.label} · ${s.label}` })),
  )
  const kindOptions = PROJECT_KINDS.map((k) => ({ value: k, label: t(`projects.kind.${k}`) }))
  const errFor = (f: ProjectField) => (errorField === f ? errorText : undefined)

  return (
    <div data-testid={`${testId}-fields`} className="grid gap-4 sm:grid-cols-2">
      <div data-testid={`${testId}-title-wrap`} className="sm:col-span-2">
        <Input
          testId={`${testId}-title`}
          label={t('projects.field.title')}
          required
          maxLength={200}
          disabled={disabled}
          value={value.title}
          error={errFor('title')}
          onChange={(e) => onChange({ ...value, title: e.target.value })}
        />
      </div>
      <Select
        testId={`${testId}-kind`}
        label={t('projects.field.kind')}
        required
        disabled={disabled}
        value={value.kind}
        options={kindOptions}
        error={errFor('kind')}
        onChange={(e) => onChange({ ...value, kind: e.target.value as ProjectKind })}
      />
      <Select
        testId={`${testId}-semester`}
        label={t('projects.field.semester')}
        placeholder={t('projects.field.semesterNone')}
        disabled={disabled}
        value={value.semester_id}
        options={semesterOptions}
        error={errFor('semester_id')}
        onChange={(e) => onChange({ ...value, semester_id: e.target.value })}
      />
      <Input
        testId={`${testId}-company`}
        label={t('projects.field.company')}
        maxLength={200}
        disabled={disabled}
        value={value.company_name}
        error={errFor('company_name')}
        onChange={(e) => onChange({ ...value, company_name: e.target.value })}
      />
      <Input
        testId={`${testId}-external-supervisor`}
        label={t('projects.field.externalSupervisor')}
        maxLength={200}
        disabled={disabled}
        value={value.external_supervisor}
        error={errFor('external_supervisor')}
        onChange={(e) => onChange({ ...value, external_supervisor: e.target.value })}
      />
      <Input
        testId={`${testId}-starts`}
        label={t('projects.field.startsOn')}
        type="date"
        dir="ltr"
        disabled={disabled}
        value={value.starts_on}
        max={value.ends_on || undefined}
        onChange={(e) => onChange({ ...value, starts_on: e.target.value })}
      />
      <Input
        testId={`${testId}-ends`}
        label={t('projects.field.endsOn')}
        type="date"
        dir="ltr"
        disabled={disabled}
        value={value.ends_on}
        min={value.starts_on || undefined}
        error={errFor('dates')}
        onChange={(e) => onChange({ ...value, ends_on: e.target.value })}
      />
      <div data-testid={`${testId}-description-wrap`} className="sm:col-span-2">
        <Textarea
          testId={`${testId}-description`}
          label={t('projects.field.description')}
          rows={4}
          maxLength={50000}
          disabled={disabled}
          value={value.description_md}
          error={errFor('description_md')}
          onChange={(e) => onChange({ ...value, description_md: e.target.value })}
        />
      </div>
    </div>
  )
}
