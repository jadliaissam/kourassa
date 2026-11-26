// A project's header (professor and student pages): title, kind, state and
// the linked students.
import type { ReactNode } from 'react'
import { useI18n } from '../../i18n/i18n-context'
import { PageHeader } from '../../layouts/PageHeader'
import { Badge, StatusPill } from '../../ui/Badge'
import { Icon } from '../../ui/Icon'
import type { Project } from '../projects-api'
import { KIND_TONE, STATE_TONE } from './tones'

export function ProjectHeader({
  testId,
  project,
  studentsAction,
}: {
  /** Prefix: `${testId}-header` (PageHeader), `-kind-badge`, `-state-badge`, `-header-students`. */
  testId: string
  project: Project
  /** Beside the names: how to add students. */
  studentsAction?: ReactNode
}) {
  const { t } = useI18n()
  return (
    <PageHeader
      testId={`${testId}-header`}
      title={project.title}
      titleAside={
        <>
          <Badge testId={`${testId}-kind-badge`} tone={KIND_TONE[project.kind]} shape="tag">
            {t(`projects.kind.${project.kind}`)}
          </Badge>
          <StatusPill testId={`${testId}-state-badge`} tone={STATE_TONE[project.state]}>
            {t(`projects.state.${project.state}`)}
          </StatusPill>
        </>
      }
      metaSize="md"
      meta={[
        <span key="students" data-testid={`${testId}-header-students`} className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
          <Icon testId={`${testId}-header-students-icon`} name="users" size={15} />
          {project.students.length === 0 ? (
            <span data-testid={`${testId}-header-students-empty`}>{t('projects.students.empty')}</span>
          ) : (
            project.students.map((s) => (
              <bdi key={s.account_id} data-testid={`${testId}-header-student-${s.account_id}`} className="font-medium text-fg-secondary">
                {s.display_name}
              </bdi>
            ))
          )}
          {studentsAction}
        </span>,
      ]}
    />
  )
}
