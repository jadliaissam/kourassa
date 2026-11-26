// The student's reports tab: "submit a version" opens the form on demand; the
// latest version is open, the older ones collapsed.
import { useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { FormError } from '../../../admin/period-ui'
import { useI18n } from '../../../i18n/i18n-context'
import { useFormat } from '../../../i18n/time-zone'
import { Badge } from '../../../ui/Badge'
import { Button } from '../../../ui/Button'
import { Card, CardHeader } from '../../../ui/Card'
import { InfoBanner } from '../../../ui/InfoBanner'
import { SkeletonText } from '../../../ui/Skeleton'
import { MAX_PROJECT_REPORTS, myProjectReportFileUrl, myProjectReportsQuery, reportError } from '../../projects-api'
import { ExpandButton } from '../ExpandButton'
import { ReportContent } from '../ReportContent'
import { SubmitReportForm } from './SubmitReportForm'

export function StudentReportsTab({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(myProjectReportsQuery(projectId))
  const reports = list.data ?? []
  // The versions opened or closed by hand; the others follow the default.
  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  const [formOpen, setFormOpen] = useState(false)
  // The "submit a version" button takes the focus back when the form closes.
  const refocus = useRef(false)

  const atLimit = reports.length >= MAX_PROJECT_REPORTS
  const canSubmit = !readOnly && !atLimit && list.data !== undefined

  const closeForm = () => {
    refocus.current = true
    setFormOpen(false)
  }

  return (
    <Card testId="student-project-reports-card" as="section">
      <CardHeader
        testId="student-project-reports-header"
        title={t('projects.reports.title')}
        action={
          canSubmit &&
          !formOpen && (
            <Button
              ref={(el) => {
                if (el && refocus.current) {
                  refocus.current = false
                  el.focus()
                }
              }}
              testId="student-project-report-open"
              variant="primary"
              size="sm"
              icon="plus"
              onClick={() => setFormOpen(true)}
            >
              {t('projects.reports.open')}
            </Button>
          )
        }
        className="mb-4"
      />

      {!readOnly && atLimit && (
        <div data-testid="student-project-reports-limit-wrap" className="mb-4">
          <InfoBanner testId="student-project-reports-limit" tone="warning" live="none">
            {t('projects.reports.limitReached')}
          </InfoBanner>
        </div>
      )}

      {canSubmit && formOpen && <SubmitReportForm projectId={projectId} onClose={closeForm} />}

      {list.isPending ? (
        <SkeletonText testId="student-project-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="student-project-reports-error" message={t(reportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="student-project-reports-empty" className="text-body-sm text-fg-muted">
          {t('projects.reports.empty')}
        </p>
      ) : (
        <ul data-testid="student-project-reports-list" className="divide-y divide-divider">
          {reports.map((r, index) => {
            const expanded = toggled[r.id] ?? index === 0
            return (
              <li key={r.id} data-testid={`student-project-report-${r.id}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
                <div data-testid={`student-project-report-head-${r.id}`} className="flex flex-wrap items-center gap-2">
                  <Badge testId={`student-project-report-rev-${r.id}`} tone="accent" shape="tag">
                    {t('projects.reports.rev', { rev: r.rev })}
                  </Badge>
                  <span data-testid={`student-project-report-meta-${r.id}`} dir="auto" className="text-caption text-fg-muted tabular-nums">
                    {t('projects.reports.submittedBy', { name: r.submitted_by_name, date: fmt.dateTime(r.created_at, 'short') })}
                  </span>
                  <span data-testid={`student-project-report-toggle-wrap-${r.id}`} className="ms-auto">
                    <ExpandButton
                      testId={`student-project-report-toggle-${r.id}`}
                      open={expanded}
                      label={expanded ? t('projects.reports.hide', { rev: r.rev }) : t('projects.reports.show', { rev: r.rev })}
                      onToggle={() => setToggled((prev) => ({ ...prev, [r.id]: !expanded }))}
                    />
                  </span>
                </div>
                {expanded && (
                  <div data-testid={`student-project-report-body-${r.id}`} className="space-y-2">
                    <ReportContent prefix="student-project-report" report={r} fileUrl={(fileId) => myProjectReportFileUrl(projectId, fileId)} />
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}
