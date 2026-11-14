// The speed grader of an assignment (M5-T04b): the class's students in the
// queue's order, one at a time (the student in the URL), their latest work
// (the text rendered as Markdown, the files), and the grade: the rubric's
// levels (an override and a comment per criterion) or plain points, and an
// overall comment. Saved as it goes, one student's saves in order; moving on
// never waits for a save nor drops one. Keyboard: j/k next/previous, 1–9 a
// level of the current criterion, c the comment, g the grade, ? the help;
// never while typing in a field. Spec: docs/specs/rubrics.md (Speed grader:
// an assignment).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useBlocker } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useEffectEvent, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import {
  CRITERION_COMMENT_MAX,
  GRADE_COMMENT_MAX,
  GRADER_ERRORS,
  gradingQueueQuery,
  saveAssignmentGrade,
  type GradingQueue,
  type GradingRow,
} from '../workspace/assignments-api'
import { classQuery } from '../workspace/classes-api'
import { bodyOf, evaluate, initialDraft, inMode, invalid, PREVIEWED, rebased, rowState, sameAsStored, shortcutOf, type Evaluation, type GradeDraft, type RowState } from '../workspace/grader'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { criterionMax, type AttachedRubric } from '../workspace/rubrics-api'

const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade')

/** Comments are saved this long after the last keystroke (and when the field is left). */
export const COMMENT_DEBOUNCE_MS = 800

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

type SaveState = { status: 'saving' | 'saved' } | { status: 'error'; error: unknown }

/** The element a keystroke is typed into: shortcuts leave it alone. */
function typing(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true
  return el.tagName === 'INPUT' && !['checkbox', 'radio', 'button', 'submit', 'reset'].includes((el as HTMLInputElement).type)
}

function Grader({ orgId, classId, assignmentId, queue, archived, readOnly }: { orgId: string; classId: string; assignmentId: string; queue: GradingQueue; archived: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = route.useNavigate()
  const search = route.useSearch()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2, useGrouping: false })
  const key = gradingQueueQuery(classId, assignmentId).queryKey
  const rows = queue.students
  const max = queue.assignment.max_points
  const rubric = queue.rubric

  // Each student's draft (made at their first edit), kept when moving on.
  const [drafts, setDrafts] = useState<Record<string, GradeDraft>>({})
  const draftsRef = useRef(drafts)
  const [saves, setSaves] = useState<Record<string, SaveState | undefined>>({})
  // One student's saves run one after the other; a debounced comment's timer.
  const running = useRef(new Map<string, Promise<boolean>>())
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>())
  // Entries shown as invalid (left once, or a move refused).
  const [checked, setChecked] = useState<Record<string, true>>({})
  const [notice, setNotice] = useState<'rubricChanged' | null>(null)
  const [blocked, setBlocked] = useState(false)
  const [help, setHelp] = useState(false)
  const root = useRef<HTMLDivElement>(null)

  // "À noter uniquement": the students to grade when it was turned on stay listed (so previous reaches the one just graded).
  const filtering = search.ungraded === true
  const [kept, setKept] = useState<Set<string>>(() => new Set(rows.filter((r) => r.ungraded).map((r) => r.member_id)))
  const visible = filtering ? rows.filter((r) => r.ungraded || kept.has(r.member_id) || r.member_id === search.student) : rows
  const current = rows.find((r) => r.member_id === search.student && visible.includes(r)) ?? visible[0] ?? null
  const index = current ? visible.indexOf(current) : -1

  /** A student's draft as it stands: theirs (following the stored grade while nothing is pending), else what is stored. */
  // Weighed against the row as the cache holds it now: a save's answer is there before this component's next render of the queue.
  const live = (d: GradeDraft | undefined, r: GradingRow, rb: typeof rubric = rubric, m = max) =>
    d ? rebased(d, qc.getQueryData<GradingQueue>(key)?.students.find((s) => s.member_id === r.member_id) ?? r, rb, m, num) : undefined
  const draftOf = (r: GradingRow) => live(drafts[r.member_id], r) ?? initialDraft(r, rubric, num)
  const locked = (r: GradingRow) => readOnly || r.override !== null

  /** The latest queue (a save's answer may have changed it since this render). */
  const latest = () => qc.getQueryData<GradingQueue>(key)

  function update(r: GradingRow, fn: (d: GradeDraft) => GradeDraft) {
    const id = r.member_id
    const next = fn(live(draftsRef.current[id], r) ?? initialDraft(r, rubric, num))
    draftsRef.current = { ...draftsRef.current, [id]: next }
    setDrafts(draftsRef.current)
  }

  /** Saves a student's draft when it differs from what is stored; answers whether nothing is left to save. */
  function flush(id: string): Promise<boolean> {
    const timer = timers.current.get(id)
    if (timer !== undefined) {
      clearTimeout(timer)
      timers.current.delete(id)
    }
    const before = running.current.get(id)
    // A save in flight: this one follows it (what was typed meanwhile is sent then).
    if (before) return before.then(() => flush(id))
    const q = latest()
    const row = q?.students.find((s) => s.member_id === id)
    const raw = draftsRef.current[id]
    const d = q && row ? live(raw, row, q.rubric, q.assignment.max_points) : undefined
    if (!q || !row || !d || locked(row)) return Promise.resolve(true)
    const e = evaluate(d, row, q.rubric, q.assignment.max_points)
    if (invalid(e)) return Promise.resolve(false)
    if (sameAsStored(e, d, row)) {
      setSaves((s) => (s[id]?.status === 'error' ? { ...s, [id]: undefined } : s))
      return Promise.resolve(true)
    }
    setSaves((s) => ({ ...s, [id]: { status: 'saving' } }))
    const p = saveAssignmentGrade(qc, classId, assignmentId, id, bodyOf(e, d))
      .then(
        () => {
          setSaves((s) => ({ ...s, [id]: { status: 'saved' } }))
          // Nothing typed since: the grade is no longer pending (a mode switch or a newer stored grade is never sent over it).
          if (draftsRef.current[id] === raw && raw?.touched) {
            draftsRef.current = { ...draftsRef.current, [id]: { ...raw, touched: false } }
            setDrafts(draftsRef.current)
          }
          return true
        },
        (error: unknown) => {
          setSaves((s) => ({ ...s, [id]: { status: 'error', error } }))
          // The rubric was replaced, the cell overridden or the student left: read the queue again.
          if (isApiError(error) && ['rubric_changed', 'no_rubric', 'grade_overridden', 'not_found'].includes(error.code)) {
            if (error.code === 'rubric_changed' || error.code === 'no_rubric') setNotice('rubricChanged')
            void qc.invalidateQueries({ queryKey: key, exact: true })
          }
          return false
        },
      )
      .finally(() => running.current.delete(id))
    running.current.set(id, p)
    return p
  }

  function later(id: string) {
    const timer = timers.current.get(id)
    if (timer !== undefined) clearTimeout(timer)
    timers.current.set(
      id,
      setTimeout(() => {
        timers.current.delete(id)
        void flush(id)
      }, COMMENT_DEBOUNCE_MS),
    )
  }

  // Leaving the page: the comments still waiting for their delay are saved now.
  const flushAll = useEffectEvent(() => {
    for (const id of [...timers.current.keys()]) void flush(id)
  })
  useEffect(() => () => flushAll(), [])

  /** Something would be lost by leaving: a draft not saved (failed, pending, invalid or an incomplete rubric). */
  function unsaved(leaving = false): boolean {
    const q = latest()
    if (!q) return false
    return Object.entries(draftsRef.current).some(([id, raw]) => {
      const row = q.students.find((s) => s.member_id === id)
      if (!row || locked(row)) return false
      const d = rebased(raw, row, q.rubric, q.assignment.max_points, num)
      const e = evaluate(d, row, q.rubric, q.assignment.max_points)
      if (invalid(e) || e.incomplete) return true
      // Leaving inside the app: a save on its way (sent below) finishes after the page; only a failed one would be lost.
      return !sameAsStored(e, d, row) && (!leaving || saves[id]?.status === 'error')
    })
  }
  const blocker = useBlocker({
    shouldBlockFn: ({ current: from, next }) => {
      if (from.pathname === next.pathname) return false
      const failed = new Set(Object.keys(saves).filter((id) => saves[id]?.status === 'error'))
      for (const id of Object.keys(draftsRef.current)) if (!failed.has(id)) void flush(id)
      return unsaved(true)
    },
    enableBeforeUnload: () => unsaved(),
    withResolver: true,
  })

  function go(target: GradingRow | undefined) {
    if (!target || !current || target.member_id === current.member_id) return
    const d = live(draftsRef.current[current.member_id], current)
    if (d && !locked(current) && invalid(evaluate(d, current, rubric, max))) {
      // An entry that is not a grade: stay, say so, go to it.
      setChecked((c) => ({ ...c, [current.member_id]: true }))
      setBlocked(true)
      root.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    setBlocked(false)
    void flush(current.member_id)
    if (filtering) setKept((k) => new Set(k).add(current.member_id))
    void navigate({ search: (s) => ({ ...s, student: target.member_id }), replace: true })
  }
  const next = () => go(visible[index + 1])
  const prev = () => go(visible[index - 1])

  function setFilter(on: boolean) {
    if (on) setKept(new Set([...rows.filter((r) => r.ungraded).map((r) => r.member_id), ...(current ? [current.member_id] : [])]))
    void navigate({ search: (s) => ({ ...s, ungraded: on ? true : undefined }), replace: true })
  }

  // The criterion the digits score: the one focused or last scored, else the first not scored yet.
  const [activeFor, setActiveFor] = useState<{ id: string; index: number } | null>(null)
  const firstUnscored = (r: GradingRow) => {
    const d = draftOf(r)
    const i = rubric ? rubric.criteria.findIndex((c) => !c.levels.some((l) => l.id === d.levels[c.id])) : -1
    return i < 0 ? 0 : i
  }
  const active = current && activeFor?.id === current.member_id ? activeFor.index : current ? firstUnscored(current) : 0

  function pick(r: GradingRow, ci: number, levelId: string) {
    if (!rubric || locked(r)) return
    const c = rubric.criteria[ci]!
    update(r, (d) => ({ ...d, mode: 'rubric', touched: true, levels: { ...d.levels, [c.id]: levelId } }))
    void flush(r.member_id)
  }

  const focusCriterion = (ci: number) => {
    if (!rubric || !current) return
    const c = rubric.criteria[ci]
    if (!c) return
    const d = draftOf(current)
    const j = Math.max(0, c.levels.findIndex((l) => l.id === d.levels[c.id]))
    root.current?.querySelector<HTMLElement>(`[data-testid="grader-c${ci}-l${j}"]`)?.focus()
  }

  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return
    if (e.target instanceof Element && e.target.closest('dialog')) return
    if (typing(e.target)) {
      // Escape leaves the field (saved when left): the shortcuts work again.
      if (e.key === 'Escape') (e.target as HTMLElement).blur()
      return
    }
    if (!current) return
    const draft = draftOf(current)
    const k = shortcutOf(e)
    if (k === 'j') next()
    else if (k === 'k') prev()
    else if (k === '?') setHelp((h) => !h)
    else if (k === 'c') root.current?.querySelector<HTMLElement>('[data-testid="grader-comment"]')?.focus()
    else if (k === 'g') {
      if (rubric && draft.mode === 'rubric') focusCriterion(active)
      else root.current?.querySelector<HTMLElement>('[data-testid="grader-points"]')?.focus()
    } else if (/^[1-9]$/.test(k) && rubric && draft.mode === 'rubric' && !locked(current)) {
      const c = rubric.criteria[active]
      const level = c?.levels[Number(k) - 1]
      if (!level) return
      pick(current, active, level.id)
      const following = Math.min(active + 1, rubric.criteria.length - 1)
      setActiveFor({ id: current.member_id, index: following })
      if (root.current?.querySelector('[data-testid="grader-rubric"]')?.contains(document.activeElement)) focusCriterion(following)
    } else return
    e.preventDefault()
  })
  useEffect(() => {
    const h = (e: KeyboardEvent) => onKey(e)
    document.addEventListener('keydown', h)
    return () => document.removeEventListener('keydown', h)
  }, [])

  /** Arrows inside the rubric: ↑ ↓ the criterion, ← → the level (mirrored in RTL). */
  function onRubricKey(e: ReactKeyboardEvent, ci: number, j: number) {
    if (!rubric) return
    const rtl = getComputedStyle(e.currentTarget).direction === 'rtl'
    const step = e.key === 'ArrowDown' ? 'down' : e.key === 'ArrowUp' ? 'up' : e.key === (rtl ? 'ArrowLeft' : 'ArrowRight') ? 'fwd' : e.key === (rtl ? 'ArrowRight' : 'ArrowLeft') ? 'back' : null
    if (!step) return
    e.preventDefault()
    if (step === 'down' || step === 'up') {
      const to = Math.min(Math.max(ci + (step === 'down' ? 1 : -1), 0), rubric.criteria.length - 1)
      if (current) setActiveFor({ id: current.member_id, index: to })
      focusCriterion(to)
      return
    }
    const n = rubric.criteria[ci]!.levels.length
    const to = Math.min(Math.max(j + (step === 'fwd' ? 1 : -1), 0), n - 1)
    root.current?.querySelector<HTMLElement>(`[data-testid="grader-c${ci}-l${to}"]`)?.focus()
  }

  const failed = Object.entries(saves).filter(([id, s]) => s?.status === 'error' && id !== current?.member_id)
  const firstFailed = failed[0]
  const failedRow = firstFailed ? rows.find((r) => r.member_id === firstFailed[0]) : undefined
  const failedError = firstFailed?.[1]?.status === 'error' ? firstFailed[1].error : undefined

  return (
    <div ref={root} data-testid="grader" className="flex flex-col gap-4">
      <PageHeader
        testId="grader-header"
        title={t('grader.title', { title: queue.assignment.title })}
        description={t('grader.toGrade', { count: queue.ungraded })}
        actions={
          <Button testId="grader-shortcuts-toggle" variant="ghost" size="sm" aria-expanded={help} aria-controls="grader-shortcuts" onClick={() => setHelp((h) => !h)}>
            {t('grader.shortcuts.toggle')}
          </Button>
        }
      />
      {help && <Shortcuts />}
      {notice === 'rubricChanged' && (
        <p data-testid="grader-rubric-changed" role="alert" className="rounded-lg border border-warning/40 bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {t('grader.rubricChanged')}
        </p>
      )}
      {failedRow && (
        <div data-testid="grader-failed" role="alert" className="flex flex-wrap items-center gap-2 rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
          <span data-testid="grader-failed-message" dir="auto" className="min-w-0 flex-1">
            {t('grader.failed', { name: failedRow.name, reason: t(errorMessageKey(failedError, GRADER_ERRORS)) })}
          </span>
          <Button testId="grader-failed-open" variant="secondary" size="sm" onClick={() => go(failedRow)}>
            {t('grader.failedOpen', { name: failedRow.name })}
          </Button>
          <Button testId="grader-failed-retry" variant="ghost" size="sm" onClick={() => void flush(failedRow.member_id)}>
            {t('grader.retry')}
          </Button>
        </div>
      )}
      {archived && (
        <p data-testid="grader-readonly" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
          {t('grader.readOnly')}
        </p>
      )}
      {rows.length === 0 ? (
        <EmptyState testId="grader-empty" icon="inbox" title={t('grader.empty')} />
      ) : (
        <div data-testid="grader-layout" className="grid gap-4 lg:grid-cols-[16rem_minmax(0,1fr)]">
          <StudentList
            rows={visible}
            current={current}
            filtering={filtering}
            onFilter={setFilter}
            onPick={go}
            markOf={(r) => {
              const s = saves[r.member_id]
              if (s?.status === 'saving' || s?.status === 'error') return s.status
              const d = live(drafts[r.member_id], r)
              if (!d || locked(r)) return null
              const e = evaluate(d, r, rubric, max)
              return invalid(e) || e.incomplete || !sameAsStored(e, d, r) ? 'unsaved' : null
            }}
          />
          <div data-testid="grader-main" className="flex min-w-0 flex-col gap-4">
            <nav data-testid="grader-nav" aria-label={t('grader.navLabel')} className="flex flex-wrap items-center gap-2">
              <Button testId="grader-prev" variant="secondary" size="sm" aria-keyshortcuts="k" disabled={index <= 0} onClick={prev}>
                {t('grader.prev')}
              </Button>
              <span data-testid="grader-position" className="text-sm tabular-nums text-fg-muted">
                {current ? t('grader.position', { n: index + 1, total: visible.length }) : '—'}
              </span>
              <Button testId="grader-next" variant="secondary" size="sm" aria-keyshortcuts="j" disabled={index < 0 || index >= visible.length - 1} onClick={next}>
                {t('grader.next')}
              </Button>
              {blocked && (
                <span data-testid="grader-blocked" role="alert" className="text-sm text-danger-fg">
                  {t('grader.blocked')}
                </span>
              )}
            </nav>
            <p data-testid="grader-announce" aria-live="polite" className="sr-only">
              {current ? t('grader.announce', { name: current.name, n: index + 1, total: visible.length }) : ''}
            </p>
            {current ? (
              <>
                <Work row={current} closesAt={queue.assignment.closes_at} />
                <GradePanel
                  orgId={orgId}
                  classId={classId}
                  row={current}
                  rubric={rubric}
                  max={max}
                  draft={draftOf(current)}
                  readOnly={readOnly}
                  save={saves[current.member_id]}
                  checked={checked[current.member_id] === true}
                  active={active}
                  num={num}
                  onDraft={(fn) => update(current, fn)}
                  onCheck={() => setChecked((c) => ({ ...c, [current.member_id]: true }))}
                  onFlush={() => void flush(current.member_id)}
                  onLater={() => later(current.member_id)}
                  onPick={(ci, levelId) => {
                    pick(current, ci, levelId)
                    setActiveFor({ id: current.member_id, index: ci })
                  }}
                  onFocusCriterion={(ci) => setActiveFor({ id: current.member_id, index: ci })}
                  onRubricKey={onRubricKey}
                />
              </>
            ) : (
              <p data-testid="grader-filter-empty" className="text-sm text-fg-muted">
                {t('grader.filterEmpty')}
              </p>
            )}
          </div>
        </div>
      )}
      <ConfirmModal
        testId="grader-leave"
        open={blocker.status === 'blocked'}
        title={t('grader.leave.title')}
        body={t('grader.leave.body')}
        confirmLabel={t('grader.leave.confirm')}
        pending={false}
        onConfirm={() => blocker.proceed?.()}
        onClose={() => blocker.reset?.()}
      />
    </div>
  )
}

function Shortcuts() {
  const { t } = useI18n()
  const items = [
    ['j', 'grader.shortcuts.next'],
    ['k', 'grader.shortcuts.prev'],
    ['1–9', 'grader.shortcuts.digits'],
    ['↑ ↓ ← →', 'grader.shortcuts.arrows'],
    ['g', 'grader.shortcuts.grade'],
    ['c', 'grader.shortcuts.comment'],
    ['Échap', 'grader.shortcuts.escape'],
    ['?', 'grader.shortcuts.help'],
  ] as const
  return (
    <section id="grader-shortcuts" data-testid="grader-shortcuts" aria-labelledby="grader-shortcuts-title" className="rounded-2xl border border-border bg-surface p-4 text-sm shadow-sm">
      <h2 id="grader-shortcuts-title" data-testid="grader-shortcuts-title" className="mb-2 font-semibold">
        {t('grader.shortcuts.toggle')}
      </h2>
      <dl data-testid="grader-shortcuts-list" className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {items.map(([k, label], i) => (
          <div key={label} data-testid={`grader-shortcuts-${i}`} className="contents">
            <dt data-testid={`grader-shortcuts-${i}-key`} className="text-end">
              <kbd data-testid={`grader-shortcuts-${i}-kbd`} dir="ltr" className="rounded border border-border bg-surface-muted px-1.5 font-mono text-xs">
                {k === 'Échap' ? t('grader.shortcuts.escapeKey') : k}
              </kbd>
            </dt>
            <dd data-testid={`grader-shortcuts-${i}-label`}>{t(label)}</dd>
          </div>
        ))}
      </dl>
      <p data-testid="grader-shortcuts-hint" className="mt-2 text-fg-muted">
        {t('grader.shortcuts.hint')}
      </p>
    </section>
  )
}

function StudentList({
  rows,
  current,
  filtering,
  onFilter,
  onPick,
  markOf,
}: {
  rows: GradingRow[]
  current: GradingRow | null
  filtering: boolean
  onFilter: (on: boolean) => void
  onPick: (r: GradingRow) => void
  markOf: (r: GradingRow) => 'saving' | 'error' | 'unsaved' | null
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <aside data-testid="grader-list" aria-labelledby="grader-list-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm lg:max-h-[80dvh] lg:overflow-y-auto">
      <h2 id="grader-list-title" data-testid="grader-list-title" className="font-semibold">
        {t('grader.students')}
      </h2>
      <Checkbox testId="grader-filter" label={t('grader.filter')} checked={filtering} onChange={(e) => onFilter(e.target.checked)} />
      <ul data-testid="grader-students" className="flex flex-col gap-1">
        {rows.map((r) => {
          const id = `grader-student-${r.member_id}`
          const state = rowState(r)
          const mark = markOf(r)
          const here = current?.member_id === r.member_id
          return (
            <li key={r.member_id} data-testid={`${id}-item`}>
              <button
                type="button"
                data-testid={id}
                aria-current={here ? 'true' : undefined}
                onClick={() => onPick(r)}
                className={cn('flex w-full flex-col gap-0.5 rounded-lg px-2 py-1.5 text-start text-sm hover:bg-surface-muted', here && 'bg-brand-subtle')}
              >
                <span data-testid={`${id}-line`} className="flex w-full items-center gap-2">
                  <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 truncate font-medium">
                    {r.name}
                  </span>
                  <Badge testId={`${id}-state`} tone={STATE_TONE[state]}>
                    {t(`grader.state.${state}`)}
                  </Badge>
                </span>
                {(r.extension_until || mark) && (
                  <span data-testid={`${id}-meta`} className="flex flex-wrap gap-x-2 text-xs text-fg-muted">
                    {r.extension_until && <span data-testid={`${id}-extension`}>{t('grader.extension', { date: fmt.dateTime(r.extension_until, 'short') })}</span>}
                    {mark && (
                      <span data-testid={`${id}-mark`} className={mark === 'error' ? 'text-danger-fg' : undefined}>
                        {t(`grader.mark.${mark}`)}
                      </span>
                    )}
                  </span>
                )}
              </button>
            </li>
          )
        })}
      </ul>
    </aside>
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
                      <img data-testid={`${id}-preview`} src={f.url} alt={f.name} loading="lazy" className="max-h-80 max-w-full self-start rounded-lg border border-border object-contain" />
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

interface GradePanelProps {
  orgId: string
  classId: string
  row: GradingRow
  rubric: AttachedRubric | null
  max: number
  draft: GradeDraft
  readOnly: boolean
  save: SaveState | undefined
  checked: boolean
  active: number
  num: (n: number) => string
  onDraft: (fn: (d: GradeDraft) => GradeDraft) => void
  onCheck: () => void
  onFlush: () => void
  onLater: () => void
  onPick: (ci: number, levelId: string) => void
  onFocusCriterion: (ci: number) => void
  onRubricKey: (e: ReactKeyboardEvent, ci: number, j: number) => void
}

function GradePanel(p: GradePanelProps) {
  const { t } = useI18n()
  const { row, rubric, max, draft, num } = p
  const locked = p.readOnly || row.override !== null
  const e = evaluate(draft, row, rubric, max)
  const useRubric = rubric !== null && draft.mode === 'rubric'
  const leave = () => {
    p.onCheck()
    p.onFlush()
  }
  return (
    <section data-testid="grader-grade" aria-labelledby="grader-grade-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="grader-grade-head" className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="grader-grade-title" data-testid="grader-grade-title" className="font-semibold">
          {t('grader.grade')}
        </h2>
        <SaveStatus row={row} e={e} draft={draft} save={p.save} locked={locked} onRetry={p.onFlush} />
      </div>
      <Stored row={row} max={max} orgId={p.orgId} classId={p.classId} />
      {rubric && (
        <div data-testid="grader-mode" role="group" aria-label={t('grader.mode.label')} className="flex flex-wrap gap-2">
          {(['rubric', 'points'] as const).map((m) => (
            <Button
              key={m}
              testId={`grader-mode-${m}`}
              size="sm"
              variant={draft.mode === m ? 'primary' : 'secondary'}
              aria-pressed={draft.mode === m}
              disabled={locked}
              onClick={() => p.onDraft((d) => inMode(d, m, row, rubric, num))}
            >
              {t(`grader.mode.${m}`)}
            </Button>
          ))}
        </div>
      )}
      {useRubric ? (
        <RubricScorer {...p} e={e} locked={locked} leave={leave} />
      ) : (
        <div data-testid="grader-points-row" className="max-w-[12rem]">
          <label data-testid="grader-points-label" htmlFor="grader-points" className="mb-1.5 block text-sm font-medium">
            {t('grader.points', { max: num(max) })}
          </label>
          <input
            id="grader-points"
            data-testid="grader-points"
            inputMode="decimal"
            dir="ltr"
            maxLength={8}
            value={draft.points}
            disabled={locked}
            aria-invalid={(p.checked && e.pointsInvalid) || undefined}
            aria-describedby={p.checked && e.pointsInvalid ? 'grader-points-error' : undefined}
            onChange={(ev) => p.onDraft((d) => ({ ...d, points: ev.target.value, touched: true }))}
            onBlur={leave}
            onKeyDown={(ev) => {
              if (ev.key === 'Enter') {
                ev.preventDefault()
                leave()
              }
            }}
            className="h-10 w-full rounded-lg border border-border-strong bg-surface px-3 text-end text-sm tabular-nums focus-visible:border-ring focus-visible:outline-hidden disabled:opacity-50 aria-[invalid=true]:border-danger"
          />
          {p.checked && e.pointsInvalid && (
            <p id="grader-points-error" data-testid="grader-points-error" role="alert" className="mt-1 text-sm text-danger-fg">
              {t('grader.error.points')}
            </p>
          )}
        </div>
      )}
      <Textarea
        testId="grader-comment"
        label={t('grader.comment')}
        dir="auto"
        rows={3}
        maxLength={GRADE_COMMENT_MAX}
        value={draft.comment}
        disabled={locked}
        onChange={(ev) => {
          p.onDraft((d) => ({ ...d, comment: ev.target.value }))
          p.onLater()
        }}
        onBlur={p.onFlush}
      />
    </section>
  )
}

function RubricScorer(p: GradePanelProps & { e: Evaluation; locked: boolean; leave: () => void }) {
  const { t } = useI18n()
  const { rubric, draft, e, num, max } = p
  if (!rubric) return null
  return (
    <div data-testid="grader-rubric" className="flex flex-col gap-4">
      <ol data-testid="grader-criteria" className="flex flex-col gap-4">
        {rubric.criteria.map((c, ci) => {
          const id = `grader-c${ci}`
          const chosen = draft.levels[c.id]
          const cmax = criterionMax(c)
          const bad = p.checked && e.overridesInvalid.includes(c.id)
          return (
            <li key={c.id} data-testid={id} aria-current={p.active === ci ? 'step' : undefined} className={cn('flex flex-col gap-2 rounded-xl border border-border p-3', p.active === ci && !p.locked && 'border-ring')}>
              <div data-testid={`${id}-head`} className="flex flex-wrap items-baseline justify-between gap-2">
                <h3 id={`${id}-title`} data-testid={`${id}-title`} dir="auto" className="text-sm font-semibold">
                  {c.title}
                </h3>
                <span data-testid={`${id}-max`} className="text-xs text-fg-muted">
                  {t('grader.criterionMax', { max: num(cmax) })}
                </span>
              </div>
              <div data-testid={`${id}-levels`} role="group" aria-labelledby={`${id}-title`} className="flex flex-wrap gap-2">
                {c.levels.map((l, j) => (
                  <button
                    key={l.id}
                    type="button"
                    data-testid={`${id}-l${j}`}
                    aria-pressed={chosen === l.id}
                    aria-keyshortcuts={j < 9 ? String(j + 1) : undefined}
                    disabled={p.locked}
                    tabIndex={chosen === l.id || (!c.levels.some((x) => x.id === chosen) && j === 0) ? 0 : -1}
                    onClick={() => p.onPick(ci, l.id)}
                    onFocus={() => p.onFocusCriterion(ci)}
                    onKeyDown={(ev) => p.onRubricKey(ev, ci, j)}
                    className={cn(
                      'flex min-w-24 flex-col items-start rounded-lg border px-3 py-1.5 text-start text-sm focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-60',
                      chosen === l.id ? 'border-brand bg-brand-subtle font-semibold' : 'border-border-strong hover:bg-surface-muted',
                    )}
                  >
                    <span data-testid={`${id}-l${j}-title`} dir="auto">
                      {j < 9 && (
                        <span data-testid={`${id}-l${j}-key`} aria-hidden="true" className="me-1 text-xs text-fg-muted">
                          {j + 1}
                        </span>
                      )}
                      {l.title}
                    </span>
                    <span data-testid={`${id}-l${j}-points`} className="text-xs tabular-nums text-fg-muted">
                      {t('grader.levelPoints', { points: num(l.points) })}
                    </span>
                    {l.description && (
                      <span data-testid={`${id}-l${j}-description`} dir="auto" className="text-xs font-normal text-fg-muted">
                        {l.description}
                      </span>
                    )}
                  </button>
                ))}
              </div>
              <div data-testid={`${id}-extra`} className="grid gap-2 sm:grid-cols-[8rem_minmax(0,1fr)]">
                <div data-testid={`${id}-override-field`} className="flex flex-col gap-1">
                  <label data-testid={`${id}-override-label`} htmlFor={`${id}-override`} className="text-xs font-medium">
                    {t('grader.override', { max: num(cmax) })}
                  </label>
                  <input
                    id={`${id}-override`}
                    data-testid={`${id}-override`}
                    aria-label={t('grader.overrideLabel', { title: c.title, max: num(cmax) })}
                    inputMode="decimal"
                    dir="ltr"
                    maxLength={8}
                    value={draft.overrides[c.id] ?? ''}
                    disabled={p.locked}
                    aria-invalid={bad || undefined}
                    onChange={(ev) => p.onDraft((d) => ({ ...d, touched: true, overrides: { ...d.overrides, [c.id]: ev.target.value } }))}
                    onBlur={p.leave}
                    onKeyDown={(ev) => {
                      if (ev.key === 'Enter') {
                        ev.preventDefault()
                        p.leave()
                      }
                    }}
                    className="h-8 w-full rounded-lg border border-border-strong bg-surface px-2 text-end text-sm tabular-nums focus-visible:border-ring focus-visible:outline-hidden disabled:opacity-50 aria-[invalid=true]:border-danger"
                  />
                  {bad && (
                    <span data-testid={`${id}-override-error`} role="alert" className="text-xs text-danger-fg">
                      {t('grader.error.override')}
                    </span>
                  )}
                </div>
                <Textarea
                  testId={`${id}-note`}
                  label={t('grader.note')}
                  aria-label={t('grader.noteLabel', { title: c.title })}
                  dir="auto"
                  rows={1}
                  maxLength={CRITERION_COMMENT_MAX}
                  value={draft.notes[c.id] ?? ''}
                  disabled={p.locked}
                  onChange={(ev) => {
                    p.onDraft((d) => ({ ...d, touched: true, notes: { ...d.notes, [c.id]: ev.target.value } }))
                    p.onLater()
                  }}
                  onBlur={p.onFlush}
                />
              </div>
            </li>
          )
        })}
      </ol>
      <div data-testid="grader-totals" className="flex flex-col gap-1 border-t border-border pt-3 text-sm">
        <span data-testid="grader-progress" className="text-fg-muted">
          {t('grader.progress', { scored: e.scored, total: e.criteria })}
        </span>
        <span data-testid="grader-total" aria-live="polite" className="font-semibold tabular-nums">
          {e.total === null ? t('grader.totalNone', { max: num(max) }) : t('grader.total', { total: num(e.total), max: num(max) })}
        </span>
        {e.raw !== null && e.raw > max && (
          <span data-testid="grader-capped" role="note" className="text-warning-fg">
            {t('grader.capped', { max: num(max), raw: num(e.raw) })}
          </span>
        )}
        {e.incomplete && (
          <span data-testid="grader-incomplete" className="text-fg-muted">
            {t('grader.incomplete')}
          </span>
        )}
      </div>
    </div>
  )
}

/** What is stored for the student: the server's value, or the override that decides the cell. */
function Stored({ row, max, orgId, classId }: { row: GradingRow; max: number; orgId: string; classId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  if (row.override) {
    return (
      <p data-testid="grader-overridden" role="note" className="flex flex-wrap items-center gap-x-2 rounded-lg bg-brand-subtle px-3 py-2 text-sm">
        <span data-testid="grader-overridden-text">
          {row.override.excused ? t('grader.excused') : t('grader.overridden', { value: row.override.value === null ? '—' : num(row.override.value), max: num(max) })}
        </span>
        <Link data-testid="grader-overridden-link" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'grades' }} className="font-medium text-accent hover:underline">
          {t('grader.toGradebook')}
        </Link>
      </p>
    )
  }
  return (
    <p data-testid="grader-stored" className="text-sm text-fg-muted">
      {row.value === null ? t('grader.storedNone') : t('grader.stored', { value: num(row.value), max: num(max) })}
    </p>
  )
}

function SaveStatus({ row, e, draft, save, locked, onRetry }: { row: GradingRow; e: Evaluation; draft: GradeDraft; save: SaveState | undefined; locked: boolean; onRetry: () => void }) {
  const { t } = useI18n()
  if (locked) return null
  const status =
    save?.status === 'saving'
      ? 'saving'
      : save?.status === 'error'
        ? 'error'
        : invalid(e)
          ? 'invalid'
          : e.incomplete
            ? 'incomplete'
            : !sameAsStored(e, draft, row)
              ? 'unsaved'
              : save?.status === 'saved'
                ? 'saved'
                : null
  return (
    <span data-testid="grader-status-box" className="flex flex-wrap items-center gap-2 text-sm">
      <span data-testid="grader-status" role="status" className={cn('text-fg-muted', status === 'error' && 'text-danger-fg', status === 'saved' && 'text-success-fg')}>
        {status && t(`grader.status.${status}`)}
      </span>
      {save?.status === 'error' && (
        <>
          <span data-testid="grader-error" role="alert" className="text-danger-fg">
            {t(errorMessageKey(save.error, GRADER_ERRORS))}
          </span>
          <Button testId="grader-retry" variant="ghost" size="sm" onClick={onRetry}>
            {t('grader.retry')}
          </Button>
        </>
      )}
    </span>
  )
}

