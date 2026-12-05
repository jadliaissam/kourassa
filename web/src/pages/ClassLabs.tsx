// The class's "TP" tab (M4-T01a, redesigned in UX10-T03; docs/specs/labs.md):
// its labs with the list read's figures (UX10-T01s: progress, grade): the
// filters' counts, a row per lab with its kind, state, dates and, once
// open, who finished. A new one is created by its title and kind (a live
// lab names one of the class's planned or open sessions) in the box at the
// top and opens in its editor; on a phone the box opens from a floating
// button and the rows are cards. Labs of another class are imported as
// drafts (M4-T08, ImportLabsDialog).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useMemo, useRef, useState, type FormEvent } from 'react'
import { meQuery } from '../auth/session'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { StackedProgressBar } from '../ui/ProgressBar'
import { RadioCardGroup } from '../ui/RadioCard'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { currentSessionsQuery } from '../workspace/attendance-api'
import { ImportLabsDialog } from './ImportLabsDialog'
import { LabCloseButton } from './LabCloseButton'
import { createLab, LAB_ERRORS, LAB_TITLE_MAX, labsQuery, sessionLabel, type LabKind, type LabState, type LabSummary } from '../workspace/labs-api'

type Filter = 'all' | 'normal' | 'live' | 'open' | 'draft' | 'closed'
const FILTERS: Filter[] = ['all', 'normal', 'live', 'open', 'draft', 'closed']
const LAB_ROUTE = '/workspace/$orgId/classes/$classId/labs/$labId'

function matches(l: LabSummary, f: Filter): boolean {
  switch (f) {
    case 'all':
      return true
    case 'normal':
    case 'live':
      return l.kind === f
    default:
      return l.state === f
  }
}

/** The state's label key: a live lab not yet opened is "Prévu" (planned for its session), a normal one "Brouillon". */
const stateKey = (l: Pick<LabSummary, 'kind' | 'state'>) => (l.kind === 'live' && l.state === 'draft' ? 'llist.state.planned' : (`labs.state.${l.state}` as const))
const STATE_TONE: Record<LabState, BadgeTone> = { draft: 'neutral', open: 'success', closed: 'warning' }
const stateTone = (l: Pick<LabSummary, 'kind' | 'state'>): BadgeTone => (l.kind === 'live' && l.state === 'draft' ? 'accent' : STATE_TONE[l.state])

export function LabsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const qc = useQueryClient()
  const navigate = useNavigate()
  const phone = useIsPhone()
  const list = useQuery(labsQuery(classId))
  const [title, setTitle] = useState('')
  const [kind, setKind] = useState<LabKind>('normal')
  const [session, setSession] = useState('')
  const [importing, setImporting] = useState(false)
  const [filter, setFilter] = useState<Filter>('all')
  const [formOpen, setFormOpen] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  // A read-only impersonation cannot write: no import, no creation.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  // A live lab: one of the class's planned or open sessions.
  const sessions = useQuery({ ...currentSessionsQuery(classId), enabled: !readOnly && kind === 'live' })
  const choices = (sessions.data ?? []).filter((s) => s.status === 'planned' || s.status === 'open')
  const create = useMutation({
    mutationFn: () => createLab(qc, classId, { title, kind, session_id: kind === 'live' ? session : null }),
    onSuccess: (l) => void navigate({ to: LAB_ROUTE, params: { orgId, classId, labId: l.id } }),
  })
  const ready = title.trim() !== '' && (kind === 'normal' || session !== '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !create.isPending) create.mutate()
  }
  const showForm = !readOnly && (!phone || formOpen)
  const openForm = () => {
    setFormOpen(true)
    // The form mounts on a phone: focus once it is there.
    setTimeout(() => {
      formRef.current?.scrollIntoView?.({ block: 'center' })
      formRef.current?.querySelector('input')?.focus()
    }, 0)
  }
  const labs = list.data
  const counts = useMemo(() => Object.fromEntries(FILTERS.map((f) => [f, (labs ?? []).filter((l) => matches(l, f)).length])) as Record<Filter, number>, [labs])
  const shown = useMemo(() => (labs ?? []).filter((l) => matches(l, filter)), [labs, filter])
  const plannedLive = (labs ?? []).filter((l) => l.kind === 'live' && l.state === 'draft').length
  return (
    <section data-testid="labs" aria-label={t('class.tab.labs')} aria-busy={list.isFetching} className={cn('flex flex-col gap-4', !readOnly && 'max-md:pb-20')}>
      <div data-testid="labs-heading" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="labs-heading-text" className="min-w-0">
          <h2 data-testid="labs-title" className="text-title-root md:text-title-1">
            {t('llist.title')}
          </h2>
          {labs && labs.length > 0 && (
            <p data-testid="labs-summary" className="text-body-sm text-fg-muted md:text-body">
              {[
                t('llist.summary', { count: labs.length }),
                counts.open > 0 ? t('llist.summaryOpen', { count: counts.open }) : '',
                plannedLive > 0 ? t('llist.summaryLive', { count: plannedLive }) : '',
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
          )}
        </div>
        {!readOnly && (
          <div data-testid="labs-import-row" className="flex flex-wrap gap-2">
            <Button testId="labs-import-open" variant="secondary" className="max-md:hidden" onClick={() => setImporting(true)}>
              <Icon testId="labs-import-open-icon" name="import" className="size-4" />
              {t('labs.import.open')}
            </Button>
          </div>
        )}
      </div>
      {phone && !readOnly && (
        <button type="button" data-testid="labs-import-open-phone" onClick={() => setImporting(true)} className="inline-flex min-h-11 items-center gap-2 self-start text-body-sm font-medium text-accent">
          <Icon testId="labs-import-open-phone-icon" name="import" className="size-4" />
          {t('labs.import.open')}
        </button>
      )}
      {!readOnly && <ImportLabsDialog classId={classId} open={importing} onClose={() => setImporting(false)} />}
      {readOnly && (
        <p data-testid="labs-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('llist.readOnly')}
        </p>
      )}
      {showForm && (
        <form
          ref={formRef}
          data-testid="labs-new"
          aria-label={t('llist.quickTitle')}
          noValidate
          onSubmit={submit}
          className="flex flex-col gap-3 rounded-2xl border border-dashed border-border-strong bg-surface p-4"
        >
          <div data-testid="labs-new-row" className="flex flex-wrap items-end gap-3">
            <div data-testid="labs-new-field" className="min-w-0 flex-1 basis-64">
              <Input testId="labs-new-title" label={t('labs.newTitle')} placeholder={t('labs.newPlaceholder')} dir="auto" value={title} maxLength={LAB_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
            </div>
            <Button testId="labs-new-submit" type="submit" variant="dark" disabled={!ready} loading={create.isPending}>
              <Icon testId="labs-new-icon" name="plus" className="size-4" />
              {t('labs.new')}
            </Button>
          </div>
          <RadioCardGroup
            testId="labs-new-kind"
            legend={t('labs.kind')}
            hideLegend
            name="labs-new-kind"
            layout="wrap"
            value={kind}
            onChange={(v) => setKind(v as LabKind)}
            options={[
              { value: 'normal', title: t('labs.kind.normal'), description: t('llist.kindNormal'), icon: 'upload' },
              { value: 'live', title: t('labs.kind.live'), description: t('llist.kindLive'), icon: 'live' },
            ]}
          />
          {kind === 'live' && (
            <Select
              testId="labs-new-session"
              label={t('labs.session')}
              value={session}
              options={[{ value: '', label: choices.length ? t('labs.sessionPick') : t('labs.sessionNone') }, ...choices.map((s) => ({ value: s.id, label: sessionLabel(s, fmt, t('attendance.wholeClass')) }))]}
              onChange={(e) => setSession(e.target.value)}
            />
          )}
          {kind === 'live' && (
            <p data-testid="labs-new-live-hint" className="text-xs text-fg-muted">
              {t('labs.liveHint')}
            </p>
          )}
          {create.isError && (
            <div data-testid="labs-new-failed">
              <FormError testId="labs-new-error" message={t(errorMessageKey(create.error, LAB_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {list.isPending ? (
        <div data-testid="labs-loading" aria-hidden="true" className="flex flex-col gap-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} testId={`labs-loading-row-${i}`} className="h-20 rounded-2xl" />
          ))}
        </div>
      ) : list.isError ? (
        <div data-testid="labs-failed" className="flex flex-wrap items-center gap-3">
          <FormError testId="labs-error" message={t(errorMessageKey(list.error, LAB_ERRORS))} />
          <Button testId="labs-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
            {t('llist.retry')}
          </Button>
        </div>
      ) : labs!.length === 0 ? (
        <EmptyState testId="labs-empty" icon="inbox" title={t('labs.empty')} description={t('labs.emptyHint')} />
      ) : (
        <div data-testid="labs-panel" className="flex min-w-0 flex-col md:rounded-2xl md:border md:border-border md:bg-surface md:shadow-sm">
          <div data-testid="labs-bar" className="max-md:-mx-4 md:px-4.5 md:py-3.5">
            <ChipRow testId="labs-filters" label={t('llist.filter.label')}>
              {FILTERS.map((f) => (
                <FilterChip key={f} testId={`labs-filter-${f}`} pressed={filter === f} count={fmt.number(counts[f])} onClick={() => setFilter(f)}>
                  {t(`llist.filter.${f}`)}
                </FilterChip>
              ))}
            </ChipRow>
          </div>
          {shown.length === 0 ? (
            <div data-testid="labs-nomatch-slot" className="p-4 md:border-t md:border-border">
              <EmptyState
                testId="labs-nomatch"
                icon="search"
                title={t('llist.noMatch')}
                action={
                  <Button testId="labs-clear" variant="secondary" onClick={() => setFilter('all')}>
                    {t('llist.clear')}
                  </Button>
                }
              />
            </div>
          ) : (
            <ul data-testid="labs-list" aria-label={t('llist.listLabel')} className="flex flex-col max-md:gap-2.5 md:divide-y md:divide-border md:border-t md:border-border">
              {shown.map((l) => (
                <LabRow key={l.id} l={l} orgId={orgId} classId={classId} phone={phone} readOnly={readOnly} />
              ))}
            </ul>
          )}
        </div>
      )}
      {!readOnly && phone && !formOpen && (
        <button
          type="button"
          data-testid="labs-new-floating"
          onClick={openForm}
          className={buttonClasses('primary', 'lg', 'fixed end-4 bottom-[calc(var(--bottom-bar-height,0px)+1rem)] z-20 w-auto rounded-pill px-5 shadow-lg md:hidden')}
        >
          <Icon testId="labs-new-floating-icon" name="plus" className="size-4" />
          {t('llist.newFloating')}
        </button>
      )}
    </section>
  )
}

function LabRow({ l, orgId, classId, phone, readOnly }: { l: LabSummary; orgId: string; classId: string; phone: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `labs-l-${l.id}`
  const live = l.kind === 'live'
  const p = l.progress
  const graded = Boolean(l.grade)
  const cancelled = l.session_status === 'cancelled' ? t('labs.sessionCancelled') : ''
  // An open live lab whose session has not started: students do not see it yet.
  const waiting = live && l.state === 'open' && l.session_status === 'planned' ? t('llist.meta.waitingSession') : ''
  // The manual close (owner 2026-12-05), above the row's link.
  const closeButton = !readOnly && l.state === 'open' && (
    <LabCloseButton classId={classId} lab={l} testId={`${id}-close`} label={t('labs.close')} size="sm" className="relative z-10" />
  )
  const kindBadge = (
    <Badge testId={`${id}-kind`} tone={live ? 'accent' : 'neutral'} icon={live ? 'live' : 'upload'}>
      {t(`labs.kind.${l.kind}`)}
    </Badge>
  )
  const stateBadge = (
    <Badge testId={`${id}-state`} tone={stateTone(l)}>
      {t(stateKey(l))}
    </Badge>
  )
  // The dates as the artboard words them.
  const sessionAt = l.session_at ? fmt.dateTime(l.session_at, 'short') : ''
  const period =
    l.opens_at && l.closes_at
      ? t('llist.meta.period', { from: fmt.dateTime(l.opens_at, 'short'), to: fmt.dateTime(l.closes_at, 'short') })
      : l.closes_at
        ? t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') })
        : l.opens_at
          ? t('llist.meta.since', { date: fmt.dateTime(l.opens_at, 'short') })
          : t('llist.meta.noDates')
  const when = live ? (sessionAt ? t('llist.meta.live', { date: sessionAt }) : '') : period
  const gradeText = graded ? (l.grade!.published_at ? t('llist.gradedPublished') : t('llist.gradedDraft')) : t('llist.notGraded')
  const progress = p && p.students > 0 ? p : null
  const pct = (n: number) => (progress ? (n / progress.students) * 100 : 0)
  const phoneWhen = live
    ? sessionAt
    : l.state === 'open' && l.closes_at
      ? t('llist.phone.until', { date: fmt.dateTime(l.closes_at, 'short') })
      : l.state === 'closed' && l.closes_at
        ? `${t('llist.phone.closedOn', { date: fmt.dateTime(l.closes_at, 'short') })}${graded ? ` · ${t('llist.phone.graded')}` : ''}`
        : l.closes_at
          ? t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') })
          : t('llist.meta.noDates')
  const link = (
    <Link
      data-testid={`${id}-open`}
      to={LAB_ROUTE}
      params={{ orgId, classId, labId: l.id }}
      dir="auto"
      className="min-w-0 break-words text-body font-semibold hover:text-accent after:absolute after:inset-0"
    >
      {l.title}
    </Link>
  )
  const bar = progress && (
    <StackedProgressBar
      testId={`${id}-progress`}
      className={phone ? 'w-full' : 'w-20'}
      label={t('llist.progressLabel')}
      valueText={t('llist.progressValue', { finished: progress.finished, students: progress.students, inProgress: progress.in_progress })}
      segments={[
        { value: pct(progress.finished), tone: 'success' },
        { value: pct(progress.in_progress), tone: 'accent-muted' },
      ]}
    />
  )
  if (phone) {
    return (
      <li data-testid={id} className="relative flex flex-col gap-1.5 rounded-xl border border-border bg-surface p-3.5">
        <div data-testid={`${id}-badges`} className="flex flex-wrap items-center gap-1.5">
          {kindBadge}
          {stateBadge}
        </div>
        {link}
        <span data-testid={`${id}-meta`} className="text-caption text-fg-muted tabular-nums">
          {[phoneWhen, waiting, cancelled].filter(Boolean).join(' · ')}
        </span>
        {closeButton && <div data-testid={`${id}-actions`}>{closeButton}</div>}
        {progress && (
          <>
            {bar}
            <span data-testid={`${id}-progress-text`} className="text-caption text-fg-muted tabular-nums">
              {t('llist.phoneProgress', { finished: fmt.number(progress.finished), inProgress: fmt.number(progress.in_progress), students: fmt.number(progress.students) })}
            </span>
          </>
        )}
      </li>
    )
  }
  return (
    <li data-testid={id} className="relative flex flex-wrap items-center gap-x-4 gap-y-3 px-4.5 py-4">
      <span data-testid={`${id}-tile`} aria-hidden="true" className={cn('flex size-9 shrink-0 items-center justify-center rounded-xl', live ? 'bg-accent-subtle text-accent' : 'bg-surface-muted text-fg-secondary')}>
        <Icon testId={`${id}-tile-icon`} name={live ? 'live' : 'terminal'} className="size-4.5" />
      </span>
      <div data-testid={`${id}-main`} className="min-w-0 flex-[1_1_22rem]">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          {link}
          {kindBadge}
          {stateBadge}
        </div>
        <div data-testid={`${id}-meta`} className="mt-1 text-caption text-fg-muted tabular-nums">
          {[t('labs.exercisesCount', { count: l.exercises }), l.state === 'draft' && !live ? t('llist.meta.prep') : '', when, waiting, cancelled].filter(Boolean).join(' · ')}
        </div>
      </div>
      <div data-testid={`${id}-status`} className="flex min-w-0 flex-[1_1_18rem] flex-wrap items-center gap-x-3 gap-y-1.5 text-body-sm">
        {progress ? (
          <>
            <span data-testid={`${id}-done`} className="inline-flex items-center gap-2">
              {bar}
              <strong data-testid={`${id}-finished`} className="tabular-nums">
                {fmt.number(progress.finished)}
              </strong>
              <span data-testid={`${id}-done-of`} className="text-fg-muted tabular-nums">
                {t('llist.doneOf', { total: fmt.number(progress.students), inProgress: fmt.number(progress.in_progress) })}
              </span>
            </span>
            <Badge testId={`${id}-grade`} tone="neutral">
              {gradeText}
            </Badge>
          </>
        ) : (
          <>
            <span data-testid={`${id}-unreleased`} className="text-fg-muted">
              {t('llist.notOpen')}
            </span>
            {graded && (
              <Badge testId={`${id}-grade`} tone="neutral">
                {gradeText}
              </Badge>
            )}
          </>
        )}
      </div>
      {closeButton}
      <Icon testId={`${id}-chevron`} name="chevronRight" className="size-4 text-fg-muted rtl:-scale-x-100" />
    </li>
  )
}
