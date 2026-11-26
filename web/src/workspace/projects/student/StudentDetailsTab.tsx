// The student's details tab: the project's facts and the teammates, read only.
import type { ReactNode } from 'react'
import { useI18n } from '../../../i18n/i18n-context'
import { Badge } from '../../../ui/Badge'
import { Card, CardHeader } from '../../../ui/Card'
import type { Project } from '../../projects-api'
import { MarkdownText } from '../MarkdownText'
import { ProjectDates } from '../ProjectDates'

export function StudentDetailsTab({ project: p }: { project: Project }) {
  const { t } = useI18n()
  const facts: { id: string; label: string; value: ReactNode }[] = [
    { id: 'supervisor', label: t('projects.field.supervisor'), value: p.supervisor_name },
    { id: 'company', label: t('projects.field.company'), value: p.company_name },
    { id: 'extsup', label: t('projects.field.externalSupervisor'), value: p.external_supervisor },
    { id: 'semester', label: t('projects.field.semester'), value: p.semester_label },
    {
      id: 'dates',
      label: t('projects.field.dates'),
      value: (p.starts_on || p.ends_on) && <ProjectDates testId="student-project-dates" startsOn={p.starts_on} endsOn={p.ends_on} />,
    },
  ]

  return (
    <div data-testid="student-project-details-tab" className="flex flex-col gap-4">
      <Card testId="student-project-overview-card" as="section">
        <CardHeader testId="student-project-overview-header" title={t('projects.overview')} className="mb-3" />
        <dl data-testid="student-project-details" className="grid gap-3 text-body-sm sm:grid-cols-2">
          {facts
            .filter((f) => f.value)
            .map((f) => (
              <div key={f.id} data-testid={`student-project-${f.id}-row`} className="min-w-0">
                <dt data-testid={`student-project-${f.id}-label`} className="text-caption text-fg-muted">
                  {f.label}
                </dt>
                <dd data-testid={`student-project-${f.id}-value`} dir="auto" className="break-words font-medium text-fg">
                  {f.value}
                </dd>
              </div>
            ))}
        </dl>
        <div data-testid="student-project-description-wrap" className="mt-4 border-t border-divider pt-3">
          <p data-testid="student-project-description-label" className="mb-1 text-caption text-fg-muted">
            {t('projects.field.description')}
          </p>
          {p.description_md ? (
            <MarkdownText testId="student-project-description" source={p.description_md} />
          ) : (
            <p data-testid="student-project-description" className="text-body-sm text-fg-muted">
              {t('projects.noDescription')}
            </p>
          )}
        </div>
      </Card>

      <Card testId="student-project-teammates-card" as="section">
        <CardHeader testId="student-project-teammates-header" title={t('projects.teammates.title')} className="mb-3" />
        {p.students.length === 0 ? (
          <p data-testid="student-project-teammates-empty" className="text-body-sm text-fg-muted">
            {t('projects.teammates.empty')}
          </p>
        ) : (
          <ul data-testid="student-project-teammates-list" className="flex flex-wrap gap-2">
            {p.students.map((s) => (
              <li key={s.account_id} data-testid={`student-project-teammate-${s.account_id}`}>
                <Badge testId={`student-project-teammate-badge-${s.account_id}`} tone="neutral" shape="tag">
                  {s.display_name}
                </Badge>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  )
}
