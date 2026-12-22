// A quiz's results screen (UX8-T04; artboards QuizResults and MQuizResults;
// docs/specs/quizzes.md, Results): for an open or a closed quiz, in place of
// the builder. The header (state, grades published or not, Exporter, Réglages,
// Publier les notes or Fermer maintenant) and three tabs: "Résultats" (the live
// panel while students answer, four KPIs, the notes in 2-point bins, the success
// per question, the students), "Questions" (the quiz's questions and their
// speed graders) and "Réglages" (settings, correction, extra time). A phone
// draws the same sections stacked, with an app header and a sticky action.
import { FinalSwitch } from '../workspace/FinalSwitch'
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatDuration, formatNumber, formatPercent, PLACEHOLDER, type Formatters } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Histogram, HBarList, type HBarItem, type HistogramBin } from '../ui/charts'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { MobileAppHeader } from '../ui/MobileAppHeader'
import { Modal } from '../ui/Modal'
import { ShowAllFooter } from '../ui/Pagination'
import { SearchField } from '../ui/SearchField'
import { Skeleton } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Table, type TableColumn, type TableSort } from '../ui/Table'
import { sortRows } from '../ui/table-sort'
import { Tabs } from '../ui/Tabs'
import { useToast } from '../ui/toast-context'
import { gradingQuery } from '../workspace/grading-api'
import { GRADEBOOK_ERRORS, publishGrades } from '../workspace/gradebook-api'
import {
  excuseStudent,
  REASON_MAX,
  refreshResults,
  resultsCsv,
  resultsQuery,
  unexcuseStudent,
  type QuizResults,
  type ResultsStudent,
} from '../workspace/quiz-results-api'
import { QUIZ_ERRORS, quizzesKey, quizzesQuery, STATE_TONE, transition, type Quiz } from '../workspace/quizzes-api'
import { QuizExtensions, QuizReview, QuizSettingsSummary } from './QuizAside'
import { QuizProgress } from './QuizProgress'
import { QuizQuestions } from './QuizQuestions'
import { QuizSettingsForm } from './QuizSettingsForm'
import { useQuizTitle } from './useQuizTitle'
import { KIND_ICON, KIND_TONE, TILE_TONE } from './question-kind-ui'

type Translate = ReturnType<typeof useI18n>['t']
type Tab = 'results' | 'questions' | 'settings'
type Filter = 'all' | 'submitted' | 'absent' | 'under10'
const FILTERS: Filter[] = ['all', 'submitted', 'absent', 'under10']
/** The rows the artboard draws before "Afficher tout". */
const FIRST_ROWS = 8
const PANEL = 'rounded-2xl border border-border bg-surface'
const ATTEMPT_ROUTE = '/workspace/$orgId/classes/$classId/quizzes/$quizId/attempts/$attemptId'
const noop = () => undefined

const norm = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** A grade on 20 as the artboards write it: `14,5`, `16,0`, `11,25`. */
const grade = (fmt: Formatters, n: number | null | undefined) =>
  n === null || n === undefined ? PLACEHOLDER : fmt.number(n, { minimumFractionDigits: 1, maximumFractionDigits: 2 })

/** What counts for a student's row: the gradebook's override, else the attempts' own score. */
const effective = (r: ResultsStudent) => r.override ?? (r.status === 'absent' ? null : r.score)

export function QuizResultsScreen({
  classId,
  courseId,
  orgId,
  quiz,
  readOnly,
  backLink,
  phone,
}: {
  classId: string
  courseId: string
  orgId: string
  quiz: Quiz
  readOnly: boolean
  backLink: ReactNode
  phone: boolean
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const results = useQuery({ ...resultsQuery(classId, quiz.id), refetchInterval: quiz.state === 'open' ? 30_000 : false })
  // The list carries what the single read does not: whether the grades are published.
  const list = useQuery(quizzesQuery(classId))
  const grading = useQuery(gradingQuery(classId))
  const published = list.data?.quizzes.find((q) => q.id === quiz.id)?.stats?.published
  const [tab, setTab] = useState<Tab>('results')
  const [publishing, setPublishing] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const act = useMutation({
    mutationFn: () => transition(qc, classId, quiz.id, 'close'),
    onSuccess: () => refreshResults(qc, classId, quiz.id),
  })
  const title = useQuizTitle(classId, quiz)
  const category = grading.data?.categories.find((c) => c.id === quiz.category_id)
  const canPublish = !readOnly && quiz.state === 'closed' && published === false
  const toGrade = results.data?.students.filter((s) => s.grading).length ?? 0
  const editSettings = () => setSettingsOpen(true)
  const back = () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'quizzes' } })

  const badges = (
    <>
      <Badge testId="quiz-state" tone={STATE_TONE[quiz.state]}>
        {t(`quizzes.state.${quiz.state}`)}
      </Badge>
      {published !== undefined && quiz.state === 'closed' && (
        <Badge testId="qres-published" tone={published ? 'success' : 'neutral'}>
          {t(published ? 'qlist.published' : 'qlist.unpublished')}
        </Badge>
      )}
    </>
  )

  const exportCsv = () => {
    if (!results.data) return
    const csv = resultsCsv(
      results.data.students,
      [t('qres.col.student'), t('qres.csv.grade'), t('qres.col.status'), t('qres.col.submitted'), t('qres.col.duration')],
      {
        status: (r) => t(statusKey(r)),
        grade: (n) => (n === null ? '' : fmt.number(n, { minimumFractionDigits: 0, maximumFractionDigits: 2, useGrouping: false })),
        minutes: (s) => (s === null ? '' : fmt.number(Math.round(s / 60), { useGrouping: false })),
        date: (iso) => (iso ? `${fmt.date(iso, 'short')} ${fmt.time(iso)}` : ''),
      },
    )
    const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `${quiz.title.replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '') || 'quiz'}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  const meta = [
    [
      t('quizzes.summary', { count: quiz.questions, points: fmt.number(quiz.max_points) }),
      quiz.max_points !== 20 ? t('qres.meta.scaled') : '',
    ]
      .filter(Boolean)
      .join(', '),
    windowLine(fmt, quiz, t),
    ...(category ? [t('qres.meta.category', { name: category.name })] : []),
  ]

  const stateAction = !readOnly && quiz.state === 'open' && (
    <Button testId="quiz-close" variant="danger" size={phone ? 'lg' : 'md'} loading={act.isPending} onClick={() => act.mutate()}>
      {t('quizzes.close')}
    </Button>
  )
  const publishAction = canPublish && (
    <Button testId="qres-publish" variant="primary" size={phone ? 'lg' : 'md'} icon={phone ? undefined : 'send'} onClick={() => setPublishing(true)}>
      {t('qres.publish')}
    </Button>
  )

  const body = (
    <>
      {act.isError && <FormError testId="quiz-action-error" message={t(errorMessageKey(act.error, QUIZ_ERRORS))} />}
      {title.save.isError && <FormError testId="quiz-title-error" message={t(errorMessageKey(title.save.error, QUIZ_ERRORS))} />}
      {readOnly && (
        <p data-testid="qres-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('qlist.readOnly.archived')}
        </p>
      )}
      <Tabs
        testId="qres-tabs"
        label={t('qbuild.tabs.label')}
        value={tab}
        onChange={(v) => setTab(v as Tab)}
        tabs={[
          {
            id: 'results',
            label: t('qres.tab.results'),
            keepMounted: true,
            content: (
              <div data-testid="qres-tab-results" className="flex flex-col gap-4 pt-4">
                <FinalSwitch testId="qres-final" classId={classId} columnId={quiz.id} readOnly={readOnly} className="rounded-xl border border-border px-3.5" />
                <ResultsPanel classId={classId} quiz={quiz} readOnly={readOnly} phone={phone} results={results} orgId={orgId} />
              </div>
            ),
          },
          {
            id: 'questions',
            label: t('qres.tab.questions', { count: quiz.questions }),
            content: (
              <div data-testid="qres-tab-questions" className="pt-4">
                <QuizQuestions classId={classId} courseId={courseId} orgId={orgId} quiz={quiz} editable={false} phone={phone} onDirty={noop} />
              </div>
            ),
          },
          {
            id: 'settings',
            label: t('qbuild.tab.settings'),
            content: (
              <div data-testid="qres-tab-settings" className="flex flex-col gap-4 pt-4">
                <p data-testid="quiz-locked" className="text-body-sm text-fg-muted">
                  {t(quiz.state === 'open' ? 'quizzes.lockedOpen' : 'quizzes.lockedClosed')}
                </p>
                {phone && (
                  <Input
                    testId="quiz-title"
                    label={t('quizzes.field.title')}
                    dir="auto"
                    value={title.value}
                    maxLength={200}
                    disabled={readOnly || !title.ready}
                    onChange={(e) => title.setText(e.target.value)}
                    onBlur={title.commit}
                  />
                )}
                <QuizSettingsSummary classId={classId} quiz={quiz} readOnly={readOnly} onEdit={editSettings} />
                <QuizReview classId={classId} quiz={quiz} readOnly={readOnly} />
                {quiz.state !== 'closed' && !readOnly && <QuizExtensions classId={classId} quiz={quiz} />}
              </div>
            ),
          },
        ]}
      />
      <PublishDialog
        open={publishing}
        classId={classId}
        quizId={quiz.id}
        waiting={toGrade}
        onClose={() => setPublishing(false)}
      />
      <Modal testId="quiz-settings-dialog" open={settingsOpen} onClose={() => setSettingsOpen(false)} title={t('quizzes.settings')} closeLabel={t('common.close')} size="xl">
        <QuizSettingsForm classId={classId} quiz={quiz} readOnly={readOnly} bare onDirty={noop} onSaved={() => setSettingsOpen(false)} onCancel={() => setSettingsOpen(false)} />
      </Modal>
    </>
  )

  if (phone) {
    const context = [t(`quizzes.state.${quiz.state}`), published === undefined || quiz.state !== 'closed' ? '' : t(published ? 'qres.phone.published' : 'qres.phone.unpublished')].filter(Boolean).join(' · ')
    return (
      <div data-testid="quiz-phone" className="-mx-4 -mt-4 flex min-h-full flex-1 flex-col">
        <MobileAppHeader
          testId="quiz-header"
          title={quiz.title}
          context={context}
          back={{ label: t('quizzes.back'), href: `/workspace/${orgId}/classes/${classId}?tab=quizzes`, onNavigate: back }}
          actions={<IconButton testId="qres-export" label={t('qres.export')} icon="download" size="lg" disabled={!results.data} onClick={exportCsv} />}
        />
        <div data-testid="qres-phone-body" className="flex flex-1 flex-col gap-3 px-3 pb-4 pt-3">
          {body}
        </div>
        {(publishAction || stateAction) && (
          <StickyActionBar testId="quiz-actions" className="mt-auto">
            {publishAction}
            {stateAction}
          </StickyActionBar>
        )}
      </div>
    )
  }

  return (
    <>
      <div data-testid="quiz-header" className="mb-1">
        {backLink}
        <div data-testid="quiz-header-row" className="flex flex-wrap items-center justify-between gap-3">
          <div data-testid="quiz-header-text" className="min-w-0 flex-1">
            <div data-testid="quiz-header-heading" className="flex flex-wrap items-center gap-2.5">
              <h1 data-testid="quiz-header-title" className="min-w-0 max-w-full">
                <input
                  data-testid="quiz-title"
                  aria-label={t('qbuild.titleLabel')}
                  dir="auto"
                  value={title.value}
                  maxLength={200}
                  disabled={readOnly || !title.ready}
                  onChange={(e) => title.setText(e.target.value)}
                  onBlur={title.commit}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') e.currentTarget.blur()
                    else if (e.key === 'Escape') title.cancel()
                  }}
                  className="field-sizing-content min-w-40 max-w-full rounded-md bg-transparent font-display text-title-1 outline-none focus-visible:shadow-glow"
                />
              </h1>
              {badges}
            </div>
            <div data-testid="quiz-header-meta" className="mt-1 flex flex-wrap gap-x-4 gap-y-1.5 text-body-sm text-fg-muted">
              {meta.map((m, i) => (
                <span key={i} data-testid={`quiz-header-meta-${i}`}>
                  {m}
                </span>
              ))}
            </div>
          </div>
          <div data-testid="quiz-actions" className="flex flex-wrap items-center gap-2">
            <Button testId="qres-export" variant="secondary" icon="download" disabled={!results.data} onClick={exportCsv}>
              {t('qres.export')}
            </Button>
            <Button testId="qres-settings" variant="secondary" icon="pencil" onClick={editSettings}>
              {t('quizzes.settings')}
            </Button>
            {stateAction}
            {publishAction}
          </div>
        </div>
      </div>
      {body}
    </>
  )
}

/** `19/11/2026 · 10:00 → 11:30 · 90 min` (a window over several days names both ends). */
function windowLine(fmt: Formatters, quiz: Quiz, t: Translate): string {
  const duration = quiz.time_limit_minutes === null ? t('qlist.noLimit') : t('qlist.minutes', { count: quiz.time_limit_minutes })
  if (!quiz.opens_at || !quiz.closes_at) return duration
  const same = fmt.dayMonth(quiz.opens_at) === fmt.dayMonth(quiz.closes_at)
  const range = same
    ? `${fmt.shortDate(quiz.opens_at, 'full')} → ${fmt.time(quiz.closes_at)}`
    : `${fmt.shortDate(quiz.opens_at, 'full')} → ${fmt.shortDate(quiz.closes_at, 'full')}`
  return `${range} · ${duration}`
}

type StatusKey = 'qres.status.submitted' | 'qres.status.timedOut' | 'qres.status.absent' | 'qres.status.excused' | 'qres.status.grading'
function statusKey(r: ResultsStudent): StatusKey {
  if (r.status === 'excused') return 'qres.status.excused'
  if (r.status === 'absent') return 'qres.status.absent'
  if (r.grading) return 'qres.status.grading'
  return r.status === 'timed_out' ? 'qres.status.timedOut' : 'qres.status.submitted'
}
const STATUS_TONE = {
  'qres.status.submitted': 'success',
  'qres.status.timedOut': 'warning',
  'qres.status.absent': 'danger',
  'qres.status.excused': 'neutral',
  'qres.status.grading': 'todo',
} as const

/** The "Résultats" tab: the live panel, the KPIs, the two charts and the students. */
function ResultsPanel({
  classId,
  orgId,
  quiz,
  readOnly,
  phone,
  results,
}: {
  classId: string
  orgId: string
  quiz: Quiz
  readOnly: boolean
  phone: boolean
  results: UseQueryResult<QuizResults>
}) {
  const { t } = useI18n()
  const live = <QuizProgress classId={classId} quiz={quiz} readOnly={readOnly} hideIdle={quiz.state === 'closed'} />
  if (results.isPending) {
    return (
      <>
        {live}
        <ResultsSkeleton phone={phone} />
      </>
    )
  }
  if (results.isError) {
    return (
      <>
        {live}
        <div data-testid="qres-failed" className="flex flex-wrap items-center gap-3">
          <FormError testId="qres-error" message={t(errorMessageKey(results.error, QUIZ_ERRORS))} />
          <Button testId="qres-retry" size="sm" variant="secondary" onClick={() => void results.refetch()}>
            {t('qlist.retry')}
          </Button>
        </div>
      </>
    )
  }
  const data = results.data
  if (data.kpis.total === 0) {
    return (
      <>
        {live}
        <EmptyState testId="qres-empty" icon="users" title={t('progress.empty')} />
      </>
    )
  }
  return (
    <>
      {live}
      <Kpis quiz={quiz} data={data} phone={phone} />
      <div data-testid="qres-charts" className="flex flex-wrap items-start gap-4 max-md:flex-col max-md:items-stretch max-md:gap-3">
        <Distribution data={data} phone={phone} />
        <Success quiz={quiz} data={data} phone={phone} />
      </div>
      <Students classId={classId} orgId={orgId} quiz={quiz} readOnly={readOnly} phone={phone} data={data} />
    </>
  )
}

function ResultsSkeleton({ phone }: { phone: boolean }) {
  return (
    <div data-testid="qres-loading" aria-busy="true" className="flex flex-col gap-4">
      <div data-testid="qres-loading-kpis" className="grid grid-cols-2 gap-2.5 md:grid-cols-4 md:gap-3">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} testId={`qres-loading-kpi-${i}`} className="h-24 rounded-2xl" />
        ))}
      </div>
      <div data-testid="qres-loading-charts" className="flex flex-wrap gap-4">
        <Skeleton testId="qres-loading-histogram" className="h-56 flex-1 basis-96 rounded-2xl" />
        {!phone && <Skeleton testId="qres-loading-success" className="h-56 flex-[999_1_32rem] rounded-2xl" />}
      </div>
      <Skeleton testId="qres-loading-students" className="h-64 rounded-2xl" />
    </div>
  )
}

function Kpis({ quiz, data, phone }: { quiz: Quiz; data: QuizResults; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const k = data.kpis
  const scored = data.histogram.reduce((n, b) => n + b.count, 0)
  const absent = k.absent > 0 ? t('qres.kpi.absent', { count: k.absent }) : t('qres.kpi.noAbsent')
  const submittedNote = [phone ? t('qres.kpi.absentPhone', { count: k.absent }) : absent, k.excused > 0 ? t('qres.kpi.excused', { count: k.excused }) : ''].filter(Boolean).join(' · ')
  const durationMin = k.median_duration_s === null ? PLACEHOLDER : formatDuration(fmt, k.median_duration_s)
  return (
    <StatGrid testId="qres-kpis" label={t('qres.kpi.label')} className="md:grid-cols-4">
      <StatCard testId="qres-kpi-submitted" label={t('qlist.submittedLabel')} value={`${fmt.number(k.submitted)} / ${fmt.number(k.total)}`} note={k.absent === 0 && phone ? t('qres.kpi.noAbsent') : submittedNote} />
      <StatCard
        testId="qres-kpi-average"
        label={t('qlist.average')}
        value={grade(fmt, k.average)}
        unit={phone || k.average === null ? undefined : ' /20'}
        note={
          k.median === null
            ? t('qres.kpi.noGrade')
            : phone
              ? t('qres.kpi.medianPhone', { median: formatNumber(fmt, k.median, 1) })
              : t('qres.kpi.median', { median: grade(fmt, k.median) })
        }
      />
      <StatCard
        testId="qres-kpi-under10"
        label={t('qres.kpi.under10')}
        value={fmt.number(k.under_10)}
        tone={k.under_10 > 0 ? 'danger' : 'default'}
        note={scored > 0 && !phone ? t('qres.kpi.under10Note', { percent: formatPercent(fmt, (k.under_10 / scored) * 100, 0) }) : t('qres.kpi.students')}
      />
      <StatCard
        testId="qres-kpi-duration"
        label={t('qres.kpi.duration')}
        value={durationMin}
        note={quiz.time_limit_minutes === null ? t('qlist.noLimit') : t(phone ? 'qres.kpi.allowedPhone' : 'qres.kpi.allowed', { count: quiz.time_limit_minutes })}
      />
    </StatGrid>
  )
}

function Distribution({ data, phone }: { data: QuizResults; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const total = data.histogram.reduce((n, b) => n + b.count, 0)
  const bins: HistogramBin[] = data.histogram.map((b) => ({
    key: String(b.from),
    label: fmt.number(b.from),
    count: b.count,
    low: b.to <= 10,
    srText: t('qres.hist.bin', { from: fmt.number(b.from), to: fmt.number(b.to), count: b.count }),
  }))
  return (
    <section data-testid="qres-distribution" aria-labelledby="qres-distribution-title" className={cn(PANEL, 'min-w-0 flex-[1_1_23.75rem] px-5 py-4.5 max-md:w-full max-md:px-3.5 max-md:py-3.5')}>
      <h2 id="qres-distribution-title" data-testid="qres-distribution-title" className="text-title-3">
        {t('qres.hist.title')}
      </h2>
      {total === 0 ? (
        <p data-testid="qres-distribution-empty" className="mt-4 text-body-sm text-fg-muted">
          {t('qres.hist.empty')}
        </p>
      ) : (
        <Histogram testId="qres-histogram" label={t('qres.hist.title')} bins={bins} height={phone ? 120 : 150} note={phone ? undefined : t('qres.hist.note')} className="mt-4" />
      )}
    </section>
  )
}

function Success({ quiz, data, phone }: { quiz: Quiz; data: QuizResults; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const excerpt = useMemo(() => {
    const m = new Map<string, string>()
    for (const i of [...quiz.items, ...quiz.pools.flatMap((p) => p.questions)]) m.set(i.question_id, i.excerpt)
    return m
  }, [quiz])
  const ordered = [...data.questions].sort((a, b) => a.position - b.position)
  const rated = ordered.filter((q) => q.correct_rate !== null)
  const manual = ordered.length - rated.length
  const items: HBarItem[] = rated.map((q) => {
    const n = ordered.indexOf(q) + 1
    const pct = Math.round((q.correct_rate ?? 0) * 100)
    return {
      key: q.question_id,
      index: `${fmt.number(n)}.`,
      label: excerpt.get(q.question_id) || t('qres.success.question', { number: n }),
      value: pct,
      display: formatPercent(fmt, pct, 0),
      icon: (
        <span
          data-testid={`qres-success-tile-${q.question_id}`}
          title={t(`questions.kind.${q.kind}`)}
          className={cn('flex size-6.5 items-center justify-center rounded-lg', TILE_TONE[KIND_TONE[q.kind]])}
        >
          <Icon testId={`qres-success-tile-icon-${q.question_id}`} name={KIND_ICON[q.kind]} size={13} />
        </span>
      ),
    }
  })
  return (
    <section data-testid="qres-success" aria-labelledby="qres-success-title" className={cn(PANEL, 'min-w-0 flex-[999_1_32.5rem] px-5 py-4.5 max-md:w-full max-md:px-3.5 max-md:py-3.5')}>
      <div data-testid="qres-success-heading" className="flex items-baseline justify-between gap-2">
        <h2 id="qres-success-title" data-testid="qres-success-title" className="text-title-3">
          {t('qres.success.title')}
        </h2>
        {!phone && items.length > 0 && (
          <span data-testid="qres-success-hint" className="text-caption text-fg-muted">
            {t('qres.success.hint')}
          </span>
        )}
      </div>
      {items.length === 0 ? (
        <p data-testid="qres-success-empty" className="mt-4 text-body-sm text-fg-muted">
          {t('qres.success.empty')}
        </p>
      ) : (
        <HBarList testId="qres-success-list" label={t('qres.success.title')} items={items} className="mt-2" />
      )}
      {manual > 0 && items.length > 0 && (
        <p data-testid="qres-success-manual" className="mt-2 border-t border-divider pt-2 text-caption text-fg-muted">
          {t('qres.success.manual', { count: manual })}
        </p>
      )}
    </section>
  )
}

function Students({ classId, orgId, quiz, readOnly, phone, data }: { classId: string; orgId: string; quiz: Quiz; readOnly: boolean; phone: boolean; data: QuizResults }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<TableSort | undefined>()
  const [all, setAll] = useState(false)
  const [excusing, setExcusing] = useState<ResultsStudent | null>(null)
  const undo = useMutation({
    mutationFn: (r: ResultsStudent) => unexcuseStudent(qc, classId, quiz.id, r.member_id),
    onSuccess: (_d, r) => toast.push({ kind: 'success', message: t('qres.unexcused', { name: r.name }) }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) }),
  })
  const under10 = (r: ResultsStudent) => (r.status === 'submitted' || r.status === 'timed_out') && r.score !== null && r.score < 10
  const counts: Record<Filter, number> = {
    all: data.students.length,
    submitted: data.students.filter((r) => r.status === 'submitted' || r.status === 'timed_out').length,
    absent: data.students.filter((r) => r.status === 'absent').length,
    under10: data.students.filter(under10).length,
  }
  const filtered = useMemo(() => {
    const needle = norm(search.trim())
    const rows = data.students.filter(
      (r) =>
        (filter === 'all' || (filter === 'submitted' ? r.status === 'submitted' || r.status === 'timed_out' : filter === 'absent' ? r.status === 'absent' : under10(r))) &&
        (!needle || norm(r.name).includes(needle)),
    )
    return sortRows(rows, sort, (r, key) => (key === 'score' ? effective(r) : key === 'submitted' ? (r.submitted_at ? Date.parse(r.submitted_at) : null) : key === 'duration' ? r.duration_s : r.name), fmt.locale)
  }, [data.students, filter, search, sort, fmt.locale])
  const shown = all ? filtered : filtered.slice(0, FIRST_ROWS)
  const clear = () => {
    setFilter('all')
    setSearch('')
  }

  const copy = (r: ResultsStudent) =>
    r.attempt_id ? (
      <Link
        data-testid={`qres-row-${r.member_id}-copy`}
        to={ATTEMPT_ROUTE}
        params={{ orgId, classId, quizId: quiz.id, attemptId: r.attempt_id }}
        className="text-body-sm font-semibold text-link hover:text-link-hover"
      >
        {r.grading ? t('progress.grade') : t('progress.review')}
      </Link>
    ) : null
  const rowAction = (r: ResultsStudent) => {
    if (readOnly) return copy(r)
    if (r.excused)
      return (
        <span data-testid={`qres-row-${r.member_id}-actions`} className="flex items-center justify-end gap-3">
          {copy(r)}
          <Button testId={`qres-row-${r.member_id}-unexcuse`} variant="secondary" size="sm" loading={undo.isPending && undo.variables?.member_id === r.member_id} onClick={() => undo.mutate(r)}>
            {t('qres.unexcuse')}
          </Button>
        </span>
      )
    if (r.status === 'absent')
      return (
        <Button testId={`qres-row-${r.member_id}-excuse`} variant="secondary" size="sm" onClick={() => setExcusing(r)}>
          {t('qres.excuse')}
        </Button>
      )
    return copy(r)
  }

  const columns: TableColumn<ResultsStudent>[] = [
    {
      key: 'name',
      header: t('qres.col.student'),
      sortable: true,
      cell: (r) => (
        <span data-testid={`qres-row-${r.member_id}-student`} className="flex min-w-0 items-center gap-2.5">
          <Avatar testId={`qres-row-${r.member_id}-avatar`} name={r.name} toneKey={r.member_id} size={30} />
          <span data-testid={`qres-row-${r.member_id}-name`} dir="auto" className="truncate text-body font-semibold">
            {r.name}
          </span>
        </span>
      ),
    },
    {
      key: 'score',
      header: t('qres.col.grade'),
      sortable: true,
      widthClassName: 'w-24',
      cell: (r) => {
        const v = effective(r)
        return v === null ? (
          <span data-testid={`qres-row-${r.member_id}-grade`} className="text-fg-muted">
            {PLACEHOLDER}
          </span>
        ) : (
          <span data-testid={`qres-row-${r.member_id}-grade`} title={r.override !== null ? t('qres.overridden') : undefined}>
            <strong data-testid={`qres-row-${r.member_id}-grade-value`} className={cn('text-body font-bold tabular-nums', v < 10 ? 'text-danger-fg' : 'text-fg')}>
              {grade(fmt, v)}
            </strong>
            <span data-testid={`qres-row-${r.member_id}-grade-max`} className="text-caption text-fg-muted">
              {' /20'}
            </span>
            {r.override !== null && (
              <span data-testid={`qres-row-${r.member_id}-grade-adjusted`} className="ms-1 text-micro text-fg-muted">
                {t('qres.adjusted')}
              </span>
            )}
          </span>
        )
      },
    },
    {
      key: 'submitted',
      header: t('qres.col.submitted'),
      sortable: true,
      widthClassName: 'w-36',
      cell: (r) => (
        <span data-testid={`qres-row-${r.member_id}-submitted`} className="text-caption text-fg-muted tabular-nums">
          {r.submitted_at ? `${fmt.dayMonth(r.submitted_at)} ${fmt.time(r.submitted_at)}` : ''}
        </span>
      ),
    },
    {
      key: 'duration',
      header: t('qres.col.duration'),
      sortable: true,
      widthClassName: 'w-20',
      cell: (r) => (
        <span data-testid={`qres-row-${r.member_id}-duration`} className="text-caption text-fg-muted tabular-nums">
          {r.duration_s === null ? '' : formatDuration(fmt, r.duration_s)}
        </span>
      ),
    },
    {
      key: 'status',
      header: t('qres.col.status'),
      widthClassName: 'w-38',
      cell: (r) => {
        const key = statusKey(r)
        return (
          <Badge testId={`qres-row-${r.member_id}-status`} tone={STATUS_TONE[key]}>
            {t(key)}
          </Badge>
        )
      },
    },
    {
      key: 'actions',
      header: '',
      align: 'end',
      widthClassName: 'w-44',
      cell: (r) => <span data-testid={`qres-row-${r.member_id}-action`}>{rowAction(r)}</span>,
    },
  ]

  const footer =
    filtered.length > FIRST_ROWS ? <ShowAllFooter testId="qres-students-footer" shown={shown.length} total={filtered.length} onShowAll={() => setAll(true)} /> : undefined

  return (
    <section data-testid="qres-students" aria-labelledby="qres-students-title" className={cn(PANEL, 'overflow-hidden')}>
      <div data-testid="qres-students-bar" className="flex flex-wrap items-center gap-2 px-4 py-3.5 max-md:px-3.5">
        <h2 id="qres-students-title" data-testid="qres-students-title" className="me-2 text-title-3">
          {t('qres.students.title')}
        </h2>
        {phone ? (
          filtered.length > FIRST_ROWS && (
            <button
              type="button"
              data-testid="qres-students-all"
              onClick={() => setAll((v) => !v)}
              className="ms-auto text-body-sm font-semibold text-link hover:text-link-hover"
            >
              {t(all ? 'qres.students.fewer' : 'qres.students.all', { count: fmt.number(filtered.length) })}
            </button>
          )
        ) : (
          <>
            <div data-testid="qres-filters-slot" className="min-w-0">
              <ChipRow testId="qres-filters" label={t('qres.filter.label')}>
                {FILTERS.map((f) => (
                  <FilterChip key={f} testId={`qres-filter-${f}`} pressed={filter === f} count={fmt.number(counts[f])} onClick={() => setFilter(f)}>
                    {t(`qres.filter.${f}`)}
                  </FilterChip>
                ))}
              </ChipRow>
            </div>
            <div data-testid="qres-search-slot" className="ms-auto w-60">
              <SearchField testId="qres-search" label={t('qres.search')} placeholder={t('qres.searchPlaceholder')} clearLabel={t('qlist.searchClear')} size="md" value={search} onChange={setSearch} />
            </div>
          </>
        )}
      </div>
      {filtered.length === 0 ? (
        <div data-testid="qres-nomatch-slot" className="border-t border-divider p-4">
          <EmptyState
            testId="qres-nomatch"
            icon="search"
            title={t('qres.noMatch')}
            action={
              <Button testId="qres-clear" variant="secondary" onClick={clear}>
                {t('qlist.clear')}
              </Button>
            }
          />
        </div>
      ) : phone ? (
        <ul data-testid="qres-students-list" aria-label={t('qres.students.title')} className="flex flex-col border-t border-divider">
          {shown.map((r) => (
            <PhoneRow key={r.member_id} r={r} classId={classId} orgId={orgId} quizId={quiz.id} readOnly={readOnly} onExcuse={() => setExcusing(r)} />
          ))}
        </ul>
      ) : (
        <Table
          testId="qres-table"
          caption={t('qres.students.title')}
          columns={columns}
          rows={shown}
          rowKey={(r) => r.member_id}
          sort={sort}
          onSortChange={setSort}
          footer={footer}
          tableClassName="min-w-210"
        />
      )}
      {excusing && <ExcuseDialog classId={classId} quizId={quiz.id} student={excusing} onClose={() => setExcusing(null)} />}
    </section>
  )
}

/** A phone's row (MQuizResults): avatar, name, the grade in red under 10, or "ABS 0"; a tap opens the copy. */
function PhoneRow({ r, classId, orgId, quizId, readOnly, onExcuse }: { r: ResultsStudent; classId: string; orgId: string; quizId: string; readOnly: boolean; onExcuse: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const v = effective(r)
  const key = statusKey(r)
  const id = `qres-row-${r.member_id}`
  const inner = (
    <>
      <Avatar testId={`${id}-avatar`} name={r.name} toneKey={r.member_id} size={30} />
      <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 truncate text-body font-semibold">
        {r.name}
      </span>
      {v !== null ? (
        <strong data-testid={`${id}-grade`} className={cn('text-body font-bold tabular-nums', v < 10 ? 'text-danger-fg' : 'text-fg')}>
          {grade(fmt, v)}
        </strong>
      ) : r.status === 'absent' ? (
        <Badge testId={`${id}-status`} tone="danger">
          {t('qres.status.absentShort')}
        </Badge>
      ) : (
        <Badge testId={`${id}-status`} tone={STATUS_TONE[key]}>
          {t(key)}
        </Badge>
      )}
    </>
  )
  const row = 'flex min-h-13.5 items-center gap-2.5 border-t border-divider px-3.5 first:border-t-0'
  return (
    <li data-testid={id} className="flex items-center">
      {r.attempt_id ? (
        <Link data-testid={`${id}-copy`} to={ATTEMPT_ROUTE} params={{ orgId, classId, quizId, attemptId: r.attempt_id }} className={cn(row, 'min-w-0 flex-1')}>
          {inner}
        </Link>
      ) : (
        <div data-testid={`${id}-main`} className={cn(row, 'min-w-0 flex-1')}>
          {inner}
        </div>
      )}
      {!readOnly && r.status === 'absent' && (
        <Button testId={`${id}-excuse`} variant="secondary" size="sm" className="me-3 shrink-0" onClick={onExcuse}>
          {t('qres.excuse')}
        </Button>
      )}
    </li>
  )
}

/** "Dispenser": the quiz leaves the student's average; the reason is required and audited. */
function ExcuseDialog({ classId, quizId, student, onClose }: { classId: string; quizId: string; student: ResultsStudent; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [reason, setReason] = useState('')
  const [tried, setTried] = useState(false)
  const ok = reason.trim() !== ''
  const save = useMutation({
    mutationFn: () => excuseStudent(qc, classId, quizId, student.member_id, reason.trim()),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('qres.excused', { name: student.name }) })
      onClose()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (ok && !save.isPending) save.mutate()
  }
  return (
    <Modal
      testId="qres-excuse-dialog"
      open
      onClose={onClose}
      title={t('qres.excuseTitle', { name: student.name })}
      description={t('qres.excuseDesc')}
      closeLabel={t('common.close')}
      busy={save.isPending}
    >
      <form data-testid="qres-excuse-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
        <Input
          testId="qres-excuse-reason"
          label={t('gradebook.override.reason')}
          hint={t('gradebook.override.reasonHint')}
          maxLength={REASON_MAX}
          value={reason}
          error={tried && !ok ? t('gradebook.error.reason') : undefined}
          onChange={(e) => setReason(e.target.value)}
        />
        {save.isError && <FormError testId="qres-excuse-error" message={t(errorMessageKey(save.error, GRADEBOOK_ERRORS))} />}
        <div data-testid="qres-excuse-actions" className="flex justify-end gap-2">
          <Button testId="qres-excuse-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="qres-excuse-submit" type="submit" loading={save.isPending}>
            {t('qres.excuse')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}

/** "Publier les notes": the class sees the quiz's grades; work still waiting for its grade is confirmed first. */
function PublishDialog({ open, classId, quizId, waiting, onClose }: { open: boolean; classId: string; quizId: string; waiting: number; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirmed, setConfirmed] = useState(false)
  const publish = useMutation({
    mutationFn: () => publishGrades(qc, classId, [quizId], waiting > 0 && confirmed),
    onSuccess: async (done) => {
      await Promise.all([qc.invalidateQueries({ queryKey: quizzesKey(classId) }), refreshResults(qc, classId, quizId)])
      toast.push({ kind: 'success', message: t('gradebook.publish.done', { count: done.published, students: done.notified }) })
      onClose()
    },
  })
  // The server may know of work handed in since this screen read the results.
  const ungraded = waiting > 0 || (publish.isError && isApiError(publish.error) && publish.error.code === 'ungraded_work')
  const blocked = ungraded && !confirmed
  return (
    <Modal
      testId="qres-publish-dialog"
      open={open}
      onClose={onClose}
      title={t('qres.publishTitle')}
      description={t('gradebook.publish.hint')}
      icon="send"
      closeLabel={t('common.close')}
      busy={publish.isPending}
      footer={
        <>
          <Button testId="qres-publish-cancel" variant="ghost" disabled={publish.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="qres-publish-confirm" disabled={blocked} loading={publish.isPending} onClick={() => publish.mutate()}>
            {t('qres.publish')}
          </Button>
        </>
      }
    >
      <div data-testid="qres-publish-body" className="flex flex-col gap-3">
        {ungraded && (
          <div data-testid="qres-publish-ungraded" role="alert" className="flex flex-col gap-2 rounded-lg bg-warning-subtle p-3 text-body-sm text-warning-fg">
            <p data-testid="qres-publish-ungraded-note">{t('gradebook.publish.ungraded')}</p>
            <Checkbox testId="qres-publish-ungraded-confirm" label={t('gradebook.publish.confirmUngraded')} checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
          </div>
        )}
        {publish.isError && <FormError testId="qres-publish-error" message={t(errorMessageKey(publish.error, GRADEBOOK_ERRORS))} />}
      </div>
    </Modal>
  )
}
