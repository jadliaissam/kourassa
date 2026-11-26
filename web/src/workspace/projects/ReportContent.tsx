// What one report version holds (professor and student pages): the note, the
// files and the feedback received.
import { formatBytes } from '../../i18n/format'
import { useI18n } from '../../i18n/i18n-context'
import { useFormat } from '../../i18n/time-zone'
import { StatusPill } from '../../ui/Badge'
import { REPORT_FEEDBACK_TONES, type ProjectReport } from '../projects-api'
import { MarkdownText } from './MarkdownText'

export function ReportContent({
  prefix,
  report: r,
  fileUrl,
}: {
  /** Test id prefix: `${prefix}-note-…`, `-files-…`, `-feedback-…`. */
  prefix: string
  report: ProjectReport
  fileUrl: (fileId: string) => string
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <>
      {r.note_md && <MarkdownText testId={`${prefix}-note-${r.id}`} source={r.note_md} />}
      <ul data-testid={`${prefix}-files-${r.id}`} className="flex flex-wrap gap-2">
        {r.files.map((f) => (
          <li key={f.id} data-testid={`${prefix}-file-${r.id}-${f.id}`} className="max-w-full min-w-0">
            <a
              data-testid={`${prefix}-file-link-${r.id}-${f.id}`}
              href={fileUrl(f.id)}
              target="_blank"
              rel="noreferrer"
              dir="auto"
              className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-border bg-surface-muted px-2.5 py-1 text-caption font-medium break-all text-link hover:border-border-strong hover:text-link-hover"
            >
              <span data-testid={`${prefix}-file-name-${r.id}-${f.id}`}>{f.name}</span>
              <span data-testid={`${prefix}-file-size-${r.id}-${f.id}`} className="text-fg-muted tabular-nums">
                ({formatBytes(fmt, f.size)})
              </span>
            </a>
          </li>
        ))}
      </ul>
      {(r.feedback?.length ?? 0) > 0 && (
        <ul data-testid={`${prefix}-feedback-list-${r.id}`} className="mt-2 space-y-2 border-s-2 border-border ps-3">
          {r.feedback.map((fb) => (
            <li key={fb.id} data-testid={`${prefix}-feedback-${r.id}-${fb.id}`} className="space-y-1">
              <div data-testid={`${prefix}-feedback-head-${r.id}-${fb.id}`} className="flex flex-wrap items-center gap-2">
                <StatusPill testId={`${prefix}-feedback-status-${r.id}-${fb.id}`} tone={REPORT_FEEDBACK_TONES[fb.status]}>
                  {t(`projects.reports.feedback.status.${fb.status}`)}
                </StatusPill>
                <span data-testid={`${prefix}-feedback-meta-${r.id}-${fb.id}`} dir="auto" className="text-caption text-fg-muted tabular-nums">
                  {t('projects.reports.feedback.by', { name: fb.author_name, date: fmt.dateTime(fb.created_at, 'short') })}
                </span>
              </div>
              {fb.comment_md && <MarkdownText testId={`${prefix}-feedback-comment-${r.id}-${fb.id}`} source={fb.comment_md} />}
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
