// The speed grader of an assignment (M5-T04b): the class's students in the
// queue's order, one at a time (the student in the URL), their latest work
// (the text rendered as Markdown, the files) and the grade, through the
// shared grader (workspace/SpeedGrader.tsx: the rubric or points, the
// comment, saved as it goes, the keyboard). Spec: docs/specs/rubrics.md
// (Speed grader: an assignment).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { lazy, Suspense, useMemo, useRef } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { GRADER_ERRORS, gradingQueueQuery, saveAssignmentGrade, type GradingQueue, type GradingRow } from '../workspace/assignments-api'
import { classQuery } from '../workspace/classes-api'
import { appliedDraft } from '../workspace/ai-suggest-api'
import { AiSuggestPanel } from '../workspace/AiSuggestPanel'
import { PREVIEWED, rowState, type RowState } from '../workspace/grader'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { SpeedGrader, type GraderQueue } from '../workspace/SpeedGrader'

export { COMMENT_DEBOUNCE_MS } from '../workspace/SpeedGrader'

const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade')

const STATE_TONE: Record<RowState, 'neutral' | 'brand' | 'success' | 'warning' | 'danger'> = {
  submitted: 'warning',
  graded: 'success',
  overridden: 'brand',
  excused: 'neutral',
  missing: 'neutral',
}

export function AssignmentGraderPage() {
  const { t } = useI18n()
  const { orgId, classId, assignmentId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const queue = useQuery(gradingQueueQuery(classId, assignmentId))
  const archived = cls.data ? cls.data.archived_at !== null : false
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="grader-back" to="/workspace/$orgId/classes/$classId/assignments/$assignmentId" params={{ orgId, classId, assignmentId }}>
        {t('grader.back')}
      </BackLink>
      {queue.isPending ? (
        <SkeletonText testId="grader-loading" lines={6} />
      ) : queue.isError ? (
        isApiError(queue.error) && queue.error.status === 404 ? (
          <EmptyState testId="grader-missing" icon="inbox" title={t('grader.missing')} />
        ) : (
          <FormError testId="grader-load-error" message={t(errorMessageKey(queue.error))} />
        )
      ) : cls.isError ? (
        <FormError testId="grader-class-error" message={t(errorMessageKey(cls.error))} />
      ) : (
        // Keyed: another assignment's drafts never carry over. Nothing is typed until the class is read (archived or not).
        <Grader key={`${classId}/${assignmentId}`} orgId={orgId} classId={classId} assignmentId={assignmentId} queue={queue.data} archived={archived} readOnly={archived || !cls.data} />
      )}
    </ProfessorShell>
  )
}

function Grader({ orgId, classId, assignmentId, queue, archived, readOnly }: { orgId: string; classId: string; assignmentId: string; queue: GradingQueue; archived: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = route.useNavigate()
  const search = route.useSearch()
  const key = gradingQueueQuery(classId, assignmentId).queryKey
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  // As the grader's form shows numbers (no grouping: the entry reads it back).
  const fmtNum = (n: number) => fmt.number(n, { maximumFractionDigits: 2, useGrouping: false })
  /** The queue as the shared grader reads it: a row per student, by member id. */
  const rowsOf = (q: GradingQueue): GraderQueue<GradingRow> => ({
    rubric: q.rubric,
    rows: q.students.map((r) => {
      const state = rowState(r)
      return {
        id: r.member_id,
        name: r.name,
        value: r.value,
        comment: r.comment,
        rubric_scores: r.rubric_scores,
        ungraded: r.ungraded,
        locked: r.override !== null,
        max: q.assignment.max_points,
        badge: { label: t(`grader.state.${state}`), tone: STATE_TONE[state] },
        meta: r.extension_until ? { testId: 'extension', text: t('grader.extension', { date: fmt.dateTime(r.extension_until, 'short') }) } : undefined,
        src: r,
      }
    }),
  })
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the rows follow the queue (and the language and time zone through t, fmt)
  const shown = useMemo(() => rowsOf(queue), [queue, t, fmt])
  // The cache's queue as rows, built again only when the cached object changes (read on every draft's check).
  const memo = useRef<{ src: GradingQueue; out: GraderQueue<GradingRow> } | null>(null)
  return (
    <SpeedGrader
      queue={shown}
      read={() => {
        const q = qc.getQueryData<GradingQueue>(key)
        if (!q) return undefined
        if (q === queue) return shown
        if (memo.current?.src !== q) memo.current = { src: q, out: rowsOf(q) }
        return memo.current.out
      }}
      reload={() => void qc.invalidateQueries({ queryKey: key, exact: true })}
      save={(id, body) => saveAssignmentGrade(qc, classId, assignmentId, id, body)}
      errors={GRADER_ERRORS}
      reloadOn={['rubric_changed', 'no_rubric', 'grade_overridden', 'not_found']}
      clearable
      archived={archived}
      readOnly={readOnly}
      selected={search.student}
      filtering={search.ungraded === true}
      onSelect={(id) => void navigate({ search: (s) => ({ ...s, student: id }), replace: true })}
      onFilter={(on) => void navigate({ search: (s) => ({ ...s, ungraded: on ? true : undefined }), replace: true })}
      title={t('grader.title', { title: queue.assignment.title })}
      description={t('grader.toGrade', { count: queue.ungraded })}
      texts={{
        list: t('grader.students'),
        empty: t('grader.empty'),
        rubricChanged: t('grader.rubricChanged'),
        pointsError: t('grader.error.points'),
        blocked: t('grader.blocked'),
        navLabel: t('grader.navLabel'),
        nextShortcut: t('grader.shortcuts.next'),
        prevShortcut: t('grader.shortcuts.prev'),
      }}
      work={(row) => <Work row={row.src} closesAt={queue.assignment.closes_at} />}
      assist={(row, apply) => (
        <AiSuggestPanel
          target={{ kind: 'assignment', classId, assignmentId }}
          rowId={row.id}
          hasText={(row.src.submission?.text_md.trim() ?? '') !== ''}
          rev={row.src.submission?.rev ?? null}
          rubric={queue.rubric}
          max={row.max}
          readOnly={readOnly}
          locked={row.locked}
          onApply={(s) => apply((d) => appliedDraft(d, s, queue.rubric, fmtNum))}
        />
      )}
      lockedNote={(row) =>
        row.src.override && (
          <p data-testid="grader-overridden" role="note" className="flex flex-wrap items-center gap-x-2 rounded-lg bg-brand-subtle px-3 py-2 text-sm">
            <span data-testid="grader-overridden-text">
              {row.src.override.excused ? t('grader.excused') : t('grader.overridden', { value: row.src.override.value === null ? '—' : num(row.src.override.value), max: num(row.max) })}
            </span>
            <Link data-testid="grader-overridden-link" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'grades' }} className="font-medium text-accent hover:underline">
              {t('grader.toGradebook')}
            </Link>
          </p>
        )
      }
    />
  )
}

/** The student's latest work: when, late or extended, the text (Markdown, as the app renders student text) and the files. */
function Work({ row, closesAt }: { row: GradingRow; closesAt: string | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const sub = row.submission
  // Late: after the due date, and after the student's own extension when one was given.
  const due = closesAt === null ? null : Math.max(Date.parse(closesAt), row.extension_until ? Date.parse(row.extension_until) : 0)
  const late = sub !== null && due !== null && Date.parse(sub.updated_at) > due
  return (
    <section data-testid="grader-work" aria-labelledby="grader-name" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="grader-work-head" className="flex flex-wrap items-center gap-2">
        <h2 id="grader-name" data-testid="grader-name" dir="auto" className="min-w-0 flex-1 text-lg font-semibold">
          {row.name}
        </h2>
        {late && (
          <Badge testId="grader-late" tone="warning">
            {t('grader.late')}
          </Badge>
        )}
      </div>
      {(sub || row.extension_until) && (
        <p data-testid="grader-meta" className="flex flex-wrap gap-x-3 text-sm text-fg-muted">
          {sub && <span data-testid="grader-submitted">{t('grader.submitted', { date: fmt.dateTime(sub.updated_at, 'short'), rev: sub.rev })}</span>}
          {row.extension_until && <span data-testid="grader-extension">{t('grader.extension', { date: fmt.dateTime(row.extension_until, 'short') })}</span>}
        </p>
      )}
      {!sub ? (
        <p data-testid="grader-none" className="text-sm text-fg-muted">
          {t('grader.none')}
        </p>
      ) : (
        <>
          {sub.text_md.trim() !== '' && (
            <div data-testid="grader-text-box" dir="auto" className="rounded-lg bg-surface-muted p-3">
              <Suspense fallback={<SkeletonText testId="grader-text-loading" lines={4} />}>
                <Markdown testId="grader-text" source={sub.text_md} />
              </Suspense>
            </div>
          )}
          {sub.files.length > 0 && (
            <ul data-testid="grader-files" aria-label={t('grader.files')} className="flex flex-col gap-2">
              {sub.files.map((f) => {
                const id = `grader-file-${f.id}`
                return (
                  <li key={f.id} data-testid={`${id}-item`} className="flex flex-col gap-1">
                    {/* A download (the server serves images and PDFs inline, the rest as an attachment), never rendered in the app's origin. */}
                    <a data-testid={id} href={f.url} target="_blank" rel="noreferrer" dir="auto" className="text-sm font-medium text-accent hover:underline">
                      {f.name} <span data-testid={`${id}-size`} className="text-xs font-normal tabular-nums text-fg-muted">({formatBytes(fmt, f.size)})</span>
                    </a>
                    {PREVIEWED.includes(f.mime) && (
                      // A fixed 3:2 box (20rem tall at most), so the panel does not move while the image loads; the image is contained, not cropped.
                      <img
                        data-testid={`${id}-preview`}
                        src={f.url}
                        alt={f.name}
                        width={480}
                        height={320}
                        loading="lazy"
                        decoding="async"
                        className="aspect-[3/2] h-auto max-h-80 w-full max-w-[30rem] self-start rounded-lg border border-border bg-surface-muted object-contain"
                      />
                    )}
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}
    </section>
  )
}
