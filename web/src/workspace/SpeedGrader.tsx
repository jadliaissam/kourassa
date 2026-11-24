// The speed grader (M5-T04b, M5-T04c): the rows of a grading queue one at a
// time (the one shown and the "to grade only" filter are the caller's, in
// its URL), the work (the caller's), and the grade: the rubric's levels (an
// override and a comment per criterion) or plain points, and an overall
// comment. Saved as it goes, one row's saves in order; moving on never waits
// for a save nor drops one. Keyboard: j/k next/previous, 1–9 a level of the
// current criterion, c the comment, g the grade, ? the help; never while
// typing in a field. Used by an assignment's grader (its students) and a
// quiz question's (its answers). Spec: docs/specs/rubrics.md (Speed grader).
import { useBlocker } from '@tanstack/react-router'
import { useEffect, useEffectEvent, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { SegmentedControl } from '../ui/SegmentedControl'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Textarea } from '../ui/Textarea'
import { CRITERION_COMMENT_MAX, GRADE_COMMENT_MAX, type AssignmentGradeInput } from './assignments-api'
import { bodyOf, evaluate, initialDraft, inMode, invalid, rebased, sameAsStored, shortcutOf, type Evaluation, type GradeDraft, type Graded } from './grader'
import { criterionMax, type AttachedRubric } from './rubrics-api'

/** Comments are saved this long after the last keystroke (and when the field is left). */
export const COMMENT_DEBOUNCE_MS = 800

/** One row of a queue: a student of an assignment, an answer of a question. S: the caller's own row, for its work panel. */
export interface GraderRow<S> extends Graded {
  /** The row's id in the URL, the list and the saves. */
  id: string
  name: string
  /** Work waiting for a grade. */
  ungraded: boolean
  /** Its grade is decided elsewhere (an override): shown, not typed. */
  locked: boolean
  /** The most its grade can be. */
  max: number
  badge: { label: string; tone: 'neutral' | 'brand' | 'success' | 'warning' | 'danger' }
  /** A line under the name in the list (an extension, the attempt). */
  meta?: { testId: string; text: string }
  src: S
}

export interface GraderQueue<S> {
  rows: GraderRow<S>[]
  rubric: AttachedRubric | null
}

export interface SpeedGraderProps<S> {
  queue: GraderQueue<S>
  /** The queue as the cache holds it now (a save's answer is there before the next render). */
  read: () => GraderQueue<S> | undefined
  /** Reads the queue again (a refused write). */
  reload: () => void
  /** Stores a row's whole grade; the queue's cache holds its answer when it resolves. */
  save: (id: string, body: AssignmentGradeInput) => Promise<unknown>
  errors: Partial<Record<string, MessageKey>>
  /** The refusals after which the queue is read again. */
  reloadOn: string[]
  /** An emptied grade is stored as none (an assignment's cell); else a grade is never removed and a comment waits for one. */
  clearable: boolean
  archived: boolean
  readOnly: boolean
  /** The row shown and the filter: the caller's URL. */
  selected: string | undefined
  filtering: boolean
  onSelect: (id: string) => void
  onFilter: (on: boolean) => void
  title: string
  description: string
  texts: {
    list: string
    empty: string
    rubricChanged: string
    pointsError: string
    /** An emptied grade that cannot be cleared (clearable false). */
    clearedError?: string
    /** The row's noun: moving between rows, the shortcuts. */
    blocked: string
    navLabel: string
    nextShortcut: string
    prevShortcut: string
  }
  work: (row: GraderRow<S>) => ReactNode
  /** What is said of a locked row's grade (its override). */
  lockedNote?: (row: GraderRow<S>) => ReactNode
  /** An extra shown above the grade (the AI suggestion, M9-T05b); `apply` fills the row's form as an edit (never on a locked row): the grader's usual save follows. */
  assist?: (row: GraderRow<S>, apply: (fn: (d: GradeDraft) => GradeDraft) => void) => ReactNode
  /** The grading screen's layout (UX9-T05): the copy beside the grade (the grade in an aside from wide screens; on a phone the segments Copie, Grille and Commentaire), the copy's count in the header, the save buttons. Unset: the single column of the question grader. */
  review?: {
    /** "Copie 1 sur 11 à noter". */
    copy: (n: number, total: number, filtering: boolean) => string
    /** Under the grade, in the aside (the annotations' list). */
    side?: (row: GraderRow<S>) => ReactNode
    /** In the grade, under the total (the late penalty). */
    gradeNote?: (row: GraderRow<S>) => ReactNode
    texts: { tabs: string; copy: string; grid: string; comment: string; save: string; saveNext: string; inline: string }
  }
}

type SaveState = { status: 'saving' | 'saved' } | { status: 'error'; error: unknown }

/** The element a keystroke is typed into: shortcuts leave it alone. */
function typing(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true
  return el.tagName === 'INPUT' && !['checkbox', 'radio', 'button', 'submit', 'reset'].includes((el as HTMLInputElement).type)
}

export function SpeedGrader<S>(props: SpeedGraderProps<S>) {
  type Row = GraderRow<S>
  const { queue, archived, readOnly, clearable, errors } = props
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2, useGrouping: false })
  const rows = queue.rows
  const rubric = queue.rubric
  const search = { student: props.selected, ungraded: props.filtering }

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
  // A phone shows one part of the screen at a time: the copy, the grid or the comment.
  const [tab, setTab] = useState<'copy' | 'grid' | 'comment'>('copy')
  const root = useRef<HTMLDivElement>(null)

  // "À noter uniquement": the students to grade when it was turned on stay listed (so previous reaches the one just graded).
  const filtering = search.ungraded === true
  const [kept, setKept] = useState<Set<string>>(() => new Set(rows.filter((r) => r.ungraded).map((r) => r.id)))
  const visible = filtering ? rows.filter((r) => r.ungraded || kept.has(r.id) || r.id === search.student) : rows
  const current = rows.find((r) => r.id === search.student && visible.includes(r)) ?? visible[0] ?? null
  const index = current ? visible.indexOf(current) : -1

  /** A student's draft as it stands: theirs (following the stored grade while nothing is pending), else what is stored. */
  // Weighed against the row as the cache holds it now: a save's answer is there before this component's next render of the queue.
  const live = (d: GradeDraft | undefined, r: Row, rb: typeof rubric = rubric) => {
    if (!d) return undefined
    const now = props.read()?.rows.find((s) => s.id === r.id) ?? r
    return rebased(d, now, rb, now.max, num, clearable)
  }
  const draftOf = (r: Row) => live(drafts[r.id], r) ?? initialDraft(r, rubric, num)
  const locked = (r: Row) => readOnly || r.locked
  const weigh = (d: GradeDraft, r: Row, rb: typeof rubric = rubric) => evaluate(d, r, rb, r.max, clearable)

  /** The latest queue (a save's answer may have changed it since this render). */
  const latest = () => props.read()

  function update(r: Row, fn: (d: GradeDraft) => GradeDraft) {
    const id = r.id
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
    const row = q?.rows.find((s) => s.id === id)
    const raw = draftsRef.current[id]
    const d = q && row ? live(raw, row, q.rubric) : undefined
    if (!q || !row || !d || locked(row)) return Promise.resolve(true)
    const e = weigh(d, row, q.rubric)
    if (invalid(e)) return Promise.resolve(false)
    // Held: a comment without a grade where none can be stored without one; it stays on the page.
    if (sameAsStored(e, d, row) || e.held) {
      setSaves((s) => (s[id]?.status === 'error' ? { ...s, [id]: undefined } : s))
      return Promise.resolve(true)
    }
    setSaves((s) => ({ ...s, [id]: { status: 'saving' } }))
    const p = props
      .save(id, bodyOf(e, d))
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
          if (isApiError(error) && props.reloadOn.includes(error.code)) {
            if (error.code === 'rubric_changed' || error.code === 'no_rubric') setNotice('rubricChanged')
            props.reload()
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
      const row = q.rows.find((s) => s.id === id)
      if (!row || locked(row)) return false
      const d = rebased(raw, row, q.rubric, row.max, num, clearable)
      const e = weigh(d, row, q.rubric)
      if (invalid(e) || e.incomplete) return true
      // Leaving inside the app: a save on its way (sent below) finishes after the page; only a failed one, or a comment held for its grade, would be lost.
      return !sameAsStored(e, d, row) && (!leaving || e.held || saves[id]?.status === 'error')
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

  function go(target: Row | undefined) {
    if (!target || !current || target.id === current.id) return
    const d = live(draftsRef.current[current.id], current)
    if (d && !locked(current) && invalid(weigh(d, current))) {
      // An entry that is not a grade: stay, say so, go to it.
      setChecked((c) => ({ ...c, [current.id]: true }))
      setBlocked(true)
      root.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    setBlocked(false)
    void flush(current.id)
    if (filtering) setKept((k) => new Set(k).add(current.id))
    props.onSelect(target.id)
  }
  const next = () => go(visible[index + 1])
  const prev = () => go(visible[index - 1])

  function setFilter(on: boolean) {
    if (on) setKept(new Set([...rows.filter((r) => r.ungraded).map((r) => r.id), ...(current ? [current.id] : [])]))
    props.onFilter(on)
  }

  // The criterion the digits score: the one focused or last scored, else the first not scored yet.
  const [activeFor, setActiveFor] = useState<{ id: string; index: number } | null>(null)
  const firstUnscored = (r: Row) => {
    const d = draftOf(r)
    const i = rubric ? rubric.criteria.findIndex((c) => !c.levels.some((l) => l.id === d.levels[c.id])) : -1
    return i < 0 ? 0 : i
  }
  const active = current && activeFor?.id === current.id ? activeFor.index : current ? firstUnscored(current) : 0

  function pick(r: Row, ci: number, levelId: string) {
    if (!rubric || locked(r)) return
    const c = rubric.criteria[ci]!
    update(r, (d) => ({ ...d, mode: 'rubric', touched: true, levels: { ...d.levels, [c.id]: levelId } }))
    void flush(r.id)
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
      setActiveFor({ id: current.id, index: following })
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
      if (current) setActiveFor({ id: current.id, index: to })
      focusCriterion(to)
      return
    }
    const n = rubric.criteria[ci]!.levels.length
    const to = Math.min(Math.max(j + (step === 'fwd' ? 1 : -1), 0), n - 1)
    root.current?.querySelector<HTMLElement>(`[data-testid="grader-c${ci}-l${to}"]`)?.focus()
  }

  const failed = Object.entries(saves).filter(([id, s]) => s?.status === 'error' && id !== current?.id)
  const firstFailed = failed[0]
  const failedRow = firstFailed ? rows.find((r) => r.id === firstFailed[0]) : undefined
  const failedError = firstFailed?.[1]?.status === 'error' ? firstFailed[1].error : undefined

  return (
    <div ref={root} data-testid="grader" className="flex flex-col gap-4">
      <PageHeader
        testId="grader-header"
        title={props.title}
        description={props.description}
        actions={
          <Button testId="grader-shortcuts-toggle" variant="ghost" size="sm" aria-expanded={help} aria-controls="grader-shortcuts" onClick={() => setHelp((h) => !h)}>
            {t('grader.shortcuts.toggle')}
          </Button>
        }
      />
      {help && <Shortcuts next={props.texts.nextShortcut} prev={props.texts.prevShortcut} />}
      {notice === 'rubricChanged' && (
        <p data-testid="grader-rubric-changed" role="alert" className="rounded-lg border border-warning/40 bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {props.texts.rubricChanged}
        </p>
      )}
      {failedRow && (
        <div data-testid="grader-failed" role="alert" className="flex flex-wrap items-center gap-2 rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
          <span data-testid="grader-failed-message" dir="auto" className="min-w-0 flex-1">
            {t('grader.failed', { name: failedRow.name, reason: t(errorMessageKey(failedError, errors)) })}
          </span>
          <Button testId="grader-failed-open" variant="secondary" size="sm" onClick={() => go(failedRow)}>
            {t('grader.failedOpen', { name: failedRow.name })}
          </Button>
          <Button testId="grader-failed-retry" variant="ghost" size="sm" onClick={() => void flush(failedRow.id)}>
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
        <EmptyState testId="grader-empty" icon="inbox" title={props.texts.empty} />
      ) : (
        <div data-testid="grader-layout" className={cn('grid gap-4', props.review ? 'lg:grid-cols-[14rem_minmax(0,1fr)]' : 'lg:grid-cols-[16rem_minmax(0,1fr)]')}>
          <StudentList
            title={props.texts.list}
            rows={visible}
            current={current}
            filtering={filtering}
            onFilter={setFilter}
            onPick={go}
            markOf={(r) => {
              const s = saves[r.id]
              if (s?.status === 'saving' || s?.status === 'error') return s.status
              const d = live(drafts[r.id], r)
              if (!d || locked(r)) return null
              const e = weigh(d, r)
              return invalid(e) || e.incomplete || !sameAsStored(e, d, r) ? 'unsaved' : null
            }}
          />
          <div data-testid="grader-main" className="flex min-w-0 flex-col gap-4">
            <nav data-testid="grader-nav" aria-label={props.texts.navLabel} className="flex flex-wrap items-center gap-2">
              <Button testId="grader-prev" variant="secondary" size="sm" aria-keyshortcuts="k" disabled={index <= 0} onClick={prev}>
                {t('grader.prev')}
              </Button>
              {props.review && current && (
                <span data-testid="grader-copy" className="text-sm font-medium">
                  {props.review.copy(index + 1, visible.length, filtering)}
                </span>
              )}
              <span data-testid="grader-position" className={cn('text-sm tabular-nums text-fg-muted', props.review && 'sr-only')}>
                {current ? t('grader.position', { n: index + 1, total: visible.length }) : '—'}
              </span>
              <Button testId="grader-next" variant="secondary" size="sm" aria-keyshortcuts="j" disabled={index < 0 || index >= visible.length - 1} onClick={next}>
                {t('grader.next')}
              </Button>
              {blocked && (
                <span data-testid="grader-blocked" role="alert" className="text-sm text-danger-fg">
                  {props.texts.blocked}
                </span>
              )}
            </nav>
            <p data-testid="grader-announce" aria-live="polite" className="sr-only">
              {/* Two rows of one name (a student's attempts): the row's line tells them apart. */}
              {current
                ? t('grader.announce', {
                    name: current.meta && rows.some((r) => r !== current && r.name === current.name) ? `${current.name} (${current.meta.text})` : current.name,
                    n: index + 1,
                    total: visible.length,
                  })
                : ''}
            </p>
            {current ? (
              <>
                {props.review && (
                  <SegmentedControl
                    testId="grader-tabs"
                    label={props.review.texts.tabs}
                    fill
                    className="md:hidden"
                    value={tab}
                    onChange={(v) => setTab(v as typeof tab)}
                    options={[
                      { value: 'copy', label: props.review.texts.copy },
                      { value: 'grid', label: props.review.texts.grid },
                      { value: 'comment', label: props.review.texts.comment },
                    ]}
                  />
                )}
                <div data-testid="grader-split" className={cn(props.review ? 'grid gap-4 xl:grid-cols-[minmax(0,1fr)_26rem] xl:items-start' : 'contents')}>
                  <div data-testid="grader-copy-panel" className={cn(props.review ? 'flex min-w-0 flex-col gap-4' : 'contents', props.review && tab !== 'copy' && 'max-md:hidden')}>
                    {props.work(current)}
                  </div>
                  <div data-testid="grader-aside" className={cn(props.review ? 'flex min-w-0 flex-col gap-4 xl:sticky xl:top-4' : 'contents', props.review && tab === 'copy' && 'max-md:hidden')}>
                {props.assist?.(current, (fn) => {
                  if (locked(current)) return
                  update(current, fn)
                  setBlocked(false)
                })}
                <GradePanel
                  row={current}
                  rubric={rubric}
                  max={current.max}
                  clearable={clearable}
                  errors={errors}
                  pointsError={props.texts.pointsError}
                  clearedError={props.texts.clearedError ?? props.texts.pointsError}
                  lockedNote={props.lockedNote?.(current)}
                  draft={draftOf(current)}
                  readOnly={readOnly}
                  save={saves[current.id]}
                  checked={checked[current.id] === true}
                  active={active}
                  num={num}
                  onDraft={(fn) => update(current, fn)}
                  onCheck={() => setChecked((c) => ({ ...c, [current.id]: true }))}
                  onFlush={() => void flush(current.id)}
                  onLater={() => later(current.id)}
                  onPick={(ci, levelId) => {
                    pick(current, ci, levelId)
                    setActiveFor({ id: current.id, index: ci })
                  }}
                  onFocusCriterion={(ci) => setActiveFor({ id: current.id, index: ci })}
                  onRubricKey={onRubricKey}
                  review={props.review ? { tab, note: props.review.gradeNote?.(current), texts: props.review.texts, canNext: index >= 0 && index < visible.length - 1, onNext: next } : undefined}
                />
                {props.review && (
                  <p data-testid="grader-shortcuts-inline" className="text-xs text-fg-muted max-md:hidden">
                    {props.review.texts.inline}
                  </p>
                )}
                {props.review?.side?.(current)}
                  </div>
                </div>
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

function Shortcuts({ next, prev }: { next: string; prev: string }) {
  const { t } = useI18n()
  const items: [string, string][] = [
    ['j', next],
    ['k', prev],
    ['1–9', t('grader.shortcuts.digits')],
    ['↑ ↓ ← →', t('grader.shortcuts.arrows')],
    ['g', t('grader.shortcuts.grade')],
    ['c', t('grader.shortcuts.comment')],
    ['Échap', t('grader.shortcuts.escape')],
    ['?', t('grader.shortcuts.help')],
  ]
  return (
    <section id="grader-shortcuts" data-testid="grader-shortcuts" aria-labelledby="grader-shortcuts-title" className="rounded-2xl border border-border bg-surface p-4 text-sm shadow-sm">
      <h2 id="grader-shortcuts-title" data-testid="grader-shortcuts-title" className="mb-2 font-semibold">
        {t('grader.shortcuts.toggle')}
      </h2>
      <dl data-testid="grader-shortcuts-list" className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {items.map(([k, label], i) => (
          <div key={k} data-testid={`grader-shortcuts-${i}`} className="contents">
            <dt data-testid={`grader-shortcuts-${i}-key`} className="text-end">
              <kbd data-testid={`grader-shortcuts-${i}-kbd`} dir="ltr" className="rounded border border-border bg-surface-muted px-1.5 font-mono text-xs">
                {k === 'Échap' ? t('grader.shortcuts.escapeKey') : k}
              </kbd>
            </dt>
            <dd data-testid={`grader-shortcuts-${i}-label`}>{label}</dd>
          </div>
        ))}
      </dl>
      <p data-testid="grader-shortcuts-hint" className="mt-2 text-fg-muted">
        {t('grader.shortcuts.hint')}
      </p>
    </section>
  )
}

function StudentList<S>({
  title,
  rows,
  current,
  filtering,
  onFilter,
  onPick,
  markOf,
}: {
  title: string
  rows: GraderRow<S>[]
  current: GraderRow<S> | null
  filtering: boolean
  onFilter: (on: boolean) => void
  onPick: (r: GraderRow<S>) => void
  markOf: (r: GraderRow<S>) => 'saving' | 'error' | 'unsaved' | null
}) {
  const { t } = useI18n()
  return (
    <aside data-testid="grader-list" aria-labelledby="grader-list-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm lg:max-h-[80dvh] lg:overflow-y-auto">
      <h2 id="grader-list-title" data-testid="grader-list-title" className="font-semibold">
        {title}
      </h2>
      <Checkbox testId="grader-filter" label={t('grader.filter')} checked={filtering} onChange={(e) => onFilter(e.target.checked)} />
      <ul data-testid="grader-students" className="flex flex-col gap-1">
        {rows.map((r) => {
          const id = `grader-student-${r.id}`
          const mark = markOf(r)
          const here = current?.id === r.id
          return (
            <li key={r.id} data-testid={`${id}-item`}>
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
                  <Badge testId={`${id}-state`} tone={r.badge.tone}>
                    {r.badge.label}
                  </Badge>
                </span>
                {(r.meta || mark) && (
                  <span data-testid={`${id}-meta`} className="flex flex-wrap gap-x-2 text-xs text-fg-muted">
                    {r.meta && <span data-testid={`${id}-${r.meta.testId}`}>{r.meta.text}</span>}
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

interface GradePanelProps {
  row: Graded & { locked: boolean }
  rubric: AttachedRubric | null
  max: number
  clearable: boolean
  errors: Partial<Record<string, MessageKey>>
  pointsError: string
  clearedError: string
  lockedNote: ReactNode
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
  /** The grading screen's extras: the phone's segment, the late penalty, the save buttons. */
  review?: { tab: 'copy' | 'grid' | 'comment'; note: ReactNode; texts: { save: string; saveNext: string }; canNext: boolean; onNext: () => void }
}

function GradePanel(p: GradePanelProps) {
  const { t } = useI18n()
  const { row, rubric, max, draft, num } = p
  const locked = p.readOnly || row.locked
  const e = evaluate(draft, row, rubric, max, p.clearable)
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
        <SaveStatus row={row} e={e} draft={draft} save={p.save} locked={locked} errors={p.errors} onRetry={p.onFlush} />
      </div>
      {row.locked && p.lockedNote ? p.lockedNote : <Stored row={row} max={max} />}
      <div data-testid="grader-grid-panel" className={cn('flex flex-col gap-4', p.review && p.review.tab === 'comment' && 'max-md:hidden')}>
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
            className="min-h-10 w-full rounded-lg border border-border-strong bg-surface px-3 text-end text-sm tabular-nums max-sm:min-h-12 max-sm:text-base focus-visible:border-ring focus-visible:outline-hidden disabled:opacity-50 aria-[invalid=true]:border-danger"
          />
          {p.checked && e.pointsInvalid && (
            <p id="grader-points-error" data-testid="grader-points-error" role="alert" className="mt-1 text-sm text-danger-fg">
              {e.cleared ? p.clearedError : p.pointsError}
            </p>
          )}
        </div>
      )}
      {p.review?.note}
      </div>
      <div data-testid="grader-comment-panel" className={cn('flex flex-col gap-4', p.review && p.review.tab === 'grid' && 'max-md:hidden')}>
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
        {p.review && (
          <div data-testid="grader-actions" className="flex flex-wrap gap-2">
            <Button testId="grader-save" variant="secondary" disabled={locked} onClick={leave}>
              {p.review.texts.save}
            </Button>
            <Button
              testId="grader-save-next"
              disabled={locked || !p.review.canNext}
              onClick={() => {
                p.onCheck()
                p.review?.onNext()
              }}
            >
              {p.review.texts.saveNext}
            </Button>
          </div>
        )}
      </div>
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
                    className="min-h-8 w-full rounded-lg border border-border-strong bg-surface px-2 text-end text-sm tabular-nums max-sm:min-h-12 max-sm:text-base focus-visible:border-ring focus-visible:outline-hidden disabled:opacity-50 aria-[invalid=true]:border-danger"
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

/** What is stored for the row: the server's value. */
function Stored({ row, max }: { row: Graded; max: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  return (
    <p data-testid="grader-stored" className="text-sm text-fg-muted">
      {row.value === null ? t('grader.storedNone') : t('grader.stored', { value: num(row.value), max: num(max) })}
    </p>
  )
}

function SaveStatus({ row, e, draft, save, locked, errors, onRetry }: { row: Graded; e: Evaluation; draft: GradeDraft; save: SaveState | undefined; locked: boolean; errors: Partial<Record<string, MessageKey>>; onRetry: () => void }) {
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
              ? e.held
                ? 'held'
                : 'unsaved'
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
            {t(errorMessageKey(save.error, errors))}
          </span>
          <Button testId="grader-retry" variant="ghost" size="sm" onClick={onRetry}>
            {t('grader.retry')}
          </Button>
        </>
      )}
    </span>
  )
}

