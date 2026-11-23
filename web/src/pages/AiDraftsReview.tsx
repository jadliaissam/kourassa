// The drafts' review screen (UX7-T08; QuestionDrafts and MQuestionDrafts;
// docs/specs/ai.md "Drafts review"). Desktop: the drafts' list with the status
// chips beside one draft at a time (answers, cited source, automatic checks).
// Phone: one draft at a time with a dots pager and a sticky action bar. Per
// draft: accept, edit then accept (the draft's form page), regenerate, discard;
// for the lot: accept the ready ones, discard all. The status filter is the
// URL's `?status=`, the draft in view its `?d=`. Live through `ai.request_done`
// (app/ai-api). No explanation field (drafts have none).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { PageHeader } from '../layouts/PageHeader'
import type { MessageKey } from '../i18n/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { SkeletonText } from '../ui/Skeleton'
import { StickyActionBar } from '../ui/StickyActionBar'
import { useIsPhone } from '../ui/useIsPhone'
import { useToast } from '../ui/toast-context'
import { courseQuery } from '../workspace/courses-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import {
  acceptDraft,
  acceptReadyDrafts,
  AI_DRAFT_STATUSES,
  discardAllDrafts,
  discardDraft,
  DRAFT_ERRORS,
  draftsKey,
  draftsWithCountsQuery,
  GENERATE_ERRORS,
  regenerateDraft,
  type AiDraft,
  type AiDraftCheck,
  type AiDraftStatus,
} from '../workspace/ai-drafts-api'

const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/courses/$courseId/ai-drafts')

const STATUS_TONE: Record<AiDraftStatus, BadgeTone> = { ready: 'success', review: 'warning', duplicate: 'danger', off_source: 'todo' }
const STATUS_ICON: Record<AiDraftStatus, IconName> = { ready: 'check', review: 'alertTriangle', duplicate: 'copy', off_source: 'link' }
const STATUS_DOT: Record<AiDraftStatus, string> = { ready: 'bg-success', review: 'bg-warning', duplicate: 'bg-danger', off_source: 'bg-orange' }

/** The checks the UI words (the others show the server's short note). */
const CHECK_CODES = [
  'right_answer',
  'distractors',
  'answers_in_choices',
  'bank_duplicate',
  'draft_duplicate',
  'language',
  'source_quote',
  'source_not_found',
  'source_missing',
  'source_unverified',
  'guidance',
  'blank_numbers',
] as const

/** A regenerate's refusals, beside the start's. */
const REGENERATE_ERRORS: Partial<Record<string, MessageKey>> = {
  ...GENERATE_ERRORS,
  regenerating: 'aiDrafts.error.regenerating',
  not_regenerable: 'aiDrafts.error.notRegenerable',
  not_found: 'aiGen.error.draftGone',
}

/** Accept-ready takes 50 drafts at most (the server's bound). */
const ACCEPT_READY_MAX = 50

/** A bulk call's 404 is the course, not one draft. */
const BULK_ERRORS: Partial<Record<string, MessageKey>> = { ...DRAFT_ERRORS, not_found: 'aiGen.error.courseGone' }

/** Essay and code drafts are graded by hand: a `ready` one is taken by "accept the ready ones" like the rest. */
const isManual = (d: AiDraft) => d.kind === 'essay' || d.kind === 'code'

/** The cloze prompt's blanks, `{{…}}` (authored or numbered), split from the text around them. */
const BLANK = /\{\{[^{}]*\}\}/g

function excerpt(d: AiDraft): string {
  const text = d.prompt_md.replace(BLANK, '…').replace(/```[\s\S]*?```/g, ' ').replace(/[*_`#>~]/g, '').replace(/\s+/g, ' ').trim()
  return text.length > 140 ? `${text.slice(0, 139)}…` : text
}

export function AiDraftsReviewPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId, courseId } = route.useParams()
  const search = route.useSearch()
  const navigate = useNavigate()
  const phone = useIsPhone()
  const status = search.status
  const course = useQuery(courseQuery(courseId))
  const all = useQuery(draftsWithCountsQuery(courseId))
  const filtered = useQuery({ ...draftsWithCountsQuery(courseId, status), enabled: status !== undefined })
  const view = status ? filtered : all
  const list = view.data?.drafts ?? []
  const counts = all.data?.counts
  const total = counts ? AI_DRAFT_STATUSES.reduce((n, s) => n + counts[s], 0) : 0
  // A regeneration replaces a draft under a new id: a `d` no longer listed keeps the place it had.
  const found = list.findIndex((d) => d.id === search.d)
  const [lastIndex, setLastIndex] = useState(0)
  if (found >= 0 && found !== lastIndex) setLastIndex(found)
  const selectedIndex = found >= 0 ? found : search.d ? Math.max(0, Math.min(lastIndex, list.length - 1)) : 0
  const [focusNew, setFocusNew] = useState(false)
  const current = list[selectedIndex]
  const select = (id: string | undefined) => void navigate({ to: '.', search: (s) => ({ ...s, d: id }), replace: true })
  const setStatus = (next: AiDraftStatus | undefined) => void navigate({ to: '.', search: { status: next }, replace: true })
  const nextAfter = (id: string) => {
    const i = list.findIndex((d) => d.id === id)
    return list[i + 1]?.id ?? list[i - 1]?.id
  }
  const bankSearch = { tab: 'questions' } as const
  const expires = all.data?.drafts.length ? all.data.drafts.reduce((min, d) => (d.expires_at < min ? d.expires_at : min), all.data.drafts[0]!.expires_at) : null
  const readyManual = (all.data?.drafts ?? []).filter((d) => d.status === 'ready' && isManual(d)).length
  const subtitle = [course.data?.title, total > 0 ? t('aiDrafts.count', { count: total }) : null, expires ? t('aiGen.expires', { when: fmt.dateTime(expires, 'short') }) : null]
    .filter(Boolean)
    .join(' · ')
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <PageHeader
        testId="drafts-header"
        title={t(phone ? 'aiDrafts.titlePhone' : 'aiDrafts.title')}
        description={subtitle || undefined}
        breadcrumb={
          <Breadcrumb
            testId="drafts-crumbs"
            label={t('course.breadcrumb')}
            items={[
              { id: 'bank', label: t('questions.bank'), href: `/workspace/${orgId}/courses/${courseId}?tab=questions`, back: true },
              { id: 'drafts', label: t('aiDrafts.titlePhone') },
            ]}
            onNavigate={() => void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId }, search: bankSearch })}
          />
        }
        actions={
          !phone && total > 0 ? (
            <BulkActions orgId={orgId} courseId={courseId} counts={counts} />
          ) : (
            <Link data-testid="drafts-generate-first" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }} search={bankSearch} className={buttonClasses('secondary', 'md')}>
              <Icon testId="drafts-generate-first-icon" name="sparkles" className="size-4" />
              {t('aiDrafts.generateMore')}
            </Link>
          )
        }
      />
      {all.isPending ? (
        <SkeletonText testId="drafts-loading" lines={6} />
      ) : all.isError ? (
        <FormError testId="drafts-error" message={t(errorMessageKey(all.error))} />
      ) : total === 0 ? (
        <EmptyState
          testId="drafts-empty"
          icon="inbox"
          title={t('aiDrafts.empty')}
          description={t('aiDrafts.emptyHint')}
          action={
            <Link data-testid="drafts-empty-bank" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }} search={bankSearch} className={buttonClasses('secondary', 'md')}>
              {t('questions.backToBank')}
            </Link>
          }
        />
      ) : (
        <div data-testid="drafts-body" className="flex min-w-0 flex-col gap-3">
          {phone && <BulkActions orgId={orgId} courseId={courseId} counts={counts} compact />}
          {readyManual > 0 && (
            <p data-testid="drafts-manual-note" className="flex items-start gap-2 rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
              <Icon testId="drafts-manual-note-icon" name="alertTriangle" className="mt-0.5 size-4 shrink-0" />
              {t('aiDrafts.manualNote', { count: readyManual })}
            </p>
          )}
          <div data-testid="drafts-filters-slot" className="max-md:-mx-4">
            <ChipRow testId="drafts-filters" label={t('aiDrafts.filters')}>
              <FilterChip testId="drafts-filter-all" pressed={!status} count={fmt.number(total)} onClick={() => setStatus(undefined)}>
                {t('aiDrafts.filter.all')}
              </FilterChip>
              {AI_DRAFT_STATUSES.map((s) =>
                counts && (counts[s] > 0 || status === s) ? (
                  <FilterChip key={s} testId={`drafts-filter-${s}`} pressed={status === s} count={fmt.number(counts[s])} onClick={() => setStatus(s)}>
                    {t(`aiDrafts.status.${s}`)}
                  </FilterChip>
                ) : null,
              )}
            </ChipRow>
          </div>
          {view.isPending ? (
            <SkeletonText testId="drafts-list-loading" lines={4} />
          ) : view.isError ? (
            <FormError testId="drafts-list-error" message={t(errorMessageKey(view.error))} />
          ) : !current ? (
            <p data-testid="drafts-none" className="text-body-sm text-fg-muted">
              {t('aiDrafts.noneInFilter')}
            </p>
          ) : (
            <div data-testid="drafts-review" className="grid min-w-0 gap-4 md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)] md:items-start">
              {phone ? (
                <Pager list={list} index={selectedIndex} onSelect={select} />
              ) : (
                <DraftList list={list} currentId={current.id} onSelect={select} />
              )}
              <DraftDetail
                key={current.id}
                orgId={orgId}
                courseId={courseId}
                draft={current}
                index={selectedIndex}
                total={list.length}
                phone={phone}
                onPrevious={selectedIndex > 0 ? () => select(list[selectedIndex - 1]!.id) : undefined}
                onNext={selectedIndex < list.length - 1 ? () => select(list[selectedIndex + 1]!.id) : undefined}
                focusOnMount={focusNew}
                onFocused={() => setFocusNew(false)}
                onGone={() => {
                  setFocusNew(true)
                  select(nextAfter(current.id))
                }}
              />
            </div>
          )}
        </div>
      )}
    </ProfessorShell>
  )
}

/** Accept the ready ones and discard all, with their results; the discard asks once more on the same button's place. */
function BulkActions({ orgId, courseId, counts, compact }: { orgId: string; courseId: string; counts?: Record<AiDraftStatus, number>; compact?: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const ready = counts?.ready ?? 0
  // The server takes 50 at most in one go.
  const readyShown = Math.min(ready, ACCEPT_READY_MAX)
  const total = counts ? AI_DRAFT_STATUSES.reduce((n, s) => n + counts[s], 0) : 0
  const size = compact ? 'sm' : 'md'
  const acceptReady = useMutation({
    mutationFn: () => acceptReadyDrafts(qc, courseId),
    onSuccess: ({ accepted, failed }) => {
      if (accepted > 0) toast.push({ kind: 'success', message: t('aiDrafts.acceptedN', { count: accepted }) })
      if (failed.length > 0) toast.push({ kind: 'error', message: t('aiDrafts.acceptFailed', { count: failed.length }) })
    },
  })
  const discardAll = useMutation({
    mutationFn: () => discardAllDrafts(qc, courseId),
    onSuccess: ({ discarded }) => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('aiDrafts.discardedN', { count: discarded }) })
    },
  })
  const error = acceptReady.error ?? discardAll.error
  return (
    <div data-testid="drafts-bulk" className={cn('flex flex-wrap items-center gap-2', compact && 'w-full')}>
      {confirming ? (
        <>
          <span data-testid="drafts-discard-all-ask" role="alert" className="text-body-sm font-medium text-danger-fg">
            {t('aiDrafts.discardAllAsk', { count: total })}
          </span>
          <Button testId="drafts-discard-all-confirm" variant="danger" size={size} loading={discardAll.isPending} onClick={() => discardAll.mutate()}>
            {t('aiDrafts.discardAllConfirm')}
          </Button>
          <Button testId="drafts-discard-all-cancel" variant="ghost" size={size} disabled={discardAll.isPending} onClick={() => setConfirming(false)}>
            {t('aiDrafts.cancel')}
          </Button>
        </>
      ) : (
        <>
          <Button
            testId="drafts-discard-all"
            variant="secondary"
            size={size}
            disabled={total === 0 || acceptReady.isPending}
            onClick={() => {
              acceptReady.reset()
              discardAll.reset()
              setConfirming(true)
            }}
          >
            <Icon testId="drafts-discard-all-icon" name="trash" className="size-4" />
            {t('aiDrafts.discardAll')}
          </Button>
          {!compact && (
            <Link data-testid="drafts-generate-more" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }} search={{ tab: 'questions' }} className={buttonClasses('secondary', size)}>
              <Icon testId="drafts-generate-more-icon" name="sparkles" className="size-4" />
              {t('aiDrafts.generateMore')}
            </Link>
          )}
          <Button
            testId="drafts-accept-ready"
            size={size}
            disabled={ready === 0}
            loading={acceptReady.isPending}
            onClick={() => {
              acceptReady.reset()
              discardAll.reset()
              acceptReady.mutate()
            }}
          >
            <Icon testId="drafts-accept-ready-icon" name="check" className="size-4" />
            {t('aiDrafts.acceptReady', { count: readyShown })}
          </Button>
        </>
      )}
      {error && <FormError testId="drafts-bulk-error" message={t(errorMessageKey(error, BULK_ERRORS))} />}
      {ready > ACCEPT_READY_MAX && (
        <span data-testid="drafts-bulk-cap" className="text-caption text-fg-muted">
          {t('aiDrafts.acceptReadyCap', { max: ACCEPT_READY_MAX })}
        </span>
      )}
    </div>
  )
}

function StatusBadge({ testId, status }: { testId: string; status: AiDraftStatus }) {
  const { t } = useI18n()
  return (
    <Badge testId={testId} tone={STATUS_TONE[status]} icon={STATUS_ICON[status]}>
      {t(`aiDrafts.status.${status}`)}
    </Badge>
  )
}

/** Desktop: the drafts, one button each (the one in view is `aria-current`). */
function DraftList({ list, currentId, onSelect }: { list: AiDraft[]; currentId: string; onSelect: (id: string) => void }) {
  const { t } = useI18n()
  return (
    <ul data-testid="drafts-list" aria-label={t('aiGen.drafts')} className="flex min-w-0 flex-col divide-y divide-border overflow-hidden rounded-2xl border border-border bg-surface shadow-sm">
      {list.map((d) => {
        const id = `drafts-item-${d.id}`
        const on = d.id === currentId
        return (
          <li key={d.id} data-testid={id} data-status={d.status} className="min-w-0">
            <button
              type="button"
              data-testid={`${id}-open`}
              aria-current={on ? 'true' : undefined}
              onClick={() => onSelect(d.id)}
              className={cn('flex w-full min-w-0 flex-col gap-1.5 px-4 py-3 text-start transition-colors motion-reduce:transition-none hover:bg-surface-subtle', on && 'bg-accent-subtle')}
            >
              <span data-testid={`${id}-excerpt`} dir="auto" className="line-clamp-2 text-body-sm font-medium">
                {excerpt(d) || t('questions.untitled')}
              </span>
              <span data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-1.5">
                <StatusBadge testId={`${id}-status`} status={d.status} />
                <span data-testid={`${id}-kind`} className="text-caption text-fg-muted">
                  {t(`questions.kind.${d.kind}`)}
                </span>
                {d.regenerating && (
                  <span data-testid={`${id}-regenerating`} className="text-caption text-fg-muted">
                    {t('aiDrafts.regenerating')}
                  </span>
                )}
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}

/** Phone: the pager's dots (the status colors) and "2 / 7". */
function Pager({ list, index, onSelect }: { list: AiDraft[]; index: number; onSelect: (id: string) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <div data-testid="drafts-pager" className="-mx-4 flex flex-wrap items-center justify-center gap-0.5 border-y border-border bg-surface px-4 py-1.5 md:hidden">
      {list.map((d, i) => (
        <button
          key={d.id}
          type="button"
          data-testid={`drafts-dot-${d.id}`}
          data-status={d.status}
          aria-current={i === index ? 'true' : undefined}
          aria-label={t('aiDrafts.goTo', { n: fmt.number(i + 1), status: t(`aiDrafts.status.${d.status}`) })}
          onClick={() => onSelect(d.id)}
          className="flex size-6 items-center justify-center"
        >
          <span data-testid={`drafts-dot-${d.id}-mark`} className={cn('h-2 rounded-pill', STATUS_DOT[d.status], i === index ? 'w-4.5' : 'w-2 opacity-55')} />
        </button>
      ))}
      <span data-testid="drafts-pager-position" className="ms-2 text-caption text-fg-muted tabular-nums">
        {fmt.number(index + 1)} / {fmt.number(list.length)}
      </span>
    </div>
  )
}

function DraftDetail({
  orgId,
  courseId,
  draft,
  index,
  total,
  phone,
  onPrevious,
  onNext,
  onGone,
  focusOnMount,
  onFocused,
}: {
  orgId: string
  courseId: string
  draft: AiDraft
  index: number
  total: number
  phone: boolean
  onPrevious?: () => void
  onNext?: () => void
  onGone: () => void
  focusOnMount: boolean
  onFocused: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const id = 'drafts-detail'
  // The draft is gone (accepted, discarded or expired elsewhere): say so, read the list again, move on.
  const gone = (err: unknown) => {
    if (isApiError(err) && err.code === 'not_found') {
      toast.push({ kind: 'error', message: t('aiGen.error.draftGone') })
      void qc.invalidateQueries({ queryKey: draftsKey(courseId) })
      onGone()
    }
  }
  const accept = useMutation({
    mutationFn: () => acceptDraft(qc, courseId, draft.id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('aiGen.accepted') })
      onGone()
    },
    onError: gone,
  })
  const discard = useMutation({
    mutationFn: () => discardDraft(qc, courseId, draft.id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('aiGen.discarded') })
      onGone()
    },
    onError: gone,
  })
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    if (focusOnMount) {
      heading.current?.focus()
      onFocused()
    }
  }, [focusOnMount, onFocused])
  const regenerate = useMutation({
    mutationFn: () => regenerateDraft(qc, courseId, draft.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('aiDrafts.regenerateStarted') }),
  })
  const busy = accept.isPending || discard.isPending
  const reset = () => {
    accept.reset()
    discard.reset()
    regenerate.reset()
  }
  const failure = accept.error ?? discard.error
  const n = fmt.number(index + 1)
  const edit = (
    <Link
      data-testid={`${id}-edit`}
      to="/workspace/$orgId/courses/$courseId/ai-drafts/$draftId"
      params={{ orgId, courseId, draftId: draft.id }}
      className={cn(buttonClasses('secondary', phone ? 'lg' : 'md'), phone && 'flex-1')}
    >
      {phone ? t('aiGen.edit') : (
        <>
          <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
          {t('aiDrafts.editAccept')}
        </>
      )}
    </Link>
  )
  const discardButton = phone ? (
    <IconButton testId={`${id}-discard`} label={t('aiGen.discardOf', { n })} icon="trash" tone="danger" variant="secondary" size="lg" disabled={busy} loading={discard.isPending} onClick={() => { reset(); discard.mutate() }} />
  ) : (
    <Button testId={`${id}-discard`} variant="ghost" disabled={busy} loading={discard.isPending} onClick={() => { reset(); discard.mutate() }}>
      <Icon testId={`${id}-discard-icon`} name="trash" className="size-4" />
      {t('aiGen.discard')}
    </Button>
  )
  const acceptButton = (
    <Button
      testId={`${id}-accept`}
      size={phone ? 'lg' : 'md'}
      className={phone ? 'flex-1' : undefined}
      disabled={busy}
      loading={accept.isPending}
      onClick={() => {
        reset()
        accept.mutate()
      }}
    >
      {!phone && <Icon testId={`${id}-accept-icon`} name="check" className="size-4" />}
      {t(phone || total <= 1 ? 'aiGen.accept' : 'aiDrafts.acceptNext')}
    </Button>
  )
  const regenerateButton = (
    <Button
      testId={`${id}-regenerate`}
      variant={phone ? 'secondary' : 'ghost'}
      size={phone ? 'sm' : 'md'}
      disabled={busy || draft.regenerating}
      loading={regenerate.isPending}
      onClick={() => {
        reset()
        regenerate.mutate()
      }}
    >
      <Icon testId={`${id}-regenerate-icon`} name="refresh" className="size-4" />
      {t('aiDrafts.regenerate')}
    </Button>
  )
  return (
    <div data-testid={id} data-draft={draft.id} data-status={draft.status} className="flex min-w-0 flex-col gap-3">
      <section data-testid={`${id}-card`} aria-label={t('aiDrafts.draftN', { n, total: fmt.number(total) })} className="flex min-w-0 flex-col gap-4 rounded-2xl border border-border bg-surface p-4 shadow-sm md:p-5">
        <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-2">
          <h2 ref={heading} tabIndex={-1} data-testid={`${id}-position`} className="text-caption font-normal text-fg-muted tabular-nums outline-none">
            {t('aiDrafts.draftN', { n, total: fmt.number(total) })}
          </h2>
          <Badge testId={`${id}-kind`} tone="blue">
            {t(`questions.kind.${draft.kind}`)}
          </Badge>
          <StatusBadge testId={`${id}-status`} status={draft.status} />
          <span data-testid={`${id}-points`} className="text-caption tabular-nums text-fg-muted">
            {t('questions.pointsValue', { points: fmt.number(draft.points) })}
          </span>
          <span data-testid={`${id}-meta-spacer`} className="flex-1" />
          {!phone && (
            <>
              <IconButton testId={`${id}-previous`} label={t('aiDrafts.previous')} icon="chevronLeft" mirror variant="secondary" size="sm" disabled={!onPrevious} onClick={onPrevious} />
              <IconButton testId={`${id}-next`} label={t('aiDrafts.next')} icon="chevronRight" mirror variant="secondary" size="sm" disabled={!onNext} onClick={onNext} />
            </>
          )}
        </div>
        <DraftBody id={`${id}-body`} draft={draft} />
        {draft.tags.length > 0 && (
          <div data-testid={`${id}-tags`} className="flex flex-wrap gap-1.5">
            {draft.tags.map((tag, i) => (
              <Badge key={`${tag}-${i}`} testId={`${id}-tag-${i}`} shape="tag">
                {tag}
              </Badge>
            ))}
          </div>
        )}
      </section>
      <div data-testid={`${id}-side`} className="grid min-w-0 gap-3 lg:grid-cols-2 lg:items-start">
        <SourceCard orgId={orgId} courseId={courseId} draft={draft} />
        <ChecksCard draft={draft} />
      </div>
      {draft.regenerating && (
        <p data-testid={`${id}-regenerating`} role="status" className="flex items-center gap-2 text-body-sm text-fg-muted">
          <Icon testId={`${id}-regenerating-icon`} name="refresh" className="size-4 motion-safe:animate-spin" />
          {t('aiDrafts.regeneratingHint')}
        </p>
      )}
      {failure != null && <FormError testId={`${id}-error`} message={t(errorMessageKey(failure, DRAFT_ERRORS))} />}
      {regenerate.isError && <FormError testId={`${id}-regenerate-error`} message={t(errorMessageKey(regenerate.error, REGENERATE_ERRORS))} />}
      {phone ? (
        <>
          <div data-testid={`${id}-regenerate-row`} className="flex justify-end">{regenerateButton}</div>
          <StickyActionBar testId={`${id}-bar`} label={t('aiDrafts.actions')} className="-mx-4">
            {discardButton}
            {edit}
            {acceptButton}
          </StickyActionBar>
        </>
      ) : (
        <div data-testid={`${id}-actions`} role="group" aria-label={t('aiDrafts.actions')} className="flex flex-wrap items-center gap-2">
          {discardButton}
          {regenerateButton}
          <span data-testid={`${id}-actions-spacer`} className="flex-1" />
          {edit}
          {acceptButton}
        </div>
      )}
    </div>
  )
}

/** The statement and the answer, as the bank's form would hold them; a cloze shows its blanks as blanks, the answers apart. */
function DraftBody({ id, draft }: { id: string; draft: AiDraft }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <div data-testid={id} className="flex min-w-0 flex-col gap-4">
      <div data-testid={`${id}-statement`} className="flex min-w-0 flex-col gap-1.5">
        <span data-testid={`${id}-statement-label`} className="text-caption font-semibold text-fg-muted">
          {t('aiDrafts.statement')}
        </span>
        {draft.kind === 'cloze' ? (
          <ClozePrompt id={`${id}-prompt`} source={draft.prompt_md} />
        ) : (
          <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
            <Markdown testId={`${id}-prompt`} source={draft.prompt_md} className="text-body" />
          </Suspense>
        )}
      </div>
      {(draft.kind === 'single' || draft.kind === 'multiple') && (
        <div data-testid={`${id}-answers`} className="flex flex-col gap-1.5">
          <span data-testid={`${id}-answers-label`} className="text-caption font-semibold text-fg-muted">
            {t(draft.kind === 'single' ? 'aiDrafts.choicesSingle' : 'aiDrafts.choicesMultiple')}
          </span>
          <ul data-testid={`${id}-choices`} className="flex flex-col gap-1.5">
            {draft.choices.map((c, i) => (
              <li
                key={c.id}
                data-testid={`${id}-choice-${i}`}
                data-correct={c.correct ? 'true' : 'false'}
                className="flex min-h-10 items-center gap-2.5 rounded-lg border border-border px-3 py-1.5 text-body-sm"
              >
                <span
                  data-testid={`${id}-choice-${i}-mark`}
                  aria-hidden="true"
                  className={cn('flex size-5.5 shrink-0 items-center justify-center rounded-md', c.correct ? 'bg-success-subtle text-success-fg' : 'border-[1.5px] border-border-strong')}
                >
                  {c.correct && <Icon testId={`${id}-choice-${i}-icon`} name="check" size={13} />}
                </span>
                <span data-testid={`${id}-choice-${i}-text`} dir="auto" className={cn('min-w-0', c.correct && 'font-medium')}>
                  {c.text}
                  {c.correct && <span data-testid={`${id}-choice-${i}-right`} className="sr-only"> ({t('aiGen.rightAnswer')})</span>}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {draft.kind === 'cloze' && (
        <div data-testid={`${id}-answers`} className="flex flex-col gap-1.5">
          <span data-testid={`${id}-answers-label`} className="text-caption font-semibold text-fg-muted">
            {t('aiDrafts.blanksAnswers')}
          </span>
          <ul data-testid={`${id}-blanks`} className="flex flex-col gap-1 text-body-sm">
            {draft.blanks.map((b, i) => (
              <li key={i} data-testid={`${id}-blank-${i}`} dir="auto">
                {t('aiGen.blank', {
                  n: fmt.number(i + 1),
                  answers: b.kind === 'list' ? (b.options ?? []).filter((o) => o.correct).map((o) => o.text).join(' · ') : (b.accepted ?? []).join(' · '),
                })}
              </li>
            ))}
          </ul>
          {draft.partial_credit && (
            <span data-testid={`${id}-partial`} className="text-caption text-fg-muted">
              {t('aiDrafts.partialCredit')}
            </span>
          )}
        </div>
      )}
      {(draft.kind === 'true_false' || draft.kind === 'numeric' || draft.kind === 'short_text') && (
        <p data-testid={`${id}-answer`} dir="auto" className="text-body-sm">
          {draft.kind === 'true_false'
            ? t('aiGen.answer', { answer: t(draft.value ? 'questions.true' : 'questions.false') })
            : draft.kind === 'numeric'
              ? t(draft.tolerance ? 'aiGen.answerTolerance' : 'aiGen.answer', {
                  answer: draft.number === null ? '—' : fmt.number(draft.number),
                  tolerance: fmt.number(draft.tolerance),
                })
              : t('aiGen.acceptedAnswers', { answers: draft.accepted.join(' · ') })}
        </p>
      )}
      {(draft.kind === 'essay' || draft.kind === 'code') && (
        <div data-testid={`${id}-manual`} className="flex flex-col gap-1 text-body-sm">
          {draft.kind === 'code' && draft.language && <p data-testid={`${id}-language`}>{t('aiGen.codeLanguage', { language: draft.language })}</p>}
          {draft.kind === 'essay' && draft.max_words > 0 && <p data-testid={`${id}-max-words`}>{t('aiGen.wordLimit', { n: fmt.number(draft.max_words) })}</p>}
          {draft.guidance ? (
            <p data-testid={`${id}-guidance`} dir="auto" className="whitespace-pre-wrap">
              {t('aiGen.notes', { notes: draft.guidance })}
            </p>
          ) : (
            <p data-testid={`${id}-no-guidance`} className="text-warning-fg">
              {t('aiDrafts.noGuidance')}
            </p>
          )}
          <p data-testid={`${id}-manual-hint`} className="text-caption text-fg-muted">
            {t('aiDrafts.manualHint')}
          </p>
        </div>
      )}
    </div>
  )
}

/** A cloze statement: each `{{…}}` (authored or numbered) is drawn as a numbered blank; the answers are listed apart. */
function ClozePrompt({ id, source }: { id: string; source: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const parts = source.split(BLANK)
  return (
    <p data-testid={id} dir="auto" className="whitespace-pre-wrap text-body leading-loose">
      {parts.map((text, i) => (
        <span key={i} data-testid={`${id}-part-${i}`}>
          {text}
          {i < parts.length - 1 && (
            <span
              data-testid={`${id}-blank-${i}`}
              role="img"
              aria-label={t('aiDrafts.blankN', { n: fmt.number(i + 1) })}
              className="mx-1 inline-block min-w-10 border-b-2 border-accent bg-accent-subtle px-1.5 text-center text-caption font-semibold text-accent-fg-strong tabular-nums"
            >
              {fmt.number(i + 1)}
            </span>
          )}
        </span>
      ))}
    </p>
  )
}

function SourceCard({ orgId, courseId, draft }: { orgId: string; courseId: string; draft: AiDraft }) {
  const { t } = useI18n()
  const id = 'drafts-source'
  const trail = [draft.source_chapter_title, draft.source_section_title, draft.source_item_title].filter(Boolean).join(' › ')
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex min-w-0 flex-col gap-2 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <h2 id={`${id}-title`} data-testid={`${id}-title`} className="text-heading-sm font-semibold">
        {t('aiDrafts.source')}
      </h2>
      {draft.source_quote ? (
        <>
          {trail && (
            <p data-testid={`${id}-trail`} dir="auto" className="text-caption text-fg-muted">
              {trail}
            </p>
          )}
          <blockquote data-testid={`${id}-quote`} dir="auto" className="border-s-[3px] border-accent bg-accent-subtle px-3 py-2 text-body-sm text-fg-secondary">
            « {draft.source_quote} »
          </blockquote>
          {draft.source_item_id && (
            <Link
              data-testid={`${id}-open`}
              to="/workspace/$orgId/courses/$courseId/items/$itemId"
              params={{ orgId, courseId, itemId: draft.source_item_id }}
              className="text-body-sm font-medium text-accent hover:underline"
            >
              {t('aiDrafts.openPage')}
            </Link>
          )}
        </>
      ) : (
        <p data-testid={`${id}-none`} className="text-body-sm text-fg-muted">
          {t('aiDrafts.noSource')}
        </p>
      )}
    </section>
  )
}

function ChecksCard({ draft }: { draft: AiDraft }) {
  const { t } = useI18n()
  const id = 'drafts-checks'
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex min-w-0 flex-col gap-1.5 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <h2 id={`${id}-title`} data-testid={`${id}-title`} className="text-heading-sm font-semibold">
        {t('aiDrafts.checks')}
      </h2>
      {draft.checks.length === 0 ? (
        <p data-testid={`${id}-none`} className="text-body-sm text-fg-muted">
          {t('aiDrafts.noChecks')}
        </p>
      ) : (
        <ul data-testid={`${id}-list`} className="flex flex-col">
          {draft.checks.map((c, i) => (
            <li key={`${c.code}-${i}`} data-testid={`${id}-${i}`} data-code={c.code} data-level={c.level} className="flex items-start gap-2 py-1 text-body-sm">
              <Icon testId={`${id}-${i}-icon`} name={c.level === 'ok' ? 'check' : 'alertTriangle'} className={cn('mt-0.5 size-4 shrink-0', c.level === 'ok' ? 'text-success-fg' : 'text-warning-fg')} />
              <span data-testid={`${id}-${i}-text`}>{checkText(c, t)}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function checkText(c: AiDraftCheck, t: (key: MessageKey) => string): string {
  const known = (CHECK_CODES as readonly string[]).includes(c.code)
  return known ? t(`aiDrafts.check.${c.code}.${c.level}` as MessageKey) : c.detail || c.code
}
