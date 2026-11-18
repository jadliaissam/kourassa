// The class's "Discussion" tab for the professor (M8-T01b): the class
// channel's switch (off by default; turning it on the first time makes the
// channel) and, once the channel exists, its conversation. Off: the history
// stays readable with a notice, nothing is sent. Read only on an archived
// class and under impersonation (the server refuses both too).
// Below it, the private messages (M8-T02b): the DMs' switch, the list of
// the students who have a message in their DM (newest first, "Plus" for
// older ones), and the selected one's conversation.
// Moderation (M8-T04b): the owner deletes any message (class channel and
// DMs) and mutes or unmutes a student from her message in the class
// channel; "Signalements" lists the students' reports (open or handled,
// "Plus"), marks one handled and jumps to its message in the conversation.
// Unread, presence (M8-T05b): the class channel's and each DM's unread
// badge, the class's online students (asked on open and every minute while
// the tab is visible) and a dot on each online student's DM.
// Spec: docs/specs/chat.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { ApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import {
  chatNotice,
  chatPresenceQuery,
  classChatKey,
  classChatQuery,
  dmListKey,
  dmListQuery,
  loadOlderDms,
  markReportHandled,
  setChatMute,
  setChatSettings,
  chatReportsQuery,
  chatErrorText,
  type ChatChannel,
  type ChatReport,
  type ClassChat,
  type DmSummary,
  type ReportStatus,
} from '../app/chat-api'
import { OnlineStudents, PresenceDot, UnreadBadge } from '../app/ChatLive'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import type { SchoolClass } from '../workspace/classes-api'
import { membersQuery, type Member } from '../workspace/class-members-api'
import { ChatAvatar, ChatConversation, type AuthorMute } from './ChatConversation'

type Setting = 'class_enabled' | 'dm_enabled'

/** A switch of the class's chat: shown changed at once; the answer (or a refusal's refetch) settles it. */
function useChatSwitch(classId: string, setting: Setting) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [wanted, setWanted] = useState<boolean | null>(null)
  const toggle = useMutation({
    mutationFn: (on: boolean) => setChatSettings(qc, classId, setting === 'class_enabled' ? { class_enabled: on } : { dm_enabled: on }),
    onSettled: () => setWanted(null),
    onSuccess: (c) =>
      toast.push({
        kind: 'success',
        message: t(setting === 'class_enabled' ? (c.class_enabled ? 'chat.enabled' : 'chat.disabled') : c.dm_enabled ? 'chat.dm.enabled' : 'chat.dm.disabled'),
      }),
    onError: () => void qc.invalidateQueries({ queryKey: classChatKey(classId) }),
  })
  const change = (on: boolean) => {
    setWanted(on)
    toggle.mutate(on)
  }
  return { wanted, toggle, change }
}

/**
 * The class's active members by account (the messages name their sender's
 * account): every page of the members list, read in turn (a class's roster
 * is bounded), for the mute from a message's author. Shared with the
 * Students tab's cache, which a mute reads again.
 */
function useActiveMembers(classId: string, enabled: boolean) {
  const members = useInfiniteQuery({ ...membersQuery(classId, 'all'), enabled })
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = members
  useEffect(() => {
    if (enabled && hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [enabled, hasNextPage, isFetchingNextPage, fetchNextPage])
  return useMemo(() => {
    const byAccount = new Map<string, Member>()
    const names = new Map<string, string>()
    for (const page of members.data?.pages ?? [])
      for (const m of page.members)
        if (m.status === 'active') {
          byAccount.set(m.account_id, m)
          names.set(m.id, m.display_name)
        }
    return { byAccount, names }
  }, [members.data])
}

function useAuthorMute(classId: string, byAccount: Map<string, Member>): AuthorMute {
  const qc = useQueryClient()
  return {
    stateOf: (sender) => {
      const m = sender.role === 'student' ? byAccount.get(sender.id) : undefined
      return m ? { muted: Boolean(m.chat_muted_at) } : null
    },
    set: async (sender, muted) => {
      const m = byAccount.get(sender.id)
      // No longer an active member since the menu was drawn: say so, never a success.
      if (!m) throw new ApiError(404, 'member_not_found', 'not an active member')
      await setChatMute(qc, classId, m.id, muted)
    },
  }
}

/** `reportsLink`: set by the bell's link to "Signalements" (a new value per navigation), else null. */
export function DiscussionTab({ cls, reportsLink = null }: { cls: SchoolClass; reportsLink?: string | null }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const chat = useQuery(classChatQuery(cls.id))
  // Every read-only reason: an archived class or org, an inactive owner, an impersonation.
  const readOnly = impersonating || cls.archived_at !== null || (chat.data?.read_only ?? '') !== ''
  const { wanted, toggle, change } = useChatSwitch(cls.id, 'class_enabled')
  const channel = chat.data?.channels.find((c) => c.kind === 'class')
  const notice = chat.data && channel ? chatNotice(chat.data, channel, impersonating) : null
  // The owner moderates whatever the switches, never on a read-only class or under impersonation.
  const canModerate = !readOnly
  // Who is online (M8-T05b): asked on open, then every minute while the tab is visible.
  const presence = useQuery(chatPresenceQuery(cls.id))
  const online = presence.data?.online_member_ids
  const members = useActiveMembers(cls.id, (canModerate && channel !== undefined) || (online?.length ?? 0) > 0)
  const mute = useAuthorMute(cls.id, members.byAccount)
  // A report's "Voir le message": the conversation reads older pages until it holds it.
  const [focus, setFocus] = useState<{ id: string; seq: number } | null>(null)
  const [focusMissing, setFocusMissing] = useState<'absent' | 'gave_up' | null>(null)
  const conversationRef = useRef<HTMLDivElement>(null)
  const jump = (messageId: string) => {
    setFocusMissing(null)
    setFocus((f) => ({ id: messageId, seq: (f?.seq ?? 0) + 1 }))
    conversationRef.current?.scrollIntoView?.({ block: 'start' })
  }
  return (
    <div data-testid="class-discussion" className="flex flex-col gap-6">
      <section data-testid="class-chat" aria-labelledby="class-chat-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <div data-testid="class-chat-heading">
          <h2 data-testid="class-chat-title" id="class-chat-title" className="flex items-center gap-2 text-base font-semibold">
            {t('chat.title')}
            <UnreadBadge testId="class-chat-unread" count={channel?.unread ?? 0} />
          </h2>
          <p data-testid="class-chat-hint" className="text-sm text-fg-muted">
            {t('chat.hint')}
          </p>
          {online && <OnlineStudents testId="class-chat-online" ids={online} names={members.names} />}
        </div>
        {chat.isPending ? (
          <SkeletonText testId="class-chat-loading" lines={3} />
        ) : chat.isError ? (
          <FormError testId="class-chat-error" message={t(errorMessageKey(chat.error))} />
        ) : (
          <>
            <Checkbox
              testId="class-chat-switch"
              role="switch"
              label={t('chat.switch')}
              hint={readOnly ? t('chat.switchReadOnly') : t('chat.switchHint')}
              checked={wanted ?? chat.data.class_enabled}
              disabled={readOnly || toggle.isPending}
              onChange={(e) => {
                if (!readOnly) change(e.target.checked)
              }}
            />
            {toggle.isError && <FormError testId="class-chat-switch-error" message={t(errorMessageKey(toggle.error, { class_read_only: 'class.error.readOnly' }))} />}
            {channel ? (
              <div data-testid="class-chat-conversation-wrap" ref={conversationRef} className="flex scroll-mt-20 flex-col gap-2">
                {focusMissing && (
                  <p data-testid="class-chat-focus-missing" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
                    {t(focusMissing === 'absent' ? 'chat.reports.missing' : 'chat.reports.notReached')}
                  </p>
                )}
                <ChatConversation
                  key={channel.id}
                  testId="class-chat-conversation"
                  channelId={channel.id}
                  canSend={channel.can_send}
                  upload={chat.data.upload ?? null}
                  notice={notice && t(notice)}
                  canModerate={canModerate}
                  mute={canModerate ? mute : undefined}
                  focus={focus}
                  onFocusMissing={setFocusMissing}
                  onChannelChanged={() => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })}
                />
              </div>
            ) : (
              <EmptyState testId="class-chat-never" icon="message" title={t('chat.neverOn')} />
            )}
          </>
        )}
      </section>
      {chat.data && channel && <ReportsSection classId={cls.id} readOnly={readOnly} link={reportsLink} onJump={jump} />}
      {chat.data && <DmSection cls={cls} chat={chat.data} readOnly={readOnly} impersonating={impersonating} online={online} />}
    </div>
  )
}

/**
 * "Signalements" (M8-T04b): the students' reports of the class channel's
 * messages, open or handled, newest first ("Plus"), each with the message
 * (or its tombstone), the reporter, the reason and the date in the org's
 * zone; "Marquer comme traité" and "Voir le message". A new report reads the
 * list again (chat.reported on the owner's bell). The bell's link scrolls it
 * into view.
 */
function ReportsSection({ classId, readOnly, link, onJump }: { classId: string; readOnly: boolean; link: string | null; onJump: (messageId: string) => void }) {
  const { t } = useI18n()
  const [status, setStatus] = useState<ReportStatus>('open')
  // Each bell link shows the open reports (the new one), whatever filter was picked before.
  const [seenLink, setSeenLink] = useState(link)
  if (link !== seenLink) {
    setSeenLink(link)
    if (link !== null) setStatus('open')
  }
  const reports = useInfiniteQuery(chatReportsQuery(classId, status))
  const rows = reports.data?.pages.flatMap((p) => p.reports) ?? []
  const ref = useRef<HTMLElement>(null)
  useEffect(() => {
    if (link === null) return
    ref.current?.scrollIntoView?.({ block: 'start' })
  }, [link])
  return (
    <section
      ref={ref}
      id="reports"
      data-testid="class-reports"
      aria-labelledby="class-reports-title"
      className="flex scroll-mt-20 flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <div data-testid="class-reports-heading" className="flex flex-wrap items-start justify-between gap-2">
        <div data-testid="class-reports-heading-text" className="min-w-0">
          <h2 data-testid="class-reports-title" id="class-reports-title" className="text-base font-semibold">
            {t('chat.reports.title')}
          </h2>
          <p data-testid="class-reports-hint" className="text-sm text-fg-muted">
            {t('chat.reports.hint')}
          </p>
        </div>
        <div data-testid="class-reports-filter" role="group" aria-label={t('chat.reports.filter')} className="inline-flex rounded-lg border border-border p-0.5">
          {(['open', 'handled'] as const).map((s) => (
            <button
              key={s}
              type="button"
              data-testid={`class-reports-filter-${s}`}
              aria-pressed={status === s}
              onClick={() => setStatus(s)}
              className={cn(
                'rounded-md px-3 py-1 text-sm transition-colors duration-150 focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none',
                status === s ? 'bg-accent/10 font-medium text-accent' : 'text-fg-muted hover:text-fg',
              )}
            >
              {t(`chat.reports.${s}`)}
            </button>
          ))}
        </div>
      </div>
      {reports.isPending ? (
        <SkeletonText testId="class-reports-loading" lines={3} />
      ) : reports.isError ? (
        <FormError testId="class-reports-error" message={t(errorMessageKey(reports.error))} />
      ) : rows.length === 0 ? (
        <EmptyState testId="class-reports-empty" icon="flag" title={t(status === 'open' ? 'chat.reports.emptyOpen' : 'chat.reports.emptyHandled')} />
      ) : (
        <>
          <ul data-testid="class-reports-list" aria-label={t('chat.reports.title')} className="flex flex-col divide-y divide-border">
            {rows.map((r) => (
              <ReportRow key={r.id} classId={classId} r={r} readOnly={readOnly} onJump={onJump} />
            ))}
          </ul>
          {reports.hasNextPage && (
            <Button
              testId="class-reports-more"
              variant="ghost"
              size="sm"
              className="self-center"
              loading={reports.isFetchingNextPage}
              onClick={() => void reports.fetchNextPage()}
            >
              {t('chat.dm.more')}
            </Button>
          )}
        </>
      )}
    </section>
  )
}

function ReportRow({ classId, r, readOnly, onJump }: { classId: string; r: ChatReport; readOnly: boolean; onJump: (messageId: string) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const testId = `class-reports-row-${r.id}`
  const handled = useMutation({
    mutationFn: () => markReportHandled(qc, classId, r.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('chat.reports.handledDone') }),
    onError: (err) => toast.push({ kind: 'error', message: chatErrorText(t, err) }),
  })
  const m = r.message
  return (
    <li data-testid={testId} className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0">
      <div data-testid={`${testId}-meta`} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-fg-muted">
        <span data-testid={`${testId}-reporter`}>
          {t('chat.reports.by')} <bdi data-testid={`${testId}-reporter-name`} className="font-medium text-fg">{r.reporter.name}</bdi>
        </span>
        <time data-testid={`${testId}-at`} dateTime={r.created_at}>
          {fmt.dateTime(r.created_at)}
        </time>
        {r.handled_at && (
          <Badge testId={`${testId}-handled`} tone="success">
            {t('chat.reports.handledAt', { date: fmt.dateTime(r.handled_at) })}
          </Badge>
        )}
      </div>
      <div data-testid={`${testId}-message`} className="flex flex-col gap-0.5 rounded-lg bg-surface-muted px-3 py-2">
        <span data-testid={`${testId}-sender`} dir="auto" className="text-xs font-medium">
          {m.sender?.name ?? t('chat.accountDeleted')}
        </span>
        {m.deleted ? (
          <p data-testid={`${testId}-tombstone`} className="text-sm text-fg-muted italic">
            {t('chat.deletedUnknown')}
          </p>
        ) : (
          <p data-testid={`${testId}-body`} dir="auto" className="line-clamp-4 text-sm break-words whitespace-pre-wrap">
            {m.body || m.file?.name}
          </p>
        )}
      </div>
      {r.reason && (
        <p data-testid={`${testId}-reason`} className="text-sm">
          <span data-testid={`${testId}-reason-label`} className="text-fg-muted">
            {t('chat.reports.reason')}{' '}
          </span>
          <bdi data-testid={`${testId}-reason-text`} className="whitespace-pre-wrap">
            {r.reason}
          </bdi>
        </p>
      )}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap gap-2">
        <Button testId={`${testId}-jump`} variant="secondary" size="sm" onClick={() => onJump(m.id)}>
          {t('chat.reports.jump')}
        </Button>
        {!r.handled_at && !readOnly && (
          <Button testId={`${testId}-handle`} variant="ghost" size="sm" loading={handled.isPending} onClick={() => handled.mutate()}>
            {t('chat.reports.markHandled')}
          </Button>
        )}
      </div>
    </li>
  )
}

/**
 * The private messages: the switch, the list (read whatever the switch, the
 * first page again on each DM event: app/chat-api.ts) and the selected
 * conversation. The owner writes while on and not read only; off, the list
 * and the conversations stay readable with a notice.
 */
function DmSection({
  cls,
  chat,
  readOnly,
  impersonating,
  online,
}: {
  cls: SchoolClass
  chat: ClassChat
  readOnly: boolean
  impersonating: boolean
  online: string[] | undefined
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { wanted, toggle, change } = useChatSwitch(cls.id, 'dm_enabled')
  const list = useQuery(dmListQuery(qc, cls.id))
  const more = useMutation({ mutationFn: () => loadOlderDms(qc, cls.id) })
  const [picked, setPicked] = useState<DmSummary | null>(null)
  // A DM that left the list (its member removed) is no longer selected.
  const selected = (picked && list.data?.dms.find((d) => d.channel_id === picked.channel_id)) ?? null
  // The selected DM as a channel: the owner sends while on, not read only, not impersonating.
  const channel: ChatChannel | null = selected && {
    id: selected.channel_id,
    kind: 'dm',
    member_id: selected.member_id,
    enabled: chat.dm_enabled,
    can_send: chat.dm_enabled && !readOnly,
  }
  const notice = channel && chatNotice(chat, channel, impersonating)
  return (
    <section data-testid="class-dm" aria-labelledby="class-dm-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="class-dm-heading">
        <h2 data-testid="class-dm-title" id="class-dm-title" className="text-base font-semibold">
          {t('chat.dm.title')}
        </h2>
        <p data-testid="class-dm-hint" className="text-sm text-fg-muted">
          {t('chat.dm.hint')}
        </p>
      </div>
      <Checkbox
        testId="class-dm-switch"
        role="switch"
        label={t('chat.dm.switch')}
        hint={readOnly ? t('chat.switchReadOnly') : t('chat.dm.switchHint')}
        checked={wanted ?? chat.dm_enabled}
        disabled={readOnly || toggle.isPending}
        onChange={(e) => {
          if (!readOnly) change(e.target.checked)
        }}
      />
      {toggle.isError && <FormError testId="class-dm-switch-error" message={t(errorMessageKey(toggle.error, { class_read_only: 'class.error.readOnly' }))} />}
      {!chat.dm_enabled && (
        <p data-testid="class-dm-off" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
          {t('chat.dm.offList')}
        </p>
      )}
      {list.isPending ? (
        <SkeletonText testId="class-dm-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="class-dm-error" message={t(errorMessageKey(list.error))} />
      ) : list.data.dms.length === 0 && !selected ? (
        <EmptyState testId="class-dm-empty" icon="message" title={t('chat.dm.empty')} />
      ) : (
        <div data-testid="class-dm-layout" className="grid gap-4 md:grid-cols-[minmax(0,16rem)_minmax(0,1fr)]">
          <div data-testid="class-dm-side" className="flex min-w-0 flex-col gap-2">
            <ul data-testid="class-dm-list" aria-label={t('chat.dm.list')} className="flex flex-col gap-1">
              {list.data.dms.map((d) => (
                <DmRow
                  key={d.channel_id}
                  d={d}
                  active={selected?.channel_id === d.channel_id}
                  online={online?.includes(d.member_id) ?? false}
                  onSelect={() => setPicked(d)}
                />
              ))}
            </ul>
            {list.data.more && (
              <Button testId="class-dm-more" variant="ghost" size="sm" loading={more.isPending} onClick={() => more.mutate()}>
                {t('chat.dm.more')}
              </Button>
            )}
            {more.isError && <FormError testId="class-dm-more-error" message={t(errorMessageKey(more.error))} />}
          </div>
          {selected && channel && (
            <div data-testid="class-dm-open" className="flex min-w-0 flex-col gap-3">
              <div data-testid="class-dm-open-head" className="flex items-center justify-between gap-2">
                <h3 data-testid="class-dm-open-title" dir="auto" className="truncate text-sm font-semibold">
                  {t('chat.dm.with', { name: selected.name })}
                </h3>
                <Button testId="class-dm-close" variant="ghost" size="sm" onClick={() => setPicked(null)}>
                  {t('chat.dm.close')}
                </Button>
              </div>
              <ChatConversation
                key={channel.id}
                testId="class-dm-conversation"
                dm
                channelId={channel.id}
                canSend={channel.can_send}
                upload={chat.upload ?? null}
                notice={notice && t(notice)}
                label={t('chat.dm.with', { name: selected.name })}
                canModerate={!readOnly}
                onChannelChanged={() => {
                  void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })
                  void qc.invalidateQueries({ queryKey: dmListKey(cls.id) })
                }}
              />
            </div>
          )}
        </div>
      )}
    </section>
  )
}

/** A student's DM in the list: initials (no photo) with the online dot, the name, the last message's time in the org's zone, the unread badge. */
function DmRow({ d, active, online, onSelect }: { d: DmSummary; active: boolean; online: boolean; onSelect: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const testId = `class-dm-row-${d.member_id}`
  return (
    <li data-testid={testId}>
      <button
        type="button"
        data-testid={`${testId}-open`}
        aria-current={active || undefined}
        onClick={onSelect}
        className={cn(
          'flex w-full items-center gap-2 rounded-lg px-2 py-2 text-start hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden',
          active && 'bg-brand-subtle',
        )}
      >
        <span data-testid={`${testId}-avatar-wrap`} className="relative shrink-0">
          <ChatAvatar testId={`${testId}-avatar`} name={d.name} />
          {online && <PresenceDot testId={`${testId}-online`} online className="absolute -end-0.5 -bottom-0.5 size-2.5 ring-2 ring-surface" />}
        </span>
        <span data-testid={`${testId}-text`} className="flex min-w-0 flex-1 flex-col">
          <span data-testid={`${testId}-name`} dir="auto" className="truncate text-sm font-medium">
            {d.name}
          </span>
          <time data-testid={`${testId}-time`} dateTime={d.last_message_at} className="text-xs text-fg-muted">
            {fmt.dateTime(d.last_message_at)}
          </time>
          {online && (
            <span data-testid={`${testId}-online-label`} className="sr-only">
              {t('chat.presence.online')}
            </span>
          )}
        </span>
        <UnreadBadge testId={`${testId}-unread`} count={d.unread ?? 0} />
      </button>
    </li>
  )
}
