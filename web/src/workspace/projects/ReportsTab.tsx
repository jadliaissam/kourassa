// The professor's reports tab: the latest version open, the older ones
// collapsed.
import { useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { useFormat } from '../../i18n/time-zone'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { InfoBanner } from '../../ui/InfoBanner'
import { SkeletonText } from '../../ui/Skeleton'
import {
  MAX_PROJECT_REPORTS,
  MAX_REPORT_FEEDBACK,
  projectReportFileUrl,
  projectReportsQuery,
  reportError,
} from '../projects-api'
import { ExpandButton } from './ExpandButton'
import { EMPTY_FEEDBACK, type FeedbackDraft } from './feedback-draft'
import { ReportContent } from './ReportContent'
import { ReportFeedbackForm } from './ReportFeedbackForm'

export function ReportsTab({ projectId, readOnly }: { projectId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(projectReportsQuery(projectId))
  const reports = list.data ?? []
  // The versions opened or closed by hand; the others follow the default.
  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  // One feedback form at a time; a draft stays when another report is opened.
  const [openId, setOpenId] = useState<string | null>(null)
  const [drafts, setDrafts] = useState<Record<string, FeedbackDraft>>({})
  // The report whose "give feedback" button takes the focus back when its form closes.
  const refocus = useRef<string | null>(null)

  const closeForm = (reportId: string) => {
    setDrafts((prev) => ({ ...prev, [reportId]: EMPTY_FEEDBACK }))
    // A save that ends after another form was opened leaves that one, and the focus, alone.
    setOpenId((current) => {
      if (current !== reportId) return current
      refocus.current = reportId
      return null
    })
  }

  return (
    <Card testId="project-reports-card" as="section">
      <CardHeader testId="project-reports-header" title={t('projects.reports.title')} className="mb-4" />

      {reports.length >= MAX_PROJECT_REPORTS && (
        <p data-testid="project-reports-limit" className="mb-3 text-body-sm text-fg-muted">
          {t('projects.reports.limitReached')}
        </p>
      )}

      {list.isPending ? (
        <SkeletonText testId="project-reports-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="project-reports-error" message={t(reportError(list.error).key)} />
      ) : reports.length === 0 ? (
        <p data-testid="project-reports-empty" className="text-body-sm text-fg-muted">
          {t('projects.reports.empty')}
        </p>
      ) : (
        <ul data-testid="project-reports-list" className="divide-y divide-divider">
          {reports.map((r, index) => {
            // A version whose form is open stays open when a newer one arrives.
            const expanded = toggled[r.id] ?? (index === 0 || openId === r.id)
            return (
              <li key={r.id} data-testid={`project-report-${r.id}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
                <div data-testid={`project-report-head-${r.id}`} className="flex flex-wrap items-center gap-2">
                  <Badge testId={`project-report-rev-${r.id}`} tone="accent" shape="tag">
                    {t('projects.reports.rev', { rev: r.rev })}
                  </Badge>
                  <span data-testid={`project-report-meta-${r.id}`} dir="auto" className="text-caption text-fg-muted tabular-nums">
                    {t('projects.reports.submittedBy', {
                      name: r.submitted_by_name,
                      date: fmt.dateTime(r.created_at, 'short'),
                    })}
                  </span>
                  <span data-testid={`project-report-toggle-wrap-${r.id}`} className="ms-auto">
                    <ExpandButton
                      testId={`project-report-toggle-${r.id}`}
                      open={expanded}
                      label={expanded ? t('projects.reports.hide', { rev: r.rev }) : t('projects.reports.show', { rev: r.rev })}
                      onToggle={() => setToggled((prev) => ({ ...prev, [r.id]: !expanded }))}
                    />
                  </span>
                </div>
                {expanded && (
                  <div data-testid={`project-report-body-${r.id}`} className="space-y-2">
                    <ReportContent prefix="project-report" report={r} fileUrl={(fileId) => projectReportFileUrl(projectId, fileId)} />
                    {!readOnly &&
                      (r.feedback.length >= MAX_REPORT_FEEDBACK ? (
                        <div data-testid={`project-report-feedback-limit-wrap-${r.id}`} className="pt-1">
                          <InfoBanner testId={`project-report-feedback-limit-${r.id}`} tone="warning" live="none">
                            {t('projects.reports.feedback.limitReached')}
                          </InfoBanner>
                        </div>
                      ) : openId === r.id ? (
                        <ReportFeedbackForm
                          projectId={projectId}
                          report={r}
                          draft={drafts[r.id] ?? EMPTY_FEEDBACK}
                          onDraft={(next) => setDrafts((prev) => ({ ...prev, [r.id]: next }))}
                          onSaved={() => closeForm(r.id)}
                          onCancel={() => closeForm(r.id)}
                        />
                      ) : (
                        <Button
                          ref={(el) => {
                            if (el && refocus.current === r.id) {
                              refocus.current = null
                              el.focus()
                            }
                          }}
                          testId={`project-report-feedback-open-${r.id}`}
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            refocus.current = null
                            setOpenId(r.id)
                          }}
                        >
                          {t('projects.reports.feedback.open')}
                        </Button>
                      ))}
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
