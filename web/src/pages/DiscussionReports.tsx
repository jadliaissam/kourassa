// The reports review (UX3-T06, artboard DiscussionReports): the left column
// lists the reports (À traiter / Traités with counts, a card per report with
// its kind), the middle column reviews the picked one (the reporter and his
// note, the message in its context, the decision), the right column shows the
// author's semester, her history and the recent decisions.
// The reporter is shown here and only here, to the class's owner: the server
// sends these reads to the owner alone.
// Server: docs/specs/chat.md "Moderation v2 (UX3-T04s)".
import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type InfiniteData, type UseInfiniteQueryResult } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { ApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { FormError } from '../admin/period-ui'
import {
  chatReportsQuery,
  dmListKey,
  type DmList,
  type ChatReport,
  type ReportDecision,
  type ReportDecisionInput,
  type ReportDecisionKind,
  type ReportKind,
  type ReportReview,
  type ReportsPage,
  type ReportStatus,
} from '../app/chat-api'
import { shortName, chatDecisionsQuery, chatReportReviewQuery, DECISION_ERRORS, decideReport, detailsOf, kindOf, muteEndOk, muteUntil, type MuteChoice } from '../app/chat-reports-api'
import { conversationStamp } from '../app/chat-stamp'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { zonedToday } from './discussion-search'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { RadioCardGroup } from '../ui/RadioCard'
import { SegmentedControl } from '../ui/SegmentedControl'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { ChatAvatar } from './ChatConversation'

interface Props {
  classId: string
  /** An archived class, an impersonation or an inactive owner: the reports read, no decision is taken. */
  readOnly: boolean
  /** Set by the bell's link (a new value per navigation): the open reports again. */
  link: string | null
  /** The class channel at the reported message ("Voir dans la conversation"). */
  onJump: (messageId: string) => void
  /** "Retour aux discussions". */
  onBack: () => void
}

const TONES: Record<ReportDecisionKind, BadgeTone> = { delete: 'danger', mute: 'accent', warn: 'warning', dismiss: 'neutral' }

const firstName = (name: string) => name.trim().split(/\s+/)[0] ?? ''

export function DiscussionReportsMode(p: Props) {
  const { t } = useI18n()
  const [status, setStatus] = useState<ReportStatus>('open')
  const [seenLink, setSeenLink] = useState(p.link)
  if (p.link !== seenLink) {
    setSeenLink(p.link)
    if (p.link !== null) setStatus('open')
  }
  const [picked, setPicked] = useState<string | null>(null)
  const reports = useInfiniteQuery(chatReportsQuery(p.classId, status))
  const rows = useMemo(() => reports.data?.pages.flatMap((pg) => pg.reports) ?? [], [reports.data])
  const counts = reports.data?.pages[0]?.counts
  const current = rows.find((r) => r.id === picked) ?? rows[0] ?? null
  const siblings = current ? rows.filter((r) => r.message.id === current.message.id) : []
  const review = useQuery({ ...chatReportReviewQuery(p.classId, current?.id ?? ''), enabled: current !== null })
  const next = current && rows.length > 1 ? rows[(rows.findIndex((r) => r.id === current.id) + 1) % rows.length] : null
  const changeStatus = (s: ReportStatus) => {
    setStatus(s)
    setPicked(null)
  }
  return (
    <>
      <ReportsList p={p} status={status} onStatus={changeStatus} reports={reports} rows={rows} counts={counts} currentId={current?.id ?? null} onPick={setPicked} />
      <section data-testid="class-report-review" aria-label={t('chat.review.title')} className="flex h-136 min-w-0 flex-[999_1_440px] flex-col md:h-170">
        {reports.isPending ? (
          <div data-testid="class-report-review-loading-wrap" className="p-5">
            <SkeletonText testId="class-report-review-loading" lines={5} />
          </div>
        ) : current === null ? (
          <EmptyState testId="class-report-review-empty" icon="flag" title={t(status === 'open' ? 'chat.reports.emptyOpen' : 'chat.reports.emptyHandled')} />
        ) : (
          <ReviewPane
            key={current.id}
            classId={p.classId}
            report={current}
            reporters={[...new Set(siblings.map((r) => r.reporter.name))]}
            review={review.data ?? null}
            reviewState={review.isPending ? 'loading' : review.isError ? 'error' : 'ready'}
            reviewError={review.isError ? t(errorMessageKey(review.error)) : null}
            readOnly={p.readOnly}
            onJump={p.onJump}
            onLater={next ? () => setPicked(next.id) : null}
          />
        )}
      </section>
      <ModerationAside classId={p.classId} review={current ? (review.data ?? null) : null} loading={current !== null && review.isPending} />
    </>
  )
}

function ReportsList({
  p,
  status,
  onStatus,
  reports,
  rows,
  counts,
  currentId,
  onPick,
}: {
  p: Props
  status: ReportStatus
  onStatus: (s: ReportStatus) => void
  reports: UseInfiniteQueryResult<InfiniteData<ReportsPage>>
  rows: ChatReport[]
  counts: { open: number; handled: number } | undefined
  currentId: string | null
  onPick: (id: string) => void
}) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone()
  return (
    <aside data-testid="class-reports" aria-label={t('chat.reports.title')} className="flex min-w-0 flex-[1_1_300px] flex-col border-e border-border max-md:max-h-[36rem] md:h-170 md:max-w-85">
      <div data-testid="class-reports-head" className="px-4 pt-4 pb-2">
        <div data-testid="class-reports-title-row" className="flex items-center gap-1">
          <button
            type="button"
            data-testid="class-reports-back"
            aria-label={t('chat.reports.back')}
            onClick={p.onBack}
            className="-ms-2 grid size-9 place-items-center rounded-md text-fg hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
          >
            <Icon testId="class-reports-back-icon" name="chevronLeft" size={20} mirror />
          </button>
          <h1 data-testid="class-reports-title" className="font-display text-title-1-m font-semibold">
            {t('chat.reports.title')}
          </h1>
        </div>
        <p data-testid="class-reports-hint" className="mt-1 text-caption text-fg-muted">
          {t('chat.reports.hint')}
        </p>
        <SegmentedControl
          testId="class-reports-filter"
          label={t('chat.reports.filter')}
          semantics="tabs"
          fill
          className="mt-3"
          value={status}
          controls={() => 'class-reports-panel'}
          onChange={(v) => onStatus(v as ReportStatus)}
          options={[
            { value: 'open', label: t('chat.reports.open'), count: counts ? { text: String(counts.open), label: t('chat.reports.countLabel', { count: counts.open }) } : undefined },
            { value: 'handled', label: t('chat.reports.handled'), count: counts ? { text: String(counts.handled), label: t('chat.reports.countLabel', { count: counts.handled }) } : undefined },
          ]}
        />
      </div>
      <div data-testid="class-reports-body" id="class-reports-panel" role="tabpanel" aria-label={t(`chat.reports.${status}`)} className="min-h-0 flex-1 overflow-y-auto px-2 pt-1 pb-3">
        {reports.isPending ? (
          <div data-testid="class-reports-loading-wrap" className="px-3">
            <SkeletonText testId="class-reports-loading" lines={3} />
          </div>
        ) : reports.isError ? (
          <div data-testid="class-reports-error-wrap" className="px-3">
            <FormError testId="class-reports-error" message={t(errorMessageKey(reports.error))} />
          </div>
        ) : rows.length === 0 ? (
          <EmptyState testId="class-reports-empty" icon="flag" title={t(status === 'open' ? 'chat.reports.emptyOpen' : 'chat.reports.emptyHandled')} />
        ) : (
          <>
            <ul data-testid="class-reports-list" aria-label={t('chat.reports.title')} className="flex flex-col gap-0.5">
              {rows.map((r) => {
                const m = r.message
                const same = rows.filter((x) => x.message.id === m.id).length
                const active = r.id === currentId
                const T = `class-reports-row-${r.id}`
                return (
                  <li key={r.id} data-testid={T}>
                    <button
                      type="button"
                      data-testid={`${T}-open`}
                      aria-current={active || undefined}
                      onClick={() => onPick(r.id)}
                      className={cn('flex w-full gap-3 rounded-xl p-3 text-start focus-visible:shadow-glow focus-visible:outline-hidden', active ? 'bg-warning-subtle' : 'hover:bg-surface-muted')}
                    >
                      <ChatAvatar testId={`${T}-avatar`} name={m.sender?.name ?? null} toneKey={m.sender?.id} size={36} />
                      <span data-testid={`${T}-text`} className="flex min-w-0 flex-1 flex-col gap-[3px]">
                        <span data-testid={`${T}-top`} className="flex items-baseline gap-1.5">
                          <span data-testid={`${T}-sender`} dir="auto" className="min-w-0 flex-1 truncate text-body-sm font-semibold">
                            {m.sender?.name ?? t('chat.accountDeleted')}
                          </span>
                          <time data-testid={`${T}-at`} dateTime={r.created_at} title={fmt.dateTime(r.created_at)} className="shrink-0 text-micro text-fg-muted">
                            {conversationStamp(fmt, locale, tz, r.created_at)}
                          </time>
                        </span>
                        {m.deleted ? (
                          <span data-testid={`${T}-tombstone`} className="truncate text-body-sm text-fg-muted italic">
                            {t('chat.deletedUnknown')}
                          </span>
                        ) : (
                          <span data-testid={`${T}-body`} dir="auto" className="truncate text-body-sm text-fg-secondary">
                            {t('discussion.quote', { text: m.body || m.file?.name || '' })}
                          </span>
                        )}
                        <span data-testid={`${T}-badges`} className="flex flex-wrap items-center gap-1.5 text-micro">
                          <Badge testId={`${T}-kind`} tone="todo" shape="tag">
                            {t(`chat.report.kind.${kindOf(r)}`)}
                          </Badge>
                          <span data-testid={`${T}-meta`} className="text-fg-muted">
                            {t('chat.reports.cardMeta', { count: same })}
                          </span>
                          {r.handled_at && (
                            <Badge testId={`${T}-handled`} tone="success" shape="tag">
                              {t('chat.reports.handledAt', { date: fmt.dateTime(r.handled_at) })}
                            </Badge>
                          )}
                        </span>
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
            {reports.hasNextPage && (
              <Button testId="class-reports-more" variant="ghost" size="sm" className="mx-3" loading={reports.isFetchingNextPage} onClick={() => void reports.fetchNextPage()}>
                {t('chat.dm.more')}
              </Button>
            )}
          </>
        )}
      </div>
    </aside>
  )
}

interface ReviewProps {
  classId: string
  report: ChatReport
  reporters: string[]
  review: ReportReview | null
  reviewState: 'loading' | 'error' | 'ready'
  reviewError: string | null
  readOnly: boolean
  onJump: (messageId: string) => void
  onLater: (() => void) | null
}

function ReviewPane({ classId, report: r, reporters, review, reviewState, reviewError, readOnly, onJump, onLater }: ReviewProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const m = r.message
  const handled = r.handled_at !== null
  const details = detailsOf(r)
  const sender = m.sender?.name ?? t('chat.accountDeleted')
  const history = review?.history.filter((h) => h.id !== r.id) ?? []
  return (
    <>
      <div data-testid="class-report-review-head" className="flex flex-wrap items-center gap-2.5 border-b border-border px-5 py-3.5">
        <div data-testid="class-report-review-head-text" className="min-w-0 flex-1">
          <h2 data-testid="class-report-review-title" dir="auto" className="text-heading-lg font-semibold">
            {t('chat.review.messageOf', { name: sender })}
          </h2>
          <p data-testid="class-report-review-sub" className="text-caption text-fg-muted">
            {t('chat.review.sub', { when: fmt.dateTime(m.created_at) })}
          </p>
        </div>
        <Badge testId="class-report-review-status" tone={handled ? 'success' : 'todo'}>
          {t(handled ? 'chat.reports.handled' : 'chat.reports.open')}
        </Badge>
      </div>
      <div data-testid="class-report-review-body" className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4.5">
        <div data-testid="class-report-review-facts" className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
          <Fact id="kind" label={t('chat.review.kind')} value={t(`chat.report.kind.${kindOf(r)}`)} />
          <Fact id="reporters" label={t('chat.review.reporters')} value={reporters.map(shortName).join(', ')} />
          <Fact
            id="history"
            label={t('chat.review.history')}
            value={reviewState === 'loading' ? '…' : history.length === 0 ? t('chat.review.noHistory') : t('chat.review.historyCount', { count: history.length })}
          />
        </div>
        <div data-testid="class-report-review-context" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
          <div data-testid="class-report-review-context-head" className="flex items-center justify-between text-micro font-semibold tracking-[0.08em] text-fg-muted">
            {t('chat.review.context')}
            <button
              type="button"
              data-testid="class-report-review-jump"
              onClick={() => onJump(m.id)}
              className="text-caption font-normal tracking-normal text-link hover:text-link-hover focus-visible:shadow-glow focus-visible:outline-hidden"
            >
              {t('chat.reports.jumpInChat')}
            </button>
          </div>
          {reviewState === 'loading' ? (
            <SkeletonText testId="class-report-review-context-loading" lines={3} />
          ) : reviewState === 'error' ? (
            <FormError testId="class-report-review-context-error" message={reviewError ?? ''} />
          ) : (
            [...(review?.context.messages ?? [])].reverse().map((c) => {
              const target = c.id === review?.context.target
              return (
                <div
                  key={c.id}
                  data-testid={`class-report-review-ctx-${c.id}`}
                  data-reported={target || undefined}
                  className={cn('flex gap-2.5', target ? '-mx-2.5 rounded-xl bg-warning-subtle p-2.5 ring-1 ring-warning-fg/30 ring-inset' : 'opacity-55')}
                >
                  <ChatAvatar testId={`class-report-review-ctx-${c.id}-avatar`} name={c.sender?.name ?? null} toneKey={c.sender?.id} size={28} />
                  <div data-testid={`class-report-review-ctx-${c.id}-text`} className="min-w-0">
                    <div data-testid={`class-report-review-ctx-${c.id}-meta`} className="text-caption">
                      <strong data-testid={`class-report-review-ctx-${c.id}-name`} dir="auto">
                        {c.sender?.name ?? t('chat.accountDeleted')}
                      </strong>{' '}
                      <time data-testid={`class-report-review-ctx-${c.id}-time`} className="text-fg-muted" dateTime={c.created_at}>
                        {fmt.time(c.created_at)}
                      </time>
                    </div>
                    {c.deleted ? (
                      <p data-testid={`class-report-review-ctx-${c.id}-tombstone`} className="mt-0.5 text-body-sm text-fg-muted italic">
                        {t('chat.deletedUnknown')}
                      </p>
                    ) : (
                      <p data-testid={`class-report-review-ctx-${c.id}-body`} dir="auto" className={cn('mt-0.5 break-words whitespace-pre-wrap', target ? 'text-body' : 'text-body-sm')}>
                        {c.body || c.file?.name}
                      </p>
                    )}
                  </div>
                </div>
              )
            })
          )}
          {details && (
            <p data-testid="class-report-review-note" className="ps-9.5 text-caption text-fg-muted">
              <bdi data-testid="class-report-review-note-text">{t('chat.review.note', { name: firstName(r.reporter.name), text: details })}</bdi>
            </p>
          )}
        </div>
        {handled ? (
          <DecisionSummary decision={r.decision ?? null} handledAt={r.handled_at!} />
        ) : (
          <DecisionForm key={r.id} classId={classId} report={r} review={review} readOnly={readOnly} onLater={onLater} />
        )}
      </div>
    </>
  )
}

function Fact({ id, label, value }: { id: string; label: string; value: string }) {
  return (
    <div data-testid={`class-report-review-fact-${id}`} className="rounded-xl bg-canvas px-3 py-2.5">
      <div data-testid={`class-report-review-fact-${id}-label`} className="text-micro text-fg-muted">{label}</div>
      <div data-testid={`class-report-review-fact-${id}-value`} dir="auto" className="text-body-sm font-semibold">
        {value}
      </div>
    </div>
  )
}

/** A handled report: what was decided, with the end of a mute as it was applied. */
function DecisionSummary({ decision, handledAt }: { decision: ReportDecision | null; handledAt: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const kind = decision?.kind ?? 'dismiss'
  return (
    <div data-testid="class-report-review-decided" className="flex flex-col gap-1.5 rounded-2xl border border-border p-3.5">
      <h3 data-testid="class-report-review-decided-title" className="text-body font-semibold">{t('chat.review.decided')}</h3>
      <div data-testid="class-report-review-decided-row" className="flex flex-wrap items-center gap-2">
        <Badge testId="class-report-review-decided-kind" tone={TONES[kind]} shape="tag">
          {t(`chat.review.badge.${kind}`)}
        </Badge>
        {decision?.warned && (
          <Badge testId="class-report-review-decided-warned" tone="warning" shape="tag">
            {t('chat.review.warnedToo')}
          </Badge>
        )}
        <time data-testid="class-report-review-decided-at" dateTime={decision?.at ?? handledAt} className="text-caption text-fg-muted">
          {fmt.dateTime(decision?.at ?? handledAt)}
        </time>
      </div>
      {kind === 'mute' && (
        <p data-testid="class-report-review-decided-until" className="text-body-sm">
          {decision?.mute_until ? t('chat.review.muteUntil', { date: fmt.dateTime(decision.mute_until) }) : t('chat.review.muteNoEnd')}
        </p>
      )}
    </div>
  )
}

function DecisionForm({ classId, report: r, review, readOnly, onLater }: { classId: string; report: ChatReport; review: ReportReview | null; readOnly: boolean; onLater: (() => void) | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tz = useTimeZone() ?? 'UTC'
  const qc = useQueryClient()
  const toast = useToast()
  const m = r.message
  // The owner's own message has no author to mute or warn; a gone or disabled author cannot be either (the server says so too).
  const authorOk = review !== null && review.author !== null && m.sender?.role !== 'professor'
  const [decision, setDecision] = useState<ReportDecisionKind>('delete')
  const [choice, setChoice] = useState<MuteChoice>('h24')
  const [day, setDay] = useState('')
  const [alsoWarn, setAlsoWarn] = useState(false)
  const authorName = review?.author?.name ?? m.sender?.name ?? ''
  const quote = m.deleted ? '' : (m.body.replace(/\s+/g, ' ').trim() || m.file?.name || '').slice(0, 140)
  const [text, setText] = useState<string | null>(null)
  const warnText = text ?? t(quote ? 'chat.review.warnText' : 'chat.review.warnTextNoQuote', { name: firstName(authorName), quote })
  const [confirming, setConfirming] = useState(false)
  const untilOk = useMemo(() => (choice === 'date' ? muteEndOk(day ? muteUntil('date', new Date(), day, tz) : null, new Date()) : true), [choice, day, tz])
  const sendsWarning = decision === 'warn' || (alsoWarn && authorOk)
  const apply = useMutation({
    mutationFn: () => {
      const input: ReportDecisionInput = { decision }
      if (decision === 'mute') {
        // The end is read at send time (a 24 h mute is 24 h from now, not from when the form opened).
        const end = muteUntil(choice, new Date(), day, tz)
        if (end === null || !muteEndOk(end, new Date())) throw new ApiError(400, 'invalid_until', 'invalid until')
        input.mute_until = end
      }
      if (sendsWarning) input.warn = { text: warnText.trim() }
      const authorDm = qc.getQueryData<DmList>(dmListKey(classId))?.dms.find((d) => d.member_id === review?.author?.member_id)?.channel_id
      return decideReport(qc, classId, { id: r.id, channelId: m.channel_id, dmChannelId: authorDm }, input)
    },
    onSuccess: (res) => {
      setConfirming(false)
      const key = res.decision.kind
      toast.push({
        kind: 'success',
        message:
          key === 'mute'
            ? res.decision.mute_until
              ? t('chat.review.done.muteUntil', { date: fmt.dateTime(res.decision.mute_until) })
              : t('chat.review.done.muteNoEnd')
            : t(`chat.review.done.${key}`),
      })
    },
    onError: (err) => {
      setConfirming(false)
      // Also a toast: the list's re-read can move the report out of the tab and remount this form with its inline error.
      toast.push({ kind: 'error', message: t(errorMessageKey(err, DECISION_ERRORS)) })
      // The state may have changed under us (handled elsewhere, chat switched off): read it again.
      void qc.invalidateQueries({ queryKey: ['classes', 'chat-reports', classId] })
    },
  })
  // Only mute and a warning need the author (and so the review); delete and dismiss never wait for it.
  const needsAuthor = decision === 'mute' || sendsWarning
  const invalid = (decision === 'mute' && !untilOk) || (sendsWarning && (warnText.trim() === '' || [...warnText].length > 2000)) || (needsAuthor && !authorOk)
  const disabled = readOnly || apply.isPending || invalid
  const error = apply.isError ? t(errorMessageKey(apply.error, DECISION_ERRORS)) : null
  return (
    <form
      data-testid="class-report-review-form"
      className="flex min-h-0 flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (disabled) return
        if (decision === 'delete') setConfirming(true)
        else apply.mutate()
      }}
    >
      <RadioCardGroup
        testId="class-report-review-decision"
        legend={t('chat.review.decision')}
        name="report-decision"
        value={decision}
        onChange={(v) => setDecision(v as ReportDecisionKind)}
        layout="wrap"
        options={[
          { value: 'delete', title: t('chat.review.delete'), description: t('chat.review.delete.desc'), icon: 'trash', danger: true, disabled: readOnly },
          { value: 'warn', title: t('chat.review.warn'), description: t('chat.review.warn.desc'), icon: 'lock', disabled: readOnly || !authorOk },
          { value: 'mute', title: t(`chat.review.mute.title.${choice}`), description: t('chat.review.mute.desc'), icon: 'ban', disabled: readOnly || !authorOk },
          { value: 'dismiss', title: t('chat.review.dismiss'), description: t('chat.review.dismiss.desc'), icon: 'check', disabled: readOnly },
        ]}
      />
      {review !== null && !authorOk && (
        <p data-testid="class-report-review-author-gone" role="status" className="text-caption text-fg-muted">
          {t(m.sender?.role === 'professor' ? 'chat.review.ownMessage' : 'chat.review.error.authorUnavailable')}
        </p>
      )}
      {decision === 'mute' && (
        <div data-testid="class-report-review-mute" className="flex flex-col gap-2 rounded-xl bg-canvas p-3">
          <SegmentedControl
            testId="class-report-review-mute-choice"
            label={t('chat.review.muteDuration')}
            value={choice}
            onChange={(v) => setChoice(v as MuteChoice)}
            options={[
              { value: 'h24', label: t('chat.review.mute.h24') },
              { value: 'd7', label: t('chat.review.mute.d7') },
              { value: 'date', label: t('chat.review.mute.date') },
            ]}
          />
          {choice === 'date' && (
            <Input
              testId="class-report-review-mute-day"
              type="date"
              label={t('chat.review.mute.until')}
              value={day}
              min={zonedToday(new Date(), tz)}
              onChange={(e) => setDay(e.target.value)}
              error={day && !untilOk ? t('chat.review.error.invalidUntil') : undefined}
            />
          )}
          <p data-testid="class-report-review-mute-hint" className="text-caption text-fg-muted">
            {t('chat.review.mute.hint')}
          </p>
        </div>
      )}
      {sendsWarning && (
        <Textarea testId="class-report-review-warn-text" label={t('chat.review.warnLabel')} hint={t('chat.review.warnHint')} value={warnText} rows={4} maxLength={2000} onChange={(e) => setText(e.target.value)} />
      )}
      {readOnly && (
        <p data-testid="class-report-review-readonly" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-body-sm text-fg-muted">
          {t('chat.review.readOnly')}
        </p>
      )}
      {error && <FormError testId="class-report-review-error" message={error} />}
      <div data-testid="class-report-review-actions" className="flex flex-wrap items-center gap-3 border-t border-border pt-3">
        {decision !== 'warn' && authorOk ? (
          <div data-testid="class-report-review-also-warn-wrap" className="min-w-0 flex-[1_1_260px]">
            <Checkbox testId="class-report-review-also-warn" label={t('chat.review.alsoWarn')} checked={alsoWarn} disabled={readOnly} onChange={(e) => setAlsoWarn(e.target.checked)} />
          </div>
        ) : (
          <div data-testid="class-report-review-actions-spacer" className="flex-[1_1_260px]" />
        )}
        <Button testId="class-report-review-later" variant="secondary" disabled={onLater === null} onClick={() => onLater?.()}>
          {t('chat.review.later')}
        </Button>
        <Button testId="class-report-review-apply" type="submit" variant="dark" disabled={disabled} loading={apply.isPending && !confirming}>
          {t('chat.review.apply')}
        </Button>
      </div>
      <Modal
        testId="class-report-review-confirm"
        open={confirming}
        onClose={() => setConfirming(false)}
        busy={apply.isPending}
        title={t('chat.deleteOtherTitle')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="class-report-review-confirm-cancel" variant="ghost" disabled={apply.isPending} onClick={() => setConfirming(false)}>
              {t('common.cancel')}
            </Button>
            <Button testId="class-report-review-confirm-apply" variant="danger" loading={apply.isPending} onClick={() => apply.mutate()}>
              {t('chat.review.delete')}
            </Button>
          </>
        }
      >
        <p data-testid="class-report-review-confirm-text" className="p-5 text-body">
          {t('chat.deleteOtherBody', { name: authorName })}
        </p>
      </Modal>
    </form>
  )
}

/** The right column: the author's semester, her history and the recent decisions. */
function ModerationAside({ classId, review, loading }: { classId: string; review: ReportReview | null; loading: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const decisions = useInfiniteQuery(chatDecisionsQuery(classId))
  const rows = decisions.data?.pages.flatMap((pg) => pg.decisions) ?? []
  const stats = review?.stats
  const handledTotal = stats ? stats.deleted + stats.muted + stats.warned + stats.dismissed : 0
  return (
    <aside data-testid="class-report-aside" aria-label={t('chat.review.aside')} className="min-w-0 flex-[1_1_260px] overflow-y-auto border-s border-border p-4.5 md:h-170 md:max-w-75">
      <h2 data-testid="class-report-aside-title" className="text-heading font-semibold">
        {t('chat.review.semester')}
      </h2>
      {loading ? (
        <SkeletonText testId="class-report-aside-loading" lines={2} />
      ) : review === null ? null : review.author === null ? (
        <p data-testid="class-report-aside-gone" className="mt-2 text-caption text-fg-muted">
          {t('chat.review.authorGone')}
        </p>
      ) : (
        <>
          <div data-testid="class-report-aside-author" className="mt-2 flex items-center gap-2.5">
            <ChatAvatar testId="class-report-aside-author-avatar" name={review.author.name} toneKey={review.author.member_id} size={34} />
            <div data-testid="class-report-aside-author-text" className="min-w-0">
              <div data-testid="class-report-aside-author-name" dir="auto" className="truncate text-body-sm font-semibold">
                {review.author.name}
              </div>
              {stats && (
                <div data-testid="class-report-aside-semester" className="text-micro text-fg-muted">
                  {stats.semester}
                </div>
              )}
            </div>
          </div>
          {stats && (
            <>
              <div data-testid="class-report-aside-stats" className="mt-3 grid grid-cols-2 gap-2">
                <Stat id="reports" value={stats.reports} label={t('chat.review.stat.reports')} />
                <Stat id="handled" value={handledTotal} label={t('chat.review.stat.handled')} />
              </div>
              <ul data-testid="class-report-aside-breakdown" className="mt-2 flex flex-col gap-0.5 text-caption text-fg-secondary">
                {(['messages', 'deleted', 'muted', 'warned', 'dismissed'] as const).map((k) => (
                  <li key={k} data-testid={`class-report-aside-breakdown-${k}`} className="flex justify-between gap-2">
                    <span data-testid={`class-report-aside-breakdown-${k}-label`}>{t(`chat.review.stat.${k}`)}</span>
                    <span data-testid={`class-report-aside-breakdown-${k}-value`} className="tabular-nums">
                      {stats[k]}
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )}
          {review.history.some((h) => h.id !== review.report.id) && (
            <>
              <h3 data-testid="class-report-aside-history-title" className="mt-5.5 mb-1 text-body-sm font-semibold">
                {t('chat.review.history')}
              </h3>
              <ul data-testid="class-report-aside-history" className="flex flex-col">
                {review.history.filter((h) => h.id !== review.report.id).map((h) => (
                  <li key={h.id} data-testid={`class-report-aside-history-${h.id}`} className="flex items-center gap-2.5 border-t border-divider py-2 text-caption">
                    <Badge testId={`class-report-aside-history-${h.id}-decision`} tone={h.decision ? TONES[h.decision.kind] : 'todo'} shape="tag">
                      {h.decision ? t(`chat.review.badge.${h.decision.kind}`) : t('chat.reports.open')}
                    </Badge>
                    <span data-testid={`class-report-aside-history-${h.id}-text`} className="min-w-0 flex-1 text-fg-secondary">
                      {t(`chat.report.kind.${h.kind}`)}
                      <span data-testid={`class-report-aside-history-${h.id}-date`} className="block text-fg-muted">{fmt.date(h.created_at, 'medium')}</span>
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
      <h3 data-testid="class-report-aside-recent-title" className="mt-5.5 mb-1 text-body-sm font-semibold">
        {t('chat.review.recent')}
      </h3>
      {decisions.isPending ? (
        <SkeletonText testId="class-report-aside-recent-loading" lines={2} />
      ) : decisions.isError ? (
        <FormError testId="class-report-aside-recent-error" message={t(errorMessageKey(decisions.error))} />
      ) : rows.length === 0 ? (
        <p data-testid="class-report-aside-recent-empty" className="text-caption text-fg-muted">
          {t('chat.review.recentEmpty')}
        </p>
      ) : (
        <>
          <ul data-testid="class-report-aside-recent" className="flex flex-col">
            {rows.map((d) => (
              <li key={d.report_id} data-testid={`class-report-aside-recent-${d.report_id}`} className="flex gap-2.5 border-t border-divider py-2.5">
                <Badge testId={`class-report-aside-recent-${d.report_id}-badge`} tone={TONES[d.decision.kind]} shape="tag" className="self-start whitespace-nowrap">
                  {t(`chat.review.badge.${d.decision.kind}`)}
                </Badge>
                <span data-testid={`class-report-aside-recent-${d.report_id}-body`} className="min-w-0 flex-1 text-caption text-fg-secondary">
                  <bdi data-testid={`class-report-aside-recent-${d.report_id}-text`}>
                    {t('chat.review.recentLine', { name: d.author ? shortName(d.author.name) : t('chat.accountDeleted'), kind: t(`chat.report.kind.${d.kind as ReportKind}`) })}
                  </bdi>
                  <time data-testid={`class-report-aside-recent-${d.report_id}-date`} className="block text-fg-muted" dateTime={d.decision.at}>
                    {fmt.date(d.decision.at, 'medium')}
                  </time>
                </span>
              </li>
            ))}
          </ul>
          {decisions.hasNextPage && (
            <Button testId="class-report-aside-recent-more" variant="ghost" size="sm" loading={decisions.isFetchingNextPage} onClick={() => void decisions.fetchNextPage()}>
              {t('chat.review.recentMore')}
            </Button>
          )}
        </>
      )}
    </aside>
  )
}

function Stat({ id, value, label }: { id: string; value: number; label: string }) {
  return (
    <div data-testid={`class-report-aside-stat-${id}`} className="rounded-xl bg-canvas p-3">
      <div data-testid={`class-report-aside-stat-${id}-value`} className="font-display text-title-root font-semibold tabular-nums">
        {value}
      </div>
      <div data-testid={`class-report-aside-stat-${id}-label`} className="text-caption text-fg-muted">{label}</div>
    </div>
  )
}
