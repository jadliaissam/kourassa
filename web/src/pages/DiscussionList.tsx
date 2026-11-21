// The Discussion screen's left column (UX3-T05): "Discussions" with the new
// private message button, the search of the conversations by name, the
// filters Tous / Non lus / Privés / Signalés with their counts, the class
// channel and the students' DMs (newest first, "Plus"). Search of messages
// is UX3-T06; here the field narrows the list by name.
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { conversationStamp } from '../app/chat-stamp'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { SearchField } from '../ui/SearchField'
import { SkeletonText } from '../ui/Skeleton'
import { FormError } from '../admin/period-ui'
import { PresenceDot, UnreadBadge } from '../app/ChatLive'
import type { DmSummary } from '../app/chat-api'
import { ChatAvatar } from './ChatConversation'
import { FILTERS, fold, type ClassRow, type DiscussionFilter } from './discussion-filters'

interface Props {
  /** The class channel's row; null while the channel does not exist. */
  classRow: ClassRow | null
  classSelected: boolean
  onSelectClass: () => void
  dms: DmSummary[]
  dmsLoading: boolean
  dmsError: string | null
  dmsMore: boolean
  moreLoading: boolean
  moreError: string | null
  onMore: () => void
  selectedDm: string | null
  onSelectDm: (d: DmSummary) => void
  online: string[] | undefined
  filter: DiscussionFilter
  onFilter: (f: DiscussionFilter) => void
  counts: { unread: number; reported: number }
  query: string
  onQuery: (q: string) => void
  /** The DMs' switch is off: the list stays readable with a notice. */
  dmOff: boolean
  /** The new private message button (null: not offered: DMs off or read only). */
  onNewDm: (() => void) | null
  /** Opens the message search (UX3-T06), with the text typed in the field (Entrée or the "Rechercher dans les messages" row). */
  onSearch: (q: string) => void
  /** The phone screen (UX3-T07, MobileDiscussion): no column chrome or title (the app header above has them), the class card, the reports banner. */
  phone?: boolean
  /** Phone: "12 en ligne · 48 membres" under the class row (null: not known yet), with the green dot when someone is online. */
  classMeta?: { text: string; online: boolean } | null
  /** Phone: the reports banner (null: the owner has none to examine or may not). */
  onReports?: (() => void) | null
}

/** A conversation's time, by calendar day in the org's zone (app/chat-stamp.ts). */
function useStamp() {
  const fmt = useFormat()
  const { locale } = useI18n()
  const tz = useTimeZone()
  return (at: string | null) => conversationStamp(fmt, locale, tz, at)
}

export function DiscussionList(p: Props) {
  const { t } = useI18n()
  const stamp = useStamp()
  const q = fold(p.query.trim())
  const classLabel = t('discussion.allClass')
  const showClass = p.classRow !== null && (p.filter === 'all' || (p.filter === 'unread' && p.classRow.unread > 0) || (p.filter === 'reported' && p.counts.reported > 0)) && (q === '' || fold(classLabel).includes(q))
  const dms = p.dms.filter((d) => {
    if (p.filter === 'reported') return false
    if (p.filter === 'unread' && !(d.unread && d.unread > 0)) return false
    return q === '' || fold(d.name).includes(q)
  })
  const filtering = p.filter !== 'all' || q !== ''
  const phone = p.phone === true
  const filters = FILTERS.map((f) => (
    <FilterChip
      key={f}
      testId={`class-discussion-filter-${f}`}
      pressed={p.filter === f}
      count={f === 'unread' && p.counts.unread > 0 ? p.counts.unread : f === 'reported' && p.counts.reported > 0 ? p.counts.reported : undefined}
      onClick={() => p.onFilter(f)}
    >
      {t(`discussion.filter.${f}`)}
    </FilterChip>
  ))
  return (
    <aside
      data-testid="class-discussion-list"
      aria-label={t('discussion.conversations')}
      className={cn('flex min-w-0 flex-col', phone ? 'min-h-0 flex-1' : 'flex-[1_1_300px] border-e border-border md:h-170 md:max-w-85')}
    >
      <div data-testid="class-discussion-list-head" className={phone ? 'px-4 pt-3' : 'px-4 pt-4 pb-2'}>
        {!phone && (
        <div data-testid="class-discussion-list-title-row" className="flex items-center justify-between">
          <h2 data-testid="class-discussion-list-title" className="font-display text-title-1-m font-semibold">
            {t('discussion.title')}
          </h2>
          {p.onNewDm && (
            <button
              type="button"
              data-testid="class-discussion-new"
              aria-label={t('discussion.newDm')}
              title={t('discussion.newDm')}
              onClick={p.onNewDm}
              className="grid size-10 place-items-center rounded-full bg-surface-muted text-fg hover:bg-surface-subtle focus-visible:shadow-glow focus-visible:outline-hidden"
            >
              <Icon testId="class-discussion-new-icon" name="pencil" size={18} />
            </button>
          )}
        </div>
        )}
        <SearchField
          testId="class-discussion-search"
          label={t('discussion.searchLabel')}
          placeholder={t(phone ? 'discussion.phone.searchPlaceholder' : 'discussion.search')}
          value={p.query}
          onChange={p.onQuery}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && p.query.trim().length >= 2) p.onSearch(p.query.trim())
          }}
          pill
          size={phone ? 'lg' : 'md'}
          className={phone ? undefined : 'mt-3'}
        />
        {phone ? (
          <div data-testid="class-discussion-filters-wrap" className="-mx-4">
            <ChipRow testId="class-discussion-filters" label={t('discussion.filters')}>
              {filters}
            </ChipRow>
          </div>
        ) : (
          <div data-testid="class-discussion-filters" role="group" aria-label={t('discussion.filters')} className="mt-3 flex flex-wrap gap-1.5">
            {filters}
          </div>
        )}
      </div>
      <div data-testid="class-discussion-list-body" className={cn('min-h-0 flex-1 overflow-y-auto pt-1', phone ? 'px-3 pb-[max(1rem,env(safe-area-inset-bottom))]' : 'px-2 pb-3')}>
        {p.query.trim().length >= 2 && (
          <button
            type="button"
            data-testid="class-discussion-search-messages"
            onClick={() => p.onSearch(p.query.trim())}
            className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-start text-body-sm font-semibold hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
          >
            <span data-testid="class-discussion-search-messages-icon-wrap" className="grid size-9 shrink-0 place-items-center rounded-full bg-accent-subtle text-accent">
              <Icon testId="class-discussion-search-messages-icon" name="search" size={16} />
            </span>
            <bdi data-testid="class-discussion-search-messages-text" className="min-w-0 flex-1 truncate">
              {t('discussion.search.inMessages', { q: p.query.trim() })}
            </bdi>
          </button>
        )}
        {p.classRow && showClass && (
          <>
            <h3 data-testid="class-discussion-section-class" className={cn('px-3 pt-2 pb-1 text-micro font-semibold tracking-[0.08em] text-fg-muted uppercase', phone && 'sr-only')}>
              {t('discussion.section.class')}
            </h3>
            <button
              type="button"
              data-testid="class-chat-row-open"
              aria-current={p.classSelected || undefined}
              onClick={p.onSelectClass}
              className={cn(
                'flex w-full items-center gap-3 text-start focus-visible:shadow-glow focus-visible:outline-hidden',
                phone ? 'min-h-18 rounded-2xl bg-accent-subtle p-3' : cn('rounded-xl px-3 py-2.5', p.classSelected ? 'bg-accent-subtle' : 'hover:bg-surface-muted'),
              )}
            >
              <span data-testid="class-chat-row-icon-wrap" className={cn('grid shrink-0 place-items-center rounded-xl bg-accent text-brand-fg', phone ? 'size-12' : 'size-10')}>
                <Icon testId="class-chat-row-icon" name="users" size={20} />
              </span>
              <span data-testid="class-chat-row-text" className="flex min-w-0 flex-1 flex-col gap-px">
                <span data-testid="class-chat-row-top" className="flex items-center gap-1.5">
                  <span data-testid="class-chat-row-name" className="min-w-0 flex-1 truncate font-semibold">
                    {classLabel}
                  </span>
                  <span data-testid="class-chat-row-time" className={cn('text-micro font-semibold', p.classSelected ? 'text-accent-fg-strong' : 'text-fg-muted')}>
                    {stamp(p.classRow.at)}
                  </span>
                </span>
                <span data-testid="class-chat-row-bottom" className="flex items-center gap-1.5">
                  <span data-testid="class-chat-row-preview" dir="auto" className={cn('min-w-0 flex-1 truncate text-body-sm', p.classRow.unread > 0 ? 'font-semibold text-fg' : 'text-fg-muted')}>
                    {p.classRow.preview}
                  </span>
                  <UnreadBadge testId="class-chat-unread" count={p.classRow.unread} className="bg-accent" />
                </span>
                {phone && p.classMeta && (
                  <span data-testid="class-chat-row-meta" className="flex items-center gap-1.5 text-caption text-accent-fg-strong">
                    {p.classMeta.online && <PresenceDot testId="class-chat-row-meta-dot" online className="size-1.75 bg-success" />}
                    {p.classMeta.text}
                  </span>
                )}
              </span>
            </button>
          </>
        )}
        {phone && p.onReports && p.counts.reported > 0 && (
          <button
            type="button"
            data-testid="class-discussion-reports-banner"
            onClick={p.onReports}
            className="mt-3 flex min-h-12 w-full items-center gap-3 rounded-xl bg-warning-subtle px-3 py-2.5 text-start text-body-sm font-semibold text-warning-fg focus-visible:shadow-glow focus-visible:outline-hidden"
          >
            <span data-testid="class-discussion-reports-banner-count" className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-orange px-1.5 text-micro font-bold text-brand-fg tabular-nums">
              {p.counts.reported}
            </span>
            <span data-testid="class-discussion-reports-banner-text" className="min-w-0 flex-1">
              {t('discussion.phone.reportBanner', { count: p.counts.reported })}
            </span>
            <Icon testId="class-discussion-reports-banner-icon" name="chevronRight" size={16} mirror />
          </button>
        )}
        {p.filter !== 'reported' && (
          <h3 data-testid="class-dm-title" className="px-3 pt-3.5 pb-1 text-micro font-semibold tracking-[0.08em] text-fg-muted uppercase">
            {t('discussion.section.dms')}
          </h3>
        )}
        {p.dmOff && p.filter !== 'reported' && (
          <p data-testid="class-dm-off" role="status" className="mx-3 mb-2 rounded-lg bg-surface-muted px-3 py-2 text-caption text-fg-muted">
            {t('chat.dm.offList')}
          </p>
        )}
        {p.filter === 'reported' ? null : p.dmsLoading ? (
          <div data-testid="class-dm-loading-wrap" className="px-3">
            <SkeletonText testId="class-dm-loading" lines={3} />
          </div>
        ) : p.dmsError ? (
          <div data-testid="class-dm-error-wrap" className="px-3">
            <FormError testId="class-dm-error" message={p.dmsError} />
          </div>
        ) : p.dms.length === 0 && p.selectedDm === null ? (
          <EmptyState testId="class-dm-empty" icon="message" title={t('chat.dm.empty')} />
        ) : (
          <>
            <ul data-testid="class-dm-list" aria-label={t('chat.dm.list')} className="flex flex-col gap-0.5">
              {dms.map((d) => (
                <DmRow key={d.channel_id} d={d} phone={phone} active={p.selectedDm === d.channel_id && !phone} online={p.online?.includes(d.member_id) ?? false} stamp={stamp} onSelect={() => p.onSelectDm(d)} />
              ))}
            </ul>
            {dms.length === 0 && filtering && (
              <p data-testid="class-discussion-no-match" className="px-3 py-2 text-body-sm text-fg-muted">
                {t('discussion.noMatch')}
              </p>
            )}
            {p.dmsMore && (
              <Button testId="class-dm-more" variant="ghost" size="sm" className="mx-3" loading={p.moreLoading} onClick={p.onMore}>
                {t('chat.dm.more')}
              </Button>
            )}
            {p.moreError && (
              <div data-testid="class-dm-more-error-wrap" className="px-3">
                <FormError testId="class-dm-more-error" message={p.moreError} />
              </div>
            )}
          </>
        )}
        {p.filter === 'reported' && !showClass && (
          <p data-testid="class-discussion-no-reported" className="px-3 py-2 text-body-sm text-fg-muted">
            {t('discussion.noMatch')}
          </p>
        )}
      </div>
    </aside>
  )
}

/** A student's DM in the list: initials with the online dot, the name, the last message's time, the unread badge. */
function DmRow({ d, active, phone, online, stamp, onSelect }: { d: DmSummary; active: boolean; phone: boolean; online: boolean; stamp: (at: string | null) => string; onSelect: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const testId = `class-dm-row-${d.member_id}`
  const unread = d.unread ?? 0
  return (
    <li data-testid={testId}>
      <button
        type="button"
        data-testid={`${testId}-open`}
        aria-current={active || undefined}
        onClick={onSelect}
        className={cn('flex w-full items-center gap-3 rounded-xl text-start focus-visible:shadow-glow focus-visible:outline-hidden', phone ? 'min-h-16 px-3 py-3' : 'px-3 py-2.5', active ? 'bg-accent-subtle' : 'hover:bg-surface-muted')}
      >
        <span data-testid={`${testId}-avatar-wrap`} className="relative shrink-0">
          <ChatAvatar testId={`${testId}-avatar`} name={d.name} toneKey={d.member_id} size={40} />
          {online && <PresenceDot testId={`${testId}-online`} online className="absolute -end-px -bottom-px size-2.75 border-2 border-surface bg-success" />}
        </span>
        <span data-testid={`${testId}-text`} className="flex min-w-0 flex-1 flex-col gap-px">
          <span data-testid={`${testId}-top`} className="flex items-center gap-1.5">
            <span data-testid={`${testId}-name`} dir="auto" className={cn('min-w-0 flex-1 truncate', unread > 0 ? 'font-semibold' : 'font-medium')}>
              {d.name}
            </span>
            {d.last_message_at && (
              <time data-testid={`${testId}-time`} dateTime={d.last_message_at} title={fmt.dateTime(d.last_message_at)} className="shrink-0 text-micro text-fg-muted">
                {stamp(d.last_message_at)}
              </time>
            )}
          </span>
          <span data-testid={`${testId}-bottom`} className="flex items-center gap-1.5">
            <span data-testid={`${testId}-preview`} className="min-w-0 flex-1 truncate text-body-sm text-fg-muted">
              {t('discussion.dmWith')}
            </span>
            <UnreadBadge testId={`${testId}-unread`} count={unread} className="bg-accent" />
          </span>
          {online && (
            <span data-testid={`${testId}-online-label`} className="sr-only">
              {t('chat.presence.online')}
            </span>
          )}
        </span>
      </button>
    </li>
  )
}
