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
// Discussion screen (UX3-T05): the three columns of the artboard (conversations,
// thread, details), see DiscussionList.tsx and DiscussionDetails.tsx.
// Spec: docs/specs/chat.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useIsPhone } from '../ui/useIsPhone'
import { FormError } from '../admin/period-ui'
import { ApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import {
  chatNotice,
  chatMessagesQuery,
  chatPresenceQuery,
  classChatKey,
  classChatQuery,
  dmListKey,
  dmListQuery,
  loadOlderDms,
  markReportHandled,
  openDm,
  setChatMute,
  setChatSettings,
  chatReportsQuery,
  chatErrorText,
  type ChatChannel,
  type ChatMessage,
  type ChatReport,
  type DmSummary,
  type ReportStatus,
} from '../app/chat-api'
import { PresenceDot } from '../app/ChatLive'
import { PinnedBanner } from '../app/ChatPinned'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { SearchField } from '../ui/SearchField'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import type { SchoolClass } from '../workspace/classes-api'
import { membersQuery, type Member } from '../workspace/class-members-api'
import { overviewQuery } from '../workspace/overview-api'
import { ChatAvatar, ChatConversation, type AuthorMute } from './ChatConversation'
import { DiscussionDetails, type SwitchState } from './DiscussionDetails'
import { DiscussionList } from './DiscussionList'
import { fold, type ClassRow, type DiscussionFilter } from './discussion-filters'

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
  const toast = useToast()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const chat = useQuery(classChatQuery(cls.id))
  // Every read-only reason: an archived class or org, an inactive owner, an impersonation.
  const readOnly = impersonating || cls.archived_at !== null || (chat.data?.read_only ?? '') !== ''
  const classSwitch = useChatSwitch(cls.id, 'class_enabled')
  const dmSwitch = useChatSwitch(cls.id, 'dm_enabled')
  const channel = chat.data?.channels.find((c) => c.kind === 'class')
  const notice = chat.data && channel ? chatNotice(chat.data, channel, impersonating) : null
  // The owner moderates whatever the switches, never on a read-only class or under impersonation.
  const canModerate = !readOnly
  // Who is online (M8-T05b, UX3-T02s): asked on open, then every minute while the tab is visible.
  const presence = useQuery(chatPresenceQuery(cls.id))
  const online = presence.data?.online_member_ids
  const members = useActiveMembers(cls.id, (canModerate && channel !== undefined) || (online?.length ?? 0) > 0)
  const mute = useAuthorMute(cls.id, members.byAccount)
  const memberCount = useQuery(overviewQuery(cls.id)).data?.counts.students
  // The conversations: the DMs (read whatever the switch) and the class channel's last message (its log is held live).
  const dmList = useQuery(dmListQuery(qc, cls.id))
  const olderDms = useMutation({ mutationFn: () => loadOlderDms(qc, cls.id) })
  const classLog = useQuery({ ...chatMessagesQuery(qc, channel?.id ?? ''), enabled: channel !== undefined })
  const reportsOpen = useInfiniteQuery(chatReportsQuery(cls.id, 'open'))
  const reportCount = reportsOpen.data?.pages[0]?.counts?.open ?? reportsOpen.data?.pages.flatMap((p) => p.reports).length ?? 0
  const [pick, setPick] = useState<{ kind: 'class' } | { kind: 'dm'; dm: DmSummary }>({ kind: 'class' })
  const [filter, setFilter] = useState<DiscussionFilter>('all')
  const [query, setQuery] = useState('')
  const [newDm, setNewDm] = useState(false)
  const [draft, setDraft] = useState<{ text: string; seq: number; channelId: string } | null>(null)
  // A DM that left the list (its member removed) is no longer selected; one just opened, without a message yet, stays.
  const listed = dmList.data?.dms ?? []
  const dmSel = pick.kind === 'dm' ? (listed.find((d) => d.channel_id === pick.dm.channel_id) ?? (pick.dm.last_message_id === '' ? pick.dm : null)) : null
  const dms = dmSel && !listed.some((d) => d.channel_id === dmSel.channel_id) ? [dmSel, ...listed] : listed
  const classShown = dmSel === null
  // Phone (T07 redoes its layout): the columns stack, so a picked conversation scrolls its thread into view.
  const phone = useIsPhone()
  const threadRef = useRef<HTMLElement>(null)
  const select = (next: { kind: 'class' } | { kind: 'dm'; dm: DmSummary }) => {
    setPick(next)
    // An old jump does not fire again in the other conversation.
    setFocus(null)
    if (phone) requestAnimationFrame(() => threadRef.current?.scrollIntoView?.({ block: 'start' }))
  }
  // A report's "Voir le message" and a pin: the class channel, older pages read until it is held.
  const [focus, setFocus] = useState<{ id: string; seq: number } | null>(null)
  const [focusMissing, setFocusMissing] = useState<'absent' | 'gave_up' | null>(null)
  const jump = (messageId: string) => {
    setFocusMissing(null)
    setPick({ kind: 'class' })
    setFocus((f) => ({ id: messageId, seq: (f?.seq ?? 0) + 1 }))
  }
  // "Répondre en privé" and the new message button: the student's DM, made on first use.
  const openDmWith = useMutation({
    mutationFn: async (v: { memberId: string; name: string; quote?: string }) => ({ ...v, ch: await openDm(qc, cls.id, v.memberId) }),
    onSuccess: ({ ch, memberId, name, quote }) => {
      const existing = dmList.data?.dms.find((d) => d.channel_id === ch.id)
      select({ kind: 'dm', dm: existing ?? { channel_id: ch.id, member_id: memberId, name, last_message_id: '', last_message_at: '' } })
      setDraft(quote ? { text: quote, seq: (draft?.seq ?? 0) + 1, channelId: ch.id } : null)
      setNewDm(false)
      setFilter('all')
      setQuery('')
    },
    onError: (err) => toast.push({ kind: 'error', message: chatErrorText(t, err) }),
  })
  const dmsOn = (chat.data?.dm_enabled ?? false) && !readOnly
  const replyPrivate = dmsOn
    ? (m: ChatMessage) => {
        const member = m.sender ? members.byAccount.get(m.sender.id) : undefined
        if (!member || !m.sender) return
        const text = m.body.replace(/\s+/g, ' ').trim() || m.file?.name || ''
        openDmWith.mutate({ memberId: member.id, name: m.sender.name, quote: `${t('discussion.quote', { text: text.length > 140 ? `${text.slice(0, 139)}…` : text })}\n` })
      }
    : undefined
  const last = classLog.data?.messages.at(-1)
  const classRow: ClassRow | null = channel
    ? {
        channelId: channel.id,
        unread: channel.unread ?? 0,
        at: last?.created_at ?? null,
        preview: !last
          ? ''
          : last.deleted
            ? t('chat.deletedUnknown')
            : t(last.mine ? 'discussion.you' : 'discussion.from', { name: last.sender?.name.split(' ')[0] ?? t('chat.accountDeleted'), text: last.body || last.file?.name || t('discussion.file') }),
      }
    : null
  const unreadTotal = (channel?.unread ?? 0) + listed.reduce((n, d) => n + (d.unread ?? 0), 0)
  const switchState = (sw: typeof classSwitch, current: boolean): SwitchState => ({
    checked: sw.wanted ?? current,
    disabled: readOnly || sw.toggle.isPending,
    hint: readOnly ? t('chat.switchReadOnly') : t(sw === classSwitch ? 'chat.switchHint' : 'chat.dm.switchHint'),
    onChange: (on) => {
      if (!readOnly) sw.change(on)
    },
    error: sw.toggle.isError ? t(errorMessageKey(sw.toggle.error, { class_read_only: 'class.error.readOnly' })) : null,
  })
  const dmChannel: ChatChannel | null = dmSel && chat.data ? { id: dmSel.channel_id, kind: 'dm', member_id: dmSel.member_id, enabled: chat.data.dm_enabled, can_send: chat.data.dm_enabled && !readOnly } : null
  const dmNotice = chat.data && dmChannel ? chatNotice(chat.data, dmChannel, impersonating) : null
  const onChannelChanged = () => {
    void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })
    void qc.invalidateQueries({ queryKey: dmListKey(cls.id) })
  }
  const emojis = chat.data?.reaction_emojis ?? []
  return (
    <div data-testid="class-discussion" className="flex flex-col gap-6">
      {chat.isPending ? (
        <section data-testid="class-chat-state" aria-label={t('chat.title')} className="rounded-4xl border border-border bg-surface p-5">
          <SkeletonText testId="class-chat-loading" lines={3} />
        </section>
      ) : chat.isError ? (
        <section data-testid="class-chat-failed" aria-label={t('chat.title')} className="rounded-4xl border border-border bg-surface p-5">
          <FormError testId="class-chat-error" message={t(errorMessageKey(chat.error))} />
        </section>
      ) : (
        <div data-testid="class-chat" className="flex flex-wrap overflow-hidden rounded-4xl border border-border bg-surface">
          <DiscussionList
            classRow={classRow}
            classSelected={classShown}
            onSelectClass={() => select({ kind: 'class' })}
            dms={dms}
            dmsLoading={dmList.isPending}
            dmsError={dmList.isError ? t(errorMessageKey(dmList.error)) : null}
            dmsMore={dmList.data?.more ?? false}
            moreLoading={olderDms.isPending}
            moreError={olderDms.isError ? t(errorMessageKey(olderDms.error)) : null}
            onMore={() => olderDms.mutate()}
            selectedDm={dmSel?.channel_id ?? null}
            onSelectDm={(d) => select({ kind: 'dm', dm: d })}
            online={online}
            filter={filter}
            onFilter={setFilter}
            counts={{ unread: unreadTotal, reported: reportCount }}
            query={query}
            onQuery={setQuery}
            dmOff={!chat.data.dm_enabled}
            onNewDm={dmsOn ? () => setNewDm(true) : null}
          />
          <section
            ref={threadRef}
            data-testid="class-discussion-thread"
            aria-label={t('discussion.conversation', { name: dmSel ? dmSel.name : t('discussion.allClass') })}
            className="flex h-136 min-w-0 flex-[999_1_440px] flex-col md:h-170"
          >
            {dmSel ? (
              <div data-testid="class-dm-open-head" className="flex items-center gap-3 border-b border-border px-4 py-3">
                <span data-testid="class-dm-open-avatar-wrap" className="relative shrink-0">
                  <ChatAvatar testId="class-dm-open-avatar" name={dmSel.name} toneKey={dmSel.member_id} size={40} />
                  {online?.includes(dmSel.member_id) && <PresenceDot testId="class-dm-open-online" online className="absolute -end-px -bottom-px size-2.75 border-2 border-surface bg-success" />}
                </span>
                <div data-testid="class-dm-open-text" className="min-w-0 flex-1">
                  <h3 data-testid="class-dm-open-title" dir="auto" className="truncate text-heading font-semibold">
                    {dmSel.name}
                  </h3>
                  <p data-testid="class-dm-open-sub" className="text-caption text-fg-muted">
                    {online?.includes(dmSel.member_id) ? t('chat.presence.online') : t('discussion.dmWith')}
                  </p>
                </div>
              </div>
            ) : (
              <div data-testid="class-chat-heading" className="flex items-center gap-3 border-b border-border px-4 py-3">
                <span data-testid="class-chat-heading-icon-wrap" className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent text-brand-fg">
                  <Icon testId="class-chat-heading-icon" name="users" size={20} />
                </span>
                <div data-testid="class-chat-heading-text" className="min-w-0 flex-1">
                  <h3 data-testid="class-chat-title" className="text-heading font-semibold">
                    {t('discussion.allClass')}
                  </h3>
                  {memberCount !== undefined && (
                    <p data-testid="class-chat-presence" className="flex items-center gap-1.5 text-caption text-fg-muted">
                      {presence.data?.online_count !== undefined && <PresenceDot testId="class-chat-presence-dot" online={presence.data.online_count > 0} className="size-1.75 bg-success" />}
                      {presence.data?.online_count !== undefined ? t('discussion.presence', { online: presence.data.online_count, count: memberCount }) : t('class.studentsCount', { count: memberCount })}
                    </p>
                  )}
                </div>
              </div>
            )}
            {classShown && channel && <PinnedBanner testId="class-chat-pinned" channelId={channel.id} onJump={jump} />}
            {focusMissing && classShown && (
              <p data-testid="class-chat-focus-missing" role="status" className="bg-surface-muted px-4 py-2 text-sm text-fg-muted">
                {t(focusMissing === 'absent' ? 'chat.reports.missing' : 'chat.reports.notReached')}
              </p>
            )}
            {dmSel && dmChannel ? (
              <div data-testid="class-dm-open" className="flex min-h-0 flex-1 flex-col">
                <ChatConversation
                  key={dmChannel.id}
                  testId="class-dm-conversation"
                  dm
                  fill
                  channelId={dmChannel.id}
                  canSend={dmChannel.can_send}
                  upload={chat.data.upload ?? null}
                  notice={dmNotice && t(dmNotice)}
                  label={t('chat.dm.with', { name: dmSel.name })}
                  canModerate={!readOnly}
                  emojis={emojis}
                  composer={{
                    placeholder: t('discussion.placeholder.dm', { name: dmSel.name }),
                    label: t('discussion.label.dm', { name: dmSel.name }),
                    help: t('discussion.help.noFile', { who: t('discussion.who.dm', { name: dmSel.name }) }),
                    draft: draft?.channelId === dmChannel.id ? draft : undefined,
                  }}
                  onChannelChanged={onChannelChanged}
                />
              </div>
            ) : channel ? (
              <div data-testid="class-chat-conversation-wrap" className="flex min-h-0 flex-1 flex-col">
                <ChatConversation
                  key={channel.id}
                  testId="class-chat-conversation"
                  fill
                  channelId={channel.id}
                  canSend={channel.can_send}
                  upload={chat.data.upload ?? null}
                  notice={notice && t(notice)}
                  canModerate={canModerate}
                  canPin={canModerate}
                  canPinNew={chat.data.class_enabled}
                  mute={canModerate ? mute : undefined}
                  emojis={emojis}
                  onReplyPrivate={replyPrivate}
                  canReplyPrivate={(m) => Boolean(m.sender && members.byAccount.has(m.sender.id))}
                  composer={{
                    placeholder: t('discussion.placeholder.class'),
                    label: t('discussion.label.class'),
                    help: memberCount !== undefined ? t('discussion.help.noFile', { who: t('discussion.who.class', { count: memberCount }) }) : undefined,
                  }}
                  focus={focus}
                  onFocusDone={() => setFocus(null)}
                  onFocusMissing={setFocusMissing}
                  onChannelChanged={() => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })}
                />
              </div>
            ) : (
              <EmptyState testId="class-chat-never" icon="message" title={t('chat.neverOn')} />
            )}
          </section>
          <DiscussionDetails
            channelId={dmSel ? dmSel.channel_id : (channel?.id ?? null)}
            dm={dmSel ? { name: dmSel.name, memberId: dmSel.member_id, online: online?.includes(dmSel.member_id) ?? false } : null}
            classTitle={cls.title}
            onlineIds={online}
            names={members.names}
            reports={channel ? { open: reportCount } : null}
            onExamine={() => document.getElementById('reports')?.scrollIntoView?.({ block: 'start' })}
            onJump={jump}
            classSwitch={switchState(classSwitch, chat.data.class_enabled)}
            dmSwitch={switchState(dmSwitch, chat.data.dm_enabled)}
          />
        </div>
      )}
      {chat.data && channel && <ReportsSection classId={cls.id} readOnly={readOnly} link={reportsLink} onJump={jump} />}
      <NewDmDialog
        open={newDm}
        onClose={() => setNewDm(false)}
        members={[...members.byAccount.values()]}
        busy={openDmWith.isPending}
        onPick={(m) => openDmWith.mutate({ memberId: m.id, name: m.display_name })}
      />
    </div>
  )
}

/** "Nouveau message privé": the class's active students, narrowed by name; a pick opens (or makes) the DM. */
function NewDmDialog({ open, onClose, members, busy, onPick }: { open: boolean; onClose: () => void; members: Member[]; busy: boolean; onPick: (m: Member) => void }) {
  const { t } = useI18n()
  const [q, setQ] = useState('')
  const shown = members.filter((m) => fold(m.display_name).includes(fold(q.trim()))).sort((a, b) => a.display_name.localeCompare(b.display_name))
  const close = () => {
    setQ('')
    onClose()
  }
  return (
    <Modal testId="class-discussion-new-dialog" open={open} onClose={close} busy={busy} title={t('discussion.newDm.title')} closeLabel={t('common.close')}>
      <div data-testid="class-discussion-new-dialog-body" className="flex flex-col gap-3 p-5">
        <SearchField testId="class-discussion-new-search" label={t('discussion.newDm.search')} placeholder={t('discussion.newDm.search')} value={q} onChange={setQ} variant="bordered" />
        {shown.length === 0 ? (
          <p data-testid="class-discussion-new-empty" className="text-sm text-fg-muted">
            {t('discussion.newDm.empty')}
          </p>
        ) : (
          <ul data-testid="class-discussion-new-list" className="flex max-h-72 flex-col overflow-y-auto">
            {shown.map((m) => (
              <li key={m.id} data-testid={`class-discussion-new-item-${m.id}`}>
                <button
                  type="button"
                  data-testid={`class-discussion-new-pick-${m.id}`}
                  disabled={busy}
                  onClick={() => onPick(m)}
                  className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-start hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
                >
                  <ChatAvatar testId={`class-discussion-new-avatar-${m.id}`} name={m.display_name} toneKey={m.id} size={34} />
                  <bdi data-testid={`class-discussion-new-name-${m.id}`}>{m.display_name}</bdi>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Modal>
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

