// The Discussion's message search (UX3-T06, artboard DiscussionSearch): the
// left column becomes the results (scopes Tout / Messages / Personnes /
// Fichiers, filters De and Période, highlights from the server's spans), the
// middle column the thread around the picked result (the around-message
// window, the hit highlighted, "Résultat N sur M" with previous and next),
// the right column keeps the conversation's details.
// Coverage is told as the server reports it: `partial` / `searched_from`
// ("Les messages avant le … ne sont pas inclus") and `capped` ("1000+").
// Server: docs/specs/chat.md "Search, jump, shared files (UX3-T03s)".
import { useInfiniteQuery, useQuery, useQueryClient, type InfiniteData, type UseInfiniteQueryResult } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { fileUrl } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { FormError } from '../admin/period-ui'
import { conversationStamp } from '../app/chat-stamp'
import {
  chatSearchInfiniteQuery,
  chatWindowQuery,
  type ChatFileHit,
  type ChatMessageHit,
  type ChatPersonHit,
  type ChatSearchChannel,
  type ChatSearchResult,
  type ChatSearchScope,
  type ChatSearchTotals,
} from '../app/chat-search-api'
import type { ChatMessage } from '../app/chat-api'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { AltName } from '../ui/AltName'
import { Avatar } from '../ui/Avatar'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Highlight } from '../ui/Highlight'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { ChatAvatar } from './ChatConversation'
import { PhoneBar } from './DiscussionPhone'
import { countText, findMatches, highlightParts, partialSince, partsOf, periodRange, PERIODS, type Period } from './discussion-search'

/** A class member the "De" filter can name (by account: the filter is the author's account id). */
export interface SearchPerson {
  accountId: string
  name: string
}

/** The conversation a pick points at. */
export interface SearchPick {
  channelId: string
  kind: 'class' | 'dm'
  memberId?: string
  name?: string
}

interface Props {
  classId: string
  /** The text the search opened with (the list's field). */
  initialQuery: string
  people: SearchPerson[]
  meId: string
  /** "Annuler": back to the conversations. */
  onClose: () => void
  /** A person's or a conversation's DM: leaves the search for it. */
  onOpenDm: (dm: { channelId: string; memberId: string; name: string }) => void
  /** The class channel at a message (the jump of the thread). */
  onOpenClassMessage: (messageId: string) => void
  /** Who searches: a student's private conversation is with the professor, whatever the name the API carries (her own). */
  viewer?: 'professor' | 'student'
  /** The right column for the picked conversation. */
  details: (pick: SearchPick | null) => ReactNode
  /** The phone's screens (UX3-T07, MobileSearch): the results alone, the filters in a sheet; a pick opens its thread preview full screen. */
  phone?: boolean
  /** Phone: whether the result preview is open and how it opens and closes (the address, so back returns to the results); local state without. */
  previewing?: boolean
  onPreview?: (open: boolean) => void
}

export const SEARCH_MIN = 2
export const SEARCH_MAX = 100
const DEBOUNCE_MS = 300

type Sel = { channelId: string; messageId: string }

export function DiscussionSearchMode(p: Props) {
  const { t } = useI18n()
  const tz = useTimeZone() ?? 'UTC'
  const [input, setInput] = useState(p.initialQuery)
  const [q, setQ] = useState(p.initialQuery.trim())
  const [scope, setScope] = useState<ChatSearchScope>('all')
  const [from, setFrom] = useState('')
  const [period, setPeriod] = useState<Period>('all')
  const [custom, setCustom] = useState({ from: '', to: '' })
  const [channel, setChannel] = useState<string | null>(null)
  const [sel, setSel] = useState<Sel | null>(null)
  // Phone: a picked result shows its thread (the window around it) full screen, with the result navigation.
  const [localPreview, setLocalPreview] = useState(false)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const phone = p.phone === true
  const qc = useQueryClient()
  const viewer = p.viewer ?? 'professor'
  const peer = (c: ChatSearchChannel | undefined) => (viewer === 'student' ? t('chat.professor') : (c?.member_name ?? ''))

  // Typing waits a moment before it asks; a text under two characters asks nothing.
  useEffect(() => {
    const id = setTimeout(() => setQ(input.trim()), input.trim() === q ? 0 : DEBOUNCE_MS)
    return () => clearTimeout(id)
  }, [input, q])

  // The days are worked out when the query is built (not kept across midnight): the instants, not the Date, key the search.
  const range = periodRange(period, tz, new Date(), custom)
  const ready = [...q].length >= SEARCH_MIN && range !== undefined
  const since = range?.since
  const until = range?.until
  const params = useMemo(
    () => ({ q, scope, ...(from && { from }), ...(since && { since }), ...(until && { until }), ...(channel && { channel }) }),
    [q, scope, from, since, until, channel],
  )
  const search = useInfiniteQuery({ ...chatSearchInfiniteQuery(p.classId, params), enabled: ready })
  const first = search.data?.pages[0]
  const totals = first?.totals ?? null
  const channels = first?.channels ?? []
  const messageHits = search.data?.pages.flatMap((pg) => pg.messages?.hits ?? []) ?? []
  const fileHits = search.data?.pages.flatMap((pg) => pg.files?.hits ?? []) ?? []
  const people = first?.people ?? []

  const pickedFirst = messageHits[0] ?? fileHits[0]
  const selected: Sel | null = sel ?? (pickedFirst ? { channelId: pickedFirst.channel_id, messageId: 'id' in pickedFirst ? pickedFirst.id : pickedFirst.message_id } : null)
  const index = selected ? messageHits.findIndex((h) => h.id === selected.messageId) : -1
  const total = totals?.messages ?? 0
  const chanOf = (id: string): ChatSearchChannel | undefined => channels.find((c) => c.id === id)
  const pick: SearchPick | null = selected
    ? (() => {
        const c = chanOf(selected.channelId)
        const hit = messageHits.find((h) => h.id === selected.messageId) ?? fileHits.find((h) => h.message_id === selected.messageId)
        const kind = c?.kind ?? hit?.channel_kind ?? 'class'
        return { channelId: selected.channelId, kind, memberId: c?.member_id, name: peer(c) }
      })()
    : null

  const change = (next: () => void) => {
    next()
    setSel(null)
  }
  const selRef = useRef(selected)
  useEffect(() => {
    selRef.current = selected
  })
  const go = async (delta: -1 | 1) => {
    const from = selected?.messageId
    let list = messageHits
    let at = index + delta
    if (at >= list.length) {
      if (search.hasNextPage) {
        // Past the loaded hits: read the next page (keyset), then step from where the pick is now.
        const r = await search.fetchNextPage()
        list = r.data?.pages.flatMap((pg) => pg.messages?.hits ?? []) ?? list
        at = list.findIndex((h) => h.id === from) + delta
      } else if (scope === 'all' && first?.messages?.more) {
        // Tout only shows a first page: Messages pages. Read it first, so the switch finds it held, then step.
        const r = await qc.fetchInfiniteQuery(chatSearchInfiniteQuery(p.classId, { ...params, scope: 'messages' }))
        list = r.pages.flatMap((pg) => pg.messages?.hits ?? [])
        at = list.findIndex((h) => h.id === from) + delta
        if (selRef.current?.messageId === from) setScope('messages')
      }
    }
    // Another pick (or a new search) happened while the page was read: do not jump from a stale list.
    if (selRef.current?.messageId !== from) return
    const h = list[at]
    if (h) setSel({ channelId: h.channel_id, messageId: h.id })
  }
  const canPrev = index > 0
  const canNext = index >= 0 && (index < messageHits.length - 1 || Boolean(search.hasNextPage) || (scope === 'all' && Boolean(first?.messages?.more)))

  const openConversation = () => {
    if (!selected || !pick) return
    if (pick.kind === 'class') p.onOpenClassMessage(selected.messageId)
    else if (pick.memberId || viewer === 'student') p.onOpenDm({ channelId: pick.channelId, memberId: pick.memberId ?? '', name: pick.name ?? '' })
  }

  const previewing = phone && (p.previewing ?? localPreview) && selected !== null
  const setPreviewing = (open: boolean) => (p.onPreview ? p.onPreview(open) : setLocalPreview(open))
  const pickMessage = (h: ChatMessageHit) => {
    setSel({ channelId: h.channel_id, messageId: h.id })
    if (phone) setPreviewing(true)
  }
  const pickFile = (h: ChatFileHit) => {
    setSel({ channelId: h.channel_id, messageId: h.message_id })
    if (phone) setPreviewing(true)
  }
  const activeFilters = (from ? 1 : 0) + (period !== 'all' ? 1 : 0)
  const fromSelect = (
    <Select
      testId="discussion-search-from"
      variant={phone ? 'field' : 'chip'}
      label={t('discussion.search.from')}
      value={from}
      onChange={(e) => change(() => setFrom(e.target.value))}
      options={[
        { value: '', label: t('discussion.search.from.all') },
        { value: p.meId, label: t('discussion.search.from.me') },
        ...p.people.filter((x) => x.accountId !== p.meId).map((x) => ({ value: x.accountId, label: t('discussion.search.from.person', { name: x.name }) })),
      ]}
    />
  )
  const periodSelect = (
    <Select
      testId="discussion-search-period"
      variant={phone ? 'field' : 'chip'}
      label={t('discussion.search.period')}
      value={period}
      onChange={(e) => change(() => setPeriod(e.target.value as Period))}
      options={PERIODS.map((v) => ({ value: v, label: t(`discussion.search.period.${v}`) }))}
    />
  )
  const customDates = period === 'custom' && (
    <div data-testid="discussion-search-custom" className="mt-2 grid grid-cols-2 gap-2">
      <Input testId="discussion-search-since" type="date" label={t('discussion.search.since')} value={custom.from} onChange={(e) => change(() => setCustom((c) => ({ ...c, from: e.target.value })))} />
      <Input testId="discussion-search-until" type="date" label={t('discussion.search.until')} value={custom.to} onChange={(e) => change(() => setCustom((c) => ({ ...c, to: e.target.value })))} />
    </div>
  )
  const periodInvalid = range === undefined && (
    <p data-testid="discussion-search-period-invalid" role="alert" className="mt-2 text-caption text-danger-fg">
      {t('discussion.search.periodInvalid')}
    </p>
  )
  const channelNote = channel && (
    <div data-testid="discussion-search-channel" className="mt-2 flex items-center gap-1.5 text-caption text-fg-muted">
      {t('discussion.search.inChannel', { name: chanLabel(t, chanOf(channel), peer(chanOf(channel))) })}
      <IconButton testId="discussion-search-channel-clear" label={t('discussion.search.channelClear')} icon="close" size="xs" tone="muted" onClick={() => change(() => setChannel(null))} />
    </div>
  )
  const scopes = (['all', 'messages', 'people', 'files'] as const).map((sc) => (
    <FilterChip
      key={sc}
      testId={`discussion-search-scope-${sc}`}
      pressed={scope === sc}
      count={totals && totals[sc] > 0 ? countText(totals[sc], totals.capped) : undefined}
      onClick={() => change(() => setScope(sc))}
    >
      {t(`discussion.search.scope.${sc}`)}
    </FilterChip>
  ))
  const field = (
    <SearchField
      testId="discussion-search-input"
      label={t('discussion.search.field')}
      placeholder={t('discussion.search.field')}
      value={input}
      onChange={(v) => change(() => setInput(v))}
      clearLabel={t('discussion.search.clear')}
      pill
      variant="bordered"
      size="lg"
      maxLength={SEARCH_MAX}
      autoFocus
      className={phone ? 'min-w-0 flex-1 border-2 border-accent' : 'mt-3 border-2 border-accent'}
    />
  )
  const results = (
    <Results
      ready={ready}
      q={q}
      search={search}
      scope={scope}
      totals={totals}
      channels={channels}
      messageHits={messageHits}
      fileHits={fileHits}
      people={people}
      selected={selected}
      meId={p.meId}
      onPickMessage={pickMessage}
      onPickFile={pickFile}
      onPickChannel={(c) => {
        const h = messageHits.find((x) => x.channel_id === c.id)
        if (h) pickMessage(h)
        else setChannel(c.id)
      }}
      onScope={(sc) => change(() => setScope(sc))}
      onOpenDm={p.onOpenDm}
      peer={peer}
      viewer={viewer}
    />
  )
  const thread = (
    <SearchThread
      q={q}
      selected={selected}
      pick={pick}
      index={index}
      total={total}
      capped={totals?.capped ?? false}
      canPrev={canPrev}
      canNext={canNext}
      onPrev={() => void go(-1)}
      onNext={() => void go(1)}
      onOpen={openConversation}
      phone={phone}
      onBack={() => setPreviewing(false)}
    />
  )
  const live = (
    <p data-testid="discussion-search-live" role="status" aria-live="polite" className="sr-only">
      {totals ? t('discussion.search.live', { count: totals.all }) : ''}
    </p>
  )

  if (phone) {
    // MobileSearch: the field with "Annuler", the scopes and the filters chip in one scrolling row, the results; a pick opens its thread.
    return previewing ? (
      thread
    ) : (
      <aside
        data-testid="discussion-search-phone"
        aria-label={t('discussion.search.results')}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && !e.defaultPrevented) p.onClose()
        }}
        className="flex min-h-0 flex-1 flex-col"
      >
        {live}
        <div data-testid="discussion-search-phone-head" className="shrink-0 pt-[max(0.75rem,env(safe-area-inset-top))]">
          <h1 data-testid="discussion-search-phone-title" className="sr-only">
            {t('discussion.search.title')}
          </h1>
          <div data-testid="discussion-search-phone-title-row" className="flex items-center gap-1 ps-4 pe-2">
            {field}
            <button
              type="button"
              data-testid="discussion-search-phone-cancel"
              onClick={p.onClose}
              className="inline-flex min-h-11 shrink-0 items-center px-2 text-body font-semibold text-link hover:text-link-hover focus-visible:shadow-glow focus-visible:outline-hidden"
            >
              {t('discussion.search.cancel')}
            </button>
          </div>
          <ChipRow testId="discussion-search-scopes" label={t('discussion.search.scopes')}>
            {scopes}
            <FilterChip testId="discussion-search-filters-open" pressed={activeFilters > 0} count={activeFilters > 0 ? activeFilters : undefined} onClick={() => setFiltersOpen(true)}>
              {t('discussion.search.filters')}
            </FilterChip>
          </ChipRow>
          {channelNote && (
            <div data-testid="discussion-search-phone-channel-wrap" className="px-4 pb-1">
              {channelNote}
            </div>
          )}
        </div>
        <div data-testid="discussion-search-phone-body" className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pt-1 pb-[max(1rem,env(safe-area-inset-bottom))]">
          {results}
        </div>
        <BottomSheet
          testId="discussion-search-filters-sheet"
          open={filtersOpen}
          onClose={() => setFiltersOpen(false)}
          title={t('discussion.search.filters')}
          closeLabel={t('common.close')}
          footer={
            <Button testId="discussion-search-filters-done" variant="dark" size="lg" className="w-full" onClick={() => setFiltersOpen(false)}>
              {t('discussion.search.filtersDone')}
            </Button>
          }
        >
          <div data-testid="discussion-search-phone-filters" className="flex flex-col gap-3 pb-1">
            {fromSelect}
            {periodSelect}
            {customDates}
            {periodInvalid}
          </div>
        </BottomSheet>
      </aside>
    )
  }

  return (
    <>
      <aside
        data-testid="discussion-search"
        aria-label={t('discussion.search.results')}
        // Esc leaves the search (a first Esc in the field only clears its text).
        onKeyDown={(e) => {
          if (e.key === 'Escape' && !e.defaultPrevented) p.onClose()
        }}
        className="flex min-w-0 flex-[1_1_300px] flex-col border-e border-border md:h-170 md:max-w-85"
      >
        {live}
        <div data-testid="discussion-search-head" className="px-4 pt-4 pb-2">
          <div data-testid="discussion-search-title-row" className="flex items-center justify-between">
            <h1 data-testid="discussion-search-title" className="font-display text-title-1-m font-semibold">
              {t('discussion.search.title')}
            </h1>
            <button type="button" data-testid="discussion-search-cancel" onClick={p.onClose} className="text-body-sm font-semibold text-link hover:text-link-hover focus-visible:shadow-glow focus-visible:outline-hidden">
              {t('discussion.search.cancel')}
            </button>
          </div>
          {field}
          <div data-testid="discussion-search-scopes" role="group" aria-label={t('discussion.search.scopes')} className="mt-3 flex flex-wrap gap-1.5">
            {scopes}
          </div>
          <div data-testid="discussion-search-filters" className="mt-2.5 flex flex-wrap gap-2">
            {fromSelect}
            {periodSelect}
          </div>
          {customDates}
          {periodInvalid}
          {channelNote}
        </div>
        <div data-testid="discussion-search-body" className="min-h-0 flex-1 overflow-y-auto px-2 pt-1 pb-3">
          {results}
        </div>
      </aside>
      {thread}
      {p.details(pick)}
    </>
  )
}

function chanLabel(t: ReturnType<typeof useI18n>['t'], c: ChatSearchChannel | undefined, peerName: string): string {
  return c?.kind === 'dm' ? t('discussion.search.privateWith', { name: peerName }) : t('discussion.allClass')
}

interface ResultsProps {
  ready: boolean
  q: string
  search: UseInfiniteQueryResult<InfiniteData<ChatSearchResult>>
  scope: ChatSearchScope
  totals: ChatSearchTotals | null
  channels: ChatSearchChannel[]
  messageHits: ChatMessageHit[]
  fileHits: ChatFileHit[]
  people: ChatPersonHit[]
  selected: Sel | null
  meId: string
  onPickMessage: (h: ChatMessageHit) => void
  onPickFile: (h: ChatFileHit) => void
  onPickChannel: (c: ChatSearchChannel) => void
  onScope: (s: ChatSearchScope) => void
  onOpenDm: Props['onOpenDm']
  peer: (c: ChatSearchChannel | undefined) => string
  viewer: 'professor' | 'student'
}

function Results(p: ResultsProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { locale } = useI18n()
  const tz = useTimeZone()
  const stamp = (at: string) => conversationStamp(fmt, locale, tz, at)
  const moreError = p.search.isFetchNextPageError ? p.search.error : null
  if (!p.ready) {
    return (
      <p data-testid="discussion-search-hint" className="px-3 py-3 text-body-sm text-fg-muted">
        {t('discussion.search.tooShort')}
      </p>
    )
  }
  if (p.search.isPending) {
    return (
      <div data-testid="discussion-search-loading-wrap" className="px-3 py-3">
        <SkeletonText testId="discussion-search-loading" lines={4} />
      </div>
    )
  }
  if (p.search.isError) {
    return (
      <div data-testid="discussion-search-error-wrap" className="flex flex-col items-start gap-2 px-3 py-3">
        <FormError testId="discussion-search-error" message={t(errorMessageKey(p.search.error))} />
        <Button testId="discussion-search-retry" variant="secondary" size="sm" onClick={() => void p.search.refetch()}>
          {t('discussion.search.retry')}
        </Button>
      </div>
    )
  }
  const { totals } = p
  const since = partialSince(p.channels)
  const none = totals !== null && totals.all === 0 && p.people.length === 0
  const matching = p.channels.filter((c) => c.matches > 0)
  const showConversations = p.scope === 'all' && matching.length > 0
  const showMessages = (p.scope === 'all' || p.scope === 'messages') && p.messageHits.length > 0
  const showPeople = (p.scope === 'all' || p.scope === 'people') && p.people.length > 0
  const showFiles = (p.scope === 'all' || p.scope === 'files') && p.fileHits.length > 0
  const heading = (id: 'conversations' | 'messages' | 'people' | 'files', count: string) => (
    <h2 data-testid={`discussion-search-section-${id}`} className="px-3 pt-3.5 pb-1 text-micro font-semibold tracking-[0.08em] text-fg-muted">
      {t(`discussion.search.section.${id}`, { count })}
    </h2>
  )
  return (
    <>
      {since !== null && (
        <p data-testid="discussion-search-partial" role="status" className="mx-3 mt-1 rounded-lg bg-warning-banner px-3 py-2 text-caption text-warning-banner-fg">
          {since === '' ? t('discussion.search.partialNoDate') : t('discussion.search.partial', { date: fmt.date(since, 'medium') })}
        </p>
      )}
      {totals?.capped && (
        <p data-testid="discussion-search-capped" role="status" className="mx-3 mt-1 rounded-lg bg-surface-muted px-3 py-2 text-caption text-fg-muted">
          {t('discussion.search.capped')}
        </p>
      )}
      {none && (
        <p data-testid="discussion-search-empty" className="px-3 py-3 text-body-sm text-fg-muted">
          {t('discussion.search.empty', { q: p.q })}
        </p>
      )}
      {showConversations && (
        <>
          {heading('conversations', String(matching.length))}
          <ul data-testid="discussion-search-conversations" className="flex flex-col gap-0.5">
            {matching.map((c) => (
              <li data-testid={`discussion-search-conversation-item-${c.id}`} key={c.id}>
                <button
                  type="button"
                  data-testid={`discussion-search-conversation-${c.id}`}
                  onClick={() => p.onPickChannel(c)}
                  className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-start hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
                >
                  {c.kind === 'class' ? (
                    <span data-testid={`discussion-search-conversation-${c.id}-icon-wrap`} className="grid size-9 shrink-0 place-items-center rounded-control bg-accent text-brand-fg">
                      <Icon testId={`discussion-search-conversation-${c.id}-icon`} name="users" size={18} />
                    </span>
                  ) : (
                    <ChatAvatar testId={`discussion-search-conversation-${c.id}-avatar`} name={p.peer(c) || null} toneKey={c.member_id} size={36} />
                  )}
                  <span data-testid={`discussion-search-conversation-${c.id}-text`} className="min-w-0 flex-1">
                    <span data-testid={`discussion-search-conversation-${c.id}-name`} dir="auto" className="block truncate text-body-sm font-semibold">
                      {c.kind === 'class' ? t('discussion.allClass') : p.peer(c)}
                    </span>
                    <span data-testid={`discussion-search-conversation-${c.id}-matches`} className="text-caption text-fg-muted">
                      {t('discussion.search.matches', { count: c.matches })}
                      {c.partial && ` · ${t('discussion.search.recentOnly')}`}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {showMessages && (
        <>
          {heading('messages', totals ? countText(totals.messages, totals.capped) : String(p.messageHits.length))}
          <ul data-testid="discussion-search-messages" className="flex flex-col gap-0.5">
            {p.messageHits.map((h) => {
              const active = p.selected?.messageId === h.id
              const c = p.channels.find((x) => x.id === h.channel_id)
              const name = h.mine ? t('discussion.search.you') : (h.sender?.name ?? t('chat.accountDeleted'))
              return (
                <li data-testid={`discussion-search-item-${h.id}`} key={h.id}>
                  <button
                    type="button"
                    data-testid={`discussion-search-hit-${h.id}`}
                    aria-current={active || undefined}
                    onClick={() => p.onPickMessage(h)}
                    className={cn('flex w-full gap-3 rounded-xl px-3 py-2.5 text-start focus-visible:shadow-glow focus-visible:outline-hidden', active ? 'bg-accent-subtle' : 'hover:bg-surface-muted')}
                  >
                    {h.mine ? <Avatar testId={`discussion-search-hit-${h.id}-avatar`} name={name} self size={36} /> : <ChatAvatar testId={`discussion-search-hit-${h.id}-avatar`} name={h.sender?.name ?? null} toneKey={h.sender?.id} size={36} />}
                    <span data-testid={`discussion-search-hit-${h.id}-text`} className="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span data-testid={`discussion-search-hit-${h.id}-top`} className="flex items-baseline gap-1.5">
                        <span data-testid={`discussion-search-hit-${h.id}-name`} dir="auto" className="text-body-sm font-semibold">
                          {name}
                        </span>
                        <span data-testid={`discussion-search-hit-${h.id}-channel`} dir="auto" className="min-w-0 flex-1 truncate text-micro text-fg-muted">
                          {chanLabel(t, c, p.peer(c))}
                        </span>
                        <time data-testid={`discussion-search-hit-${h.id}-time`} dateTime={h.created_at} className="shrink-0 text-micro text-fg-muted">
                          {stamp(h.created_at)}
                        </time>
                      </span>
                      <span data-testid={`discussion-search-hit-${h.id}-excerpt`} dir="auto" className="line-clamp-2 text-body-sm text-fg-secondary">
                        {h.excerpt.cut_start && '… '}
                        <Highlight testId={`discussion-search-hit-${h.id}-excerpt`} parts={highlightParts(h.excerpt)} />
                        {h.excerpt.cut_end && ' …'}
                      </span>
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
        </>
      )}
      {showPeople && (
        <>
          {heading('people', String(p.people.length))}
          <ul data-testid="discussion-search-people" className="flex flex-col gap-0.5">
            {p.people.map((x) => {
              const dm = x.dm_channel_id
              const member = p.channels.find((c) => c.id === dm)?.member_id
              const body = (
                <>
                  <ChatAvatar testId={`discussion-search-person-${x.id}-avatar`} name={x.name.text} toneKey={x.id} size={36} />
                  <span data-testid={`discussion-search-person-${x.id}-text`} className="min-w-0 flex-1">
                    <span data-testid={`discussion-search-person-${x.id}-name`} dir="auto" className="block truncate text-body-sm font-semibold">
                      <Highlight testId={`discussion-search-person-${x.id}-name`} parts={highlightParts(x.name)} />
                    </span>
                    {x.alt_name && (
                      <span data-testid={`discussion-search-person-${x.id}-alt-line`} className="block truncate">
                        <AltName name={x.alt_name.text} testId={`discussion-search-person-${x.id}-alt-name`}>
                          <Highlight testId={`discussion-search-person-${x.id}-alt-name`} parts={highlightParts(x.alt_name)} />
                        </AltName>
                      </span>
                    )}
                    <span data-testid={`discussion-search-person-${x.id}-hint`} className="text-caption text-fg-muted">
                      {x.id === p.meId ? t('discussion.search.you') : dm ? t('discussion.search.openDm') : x.role === 'professor' ? t('chat.professor') : t('discussion.search.noDm')}
                    </span>
                  </span>
                </>
              )
              return (
                <li data-testid={`discussion-search-person-item-${x.id}`} key={x.id}>
                  {dm && (member || p.viewer === 'student') ? (
                    <button
                      type="button"
                      data-testid={`discussion-search-person-${x.id}`}
                      onClick={() => p.onOpenDm({ channelId: dm, memberId: member ?? '', name: x.name.text })}
                      className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-start hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
                    >
                      {body}
                    </button>
                  ) : (
                    <div data-testid={`discussion-search-person-${x.id}`} className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5">
                      {body}
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
        </>
      )}
      {showFiles && (
        <>
          {heading('files', totals ? countText(totals.files, totals.capped) : String(p.fileHits.length))}
          <ul data-testid="discussion-search-files" className="flex flex-col gap-0.5">
            {p.fileHits.map((h) => (
              <li data-testid={`discussion-search-file-item-${h.message_id}`} key={h.message_id} className="flex items-center">
                <button
                  type="button"
                  data-testid={`discussion-search-file-${h.message_id}`}
                  aria-current={p.selected?.messageId === h.message_id || undefined}
                  onClick={() => p.onPickFile(h)}
                  className={cn('flex min-w-0 flex-1 items-center gap-3 rounded-xl px-3 py-2.5 text-start focus-visible:shadow-glow focus-visible:outline-hidden', p.selected?.messageId === h.message_id ? 'bg-accent-subtle' : 'hover:bg-surface-muted')}
                >
                  <span data-testid={`discussion-search-file-${h.message_id}-icon-wrap`} className="grid size-9 shrink-0 place-items-center rounded-lg bg-surface-muted text-fg-muted">
                    <Icon testId={`discussion-search-file-${h.message_id}-icon`} name="file" size={18} />
                  </span>
                  <span data-testid={`discussion-search-file-${h.message_id}-text`} className="min-w-0 flex-1">
                    <bdi data-testid={`discussion-search-file-${h.message_id}-name`} className="block truncate text-body-sm font-semibold">
                      <Highlight testId={`discussion-search-file-${h.message_id}-name`} parts={highlightParts(h.name)} />
                    </bdi>
                    <span data-testid={`discussion-search-file-${h.message_id}-meta`} className="text-caption text-fg-muted">
                      {t('discussion.search.sharedBy', { name: h.sender?.name ?? t('chat.accountDeleted'), when: stamp(h.created_at), size: formatBytes(fmt, h.file.size) })}
                    </span>
                  </span>
                </button>
                <a
                  data-testid={`discussion-search-file-${h.message_id}-download`}
                  href={fileUrl(h.file.id)}
                  target="_blank"
                  rel="noopener noreferrer"
                  aria-label={t('chat.download', { name: h.file.name })}
                  className="grid size-9 shrink-0 place-items-center rounded-lg text-fg-muted hover:bg-surface-muted hover:text-fg focus-visible:shadow-glow focus-visible:outline-hidden"
                >
                  <Icon testId={`discussion-search-file-${h.message_id}-download-icon`} name="download" size={16} />
                </a>
              </li>
            ))}
          </ul>
        </>
      )}
      {p.scope === 'all' && (
        <div data-testid="discussion-search-all-more" className="flex flex-col items-start px-1">
          {totals && p.messageHits.length < totals.messages && (
            <Button testId="discussion-search-see-messages" variant="ghost" size="sm" onClick={() => p.onScope('messages')}>
              {t('discussion.search.seeAllMessages')}
            </Button>
          )}
          {totals && p.fileHits.length < totals.files && (
            <Button testId="discussion-search-see-files" variant="ghost" size="sm" onClick={() => p.onScope('files')}>
              {t('discussion.search.seeAllFiles')}
            </Button>
          )}
        </div>
      )}
      {(p.scope === 'messages' || p.scope === 'files') && p.search.hasNextPage && (
        <Button testId="discussion-search-more" variant="ghost" size="sm" className="mx-3" loading={p.search.isFetchingNextPage} onClick={() => void p.search.fetchNextPage()}>
          {t('discussion.search.more')}
        </Button>
      )}
      {moreError && <FormError testId="discussion-search-more-error" message={t(errorMessageKey(moreError))} />}
    </>
  )
}

interface ThreadProps {
  q: string
  selected: Sel | null
  pick: SearchPick | null
  index: number
  total: number
  capped: boolean
  canPrev: boolean
  canNext: boolean
  onPrev: () => void
  onNext: () => void
  onOpen: () => void
  /** Phone: the thread of a picked result takes the screen, under a bar with a back arrow; "Voir dans la conversation" sits at the bottom. */
  phone?: boolean
  onBack?: () => void
}

function SearchThread(p: ThreadProps) {
  const phone = p.phone === true
  const { t } = useI18n()
  const fmt = useFormat()
  const win = useQuery({ ...chatWindowQuery(p.selected?.channelId ?? '', p.selected?.messageId ?? '', 10), enabled: p.selected !== null })
  const listRef = useRef<HTMLDivElement>(null)
  const messages = useMemo(() => [...(win.data?.messages ?? [])].reverse(), [win.data])
  const target = win.data?.target
  // After the window is drawn: the hit scrolled to the middle (then highlighted by its row).
  useEffect(() => {
    if (!target) return
    const box = listRef.current
    const el = box?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(target)}"]`)
    // The list scrolls, never the page: the hit goes to the middle of the box.
    if (box && el) box.scrollTop = el.offsetTop - box.clientHeight / 2 + el.clientHeight / 2
  }, [target, messages.length])
  const dm = p.pick?.kind === 'dm'
  const title = dm ? (p.pick?.name ?? '') : t('discussion.allClass')
  const tombstone = (m: ChatMessage) =>
    t(m.deleted?.by === 'author' ? 'chat.deletedByAuthor' : m.deleted?.by === 'professor' ? 'chat.deletedByProfessor' : m.deleted?.by === 'account' ? 'chat.deletedAccount' : 'chat.deletedUnknown')
  return (
    <section
      data-testid="discussion-search-thread"
      aria-label={t('discussion.conversation', { name: title })}
      // Phone: Esc leaves the preview for the results.
      onKeyDown={phone ? (e) => e.key === 'Escape' && !e.defaultPrevented && p.onBack?.() : undefined}
      className={cn('flex min-w-0 flex-col', phone ? 'min-h-0 flex-1' : 'h-136 flex-[999_1_440px] md:h-170')}
    >
      {phone ? (
        <PhoneBar
          testId="discussion-search-thread-head"
          back={{ label: t('discussion.search.backToResults'), onClick: () => p.onBack?.() }}
          leading={
            dm ? (
              <ChatAvatar testId="discussion-search-phone-thread-avatar" name={title} toneKey={p.pick?.memberId} size={40} />
            ) : (
              <span data-testid="discussion-search-phone-thread-icon-wrap" className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent text-brand-fg">
                <Icon testId="discussion-search-phone-thread-icon" name="users" size={20} />
              </span>
            )
          }
          title={title}
          titleDir="auto"
        />
      ) : (
      <div data-testid="discussion-search-thread-head" className="flex items-center gap-3 border-b border-border px-4 py-3">
        {dm ? (
          <ChatAvatar testId="discussion-search-thread-avatar" name={title} toneKey={p.pick?.memberId} size={40} />
        ) : (
          <span data-testid="discussion-search-thread-icon-wrap" className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent text-brand-fg">
            <Icon testId="discussion-search-thread-icon" name="users" size={20} />
          </span>
        )}
        <div data-testid="discussion-search-thread-head-text" className="min-w-0 flex-1">
          <h2 data-testid="discussion-search-thread-title" dir="auto" className="truncate text-heading font-semibold">
            {title}
          </h2>
        </div>
        {p.selected && (
          <Button testId="discussion-search-open" variant="secondary" size="sm" onClick={p.onOpen}>
            {t('discussion.search.openConversation')}
          </Button>
        )}
      </div>
      )}
      {p.index >= 0 && (
        <div data-testid="discussion-search-banner" role="status" className="flex items-center gap-2.5 border-b border-warning-banner-border bg-warning-banner py-2 ps-4 pe-3 text-body-sm text-warning-banner-fg">
          <Icon testId="discussion-search-banner-icon" name="search" size={16} />
          <span data-testid="discussion-search-banner-text" className="min-w-0 flex-1">
            {t('discussion.search.banner.prefix')} <strong data-testid="discussion-search-banner-position">{t('discussion.search.banner.position', { n: p.index + 1, total: countText(p.total, p.capped) })}</strong>{' '}
            {t('discussion.search.banner.suffix', { q: p.q })}
          </span>
          <IconButton testId="discussion-search-prev" label={t('discussion.search.prev')} icon="chevronUp" size={phone ? 'lg' : 'sm'} disabled={!p.canPrev} onClick={p.onPrev} />
          <IconButton testId="discussion-search-next" label={t('discussion.search.next')} icon="chevronDown" size={phone ? 'lg' : 'sm'} disabled={!p.canNext} onClick={p.onNext} />
        </div>
      )}
      <div ref={listRef} data-testid="discussion-search-window" className={cn('relative flex min-h-0 flex-1 flex-col gap-3.5 overflow-y-auto overscroll-contain', phone ? 'px-3.5 py-3' : 'px-5 py-4.5')}>
        {!p.selected ? (
          <p data-testid="discussion-search-thread-empty" className="m-auto text-body-sm text-fg-muted">
            {t('discussion.search.noSelection')}
          </p>
        ) : win.isPending ? (
          <SkeletonText testId="discussion-search-window-loading" lines={5} />
        ) : win.isError ? (
          <FormError testId="discussion-search-window-error" message={t(errorMessageKey(win.error, { not_found: 'chat.reports.missing' }))} />
        ) : (
          <>
            {win.data.more && (
              <p data-testid="discussion-search-window-older" className="text-center text-caption text-fg-muted">
                {t('discussion.search.olderHidden')}
              </p>
            )}
            {messages.map((m) => {
              const hit = m.id === target
              const parts = m.body ? partsOf(m.body, findMatches(m.body, p.q)) : []
              const name = m.sender?.name ?? t('chat.accountDeleted')
              return (
                <div
                  key={m.id}
                  data-testid={`discussion-search-msg-${m.id}`}
                  data-message-id={m.id}
                  data-highlighted={hit || undefined}
                  className={cn('flex max-w-[78%] items-start gap-2.5', m.mine && 'ms-auto flex-row-reverse')}
                >
                  {!m.mine && <ChatAvatar testId={`discussion-search-msg-${m.id}-avatar`} name={m.sender?.name ?? null} toneKey={m.sender?.id} size={32} />}
                  <div data-testid={`discussion-search-msg-${m.id}-column`} className={cn('flex min-w-0 flex-col gap-1', m.mine ? 'items-end' : 'items-start')}>
                    <div data-testid={`discussion-search-msg-${m.id}-meta`} className="flex items-baseline gap-2 text-micro text-fg-muted">
                      {!m.mine && (
                        <span data-testid={`discussion-search-msg-${m.id}-name`} dir="auto" className="text-body-sm font-semibold text-fg">
                          {name}
                        </span>
                      )}
                      <time data-testid={`discussion-search-msg-${m.id}-time`} dateTime={m.created_at}>
                        {fmt.time(m.created_at)}
                      </time>
                    </div>
                    {m.deleted ? (
                      <p data-testid={`discussion-search-msg-${m.id}-tombstone`} className="rounded-2xl border border-dashed border-border px-3.5 py-2.5 text-body text-fg-muted italic">
                        {tombstone(m)}
                      </p>
                    ) : (
                      <div
                        data-testid={`discussion-search-msg-${m.id}-bubble`}
                        className={cn(
                          'flex min-w-0 flex-col gap-2 px-3.5 py-2.5',
                          m.mine ? 'items-end rounded-ss-3xl rounded-se-2xs rounded-ee-3xl rounded-es-3xl bg-accent text-brand-fg' : 'items-start rounded-ss-2xs rounded-se-3xl rounded-ee-3xl rounded-es-3xl bg-surface-muted text-fg',
                          hit && 'ring-2 ring-warning-bright',
                        )}
                      >
                        {m.file && (
                          <a
                            data-testid={`discussion-search-msg-${m.id}-file`}
                            href={fileUrl(m.file.id)}
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label={t('chat.download', { name: m.file.name })}
                            className="flex items-center gap-2 text-body-sm underline underline-offset-2"
                          >
                            <Icon testId={`discussion-search-msg-${m.id}-file-icon`} name="file" size={16} />
                            <bdi data-testid={`discussion-search-msg-${m.id}-file-name`}>{m.file.name}</bdi>
                          </a>
                        )}
                        {m.body !== '' && (
                          <p data-testid={`discussion-search-msg-${m.id}-body`} dir="auto" className="text-body break-words whitespace-pre-wrap">
                            <Highlight testId={`discussion-search-msg-${m.id}-body`} parts={parts} />
                          </p>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              )
            })}
            {win.data.more_after && (
              <p data-testid="discussion-search-window-newer" className="text-center text-caption text-fg-muted">
                {t('discussion.search.newerHidden')}
              </p>
            )}
          </>
        )}
      </div>
      {phone && p.selected && (
        <div data-testid="discussion-search-open-bar" className="shrink-0 border-t border-border bg-surface px-4 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          <Button testId="discussion-search-open" variant="dark" size="lg" className="w-full" onClick={p.onOpen}>
            {t('discussion.search.openConversation')}
          </Button>
        </div>
      )}
    </section>
  )
}
