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
// Phone (UX3-T07): below 768 px the same state drives the artboards' flow, one
// full-screen layer per screen (DiscussionPhone.tsx): the conversation list, a
// thread (the details in a sheet), the search and the reports review. Where the
// flow is lives in the URL when the class page gives it (discussion-nav.ts).
// Spec: docs/specs/chat.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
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
  openDm,
  setChatMute,
  setChatSettings,
  chatReportsQuery,
  chatErrorText,
  type ChatChannel,
  type ChatMessage,
  type DmSummary,
} from '../app/chat-api'
import { PresenceDot } from '../app/ChatLive'
import { PinnedBanner } from '../app/ChatPinned'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { BottomSheet } from '../ui/BottomSheet'
import { IconButton } from '../ui/IconButton'
import { MobileAppHeader } from '../ui/MobileAppHeader'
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
import { ClassTile, PhoneScreen, PhoneThread } from './DiscussionPhone'
import { useLocalNav, type DiscussionNav } from './discussion-nav'
import { fold, type ClassRow, type DiscussionFilter } from './discussion-filters'

// The search and the reports review are their own chunks: the tab opens without them.
const DiscussionSearchMode = lazy(() => import('./DiscussionSearch').then((m) => ({ default: m.DiscussionSearchMode })))
const DiscussionReportsMode = lazy(() => import('./DiscussionReports').then((m) => ({ default: m.DiscussionReportsMode })))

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
  // Settled: not asked, or every page read (or the read failed): the roster will not grow any more.
  const settled = !enabled || members.isError || (members.isSuccess && !hasNextPage && !isFetchingNextPage)
  return useMemo(() => {
    const byAccount = new Map<string, Member>()
    const names = new Map<string, string>()
    for (const page of members.data?.pages ?? [])
      for (const m of page.members)
        if (m.status === 'active') {
          byAccount.set(m.account_id, m)
          names.set(m.id, m.display_name)
        }
    return { byAccount, names, settled }
  }, [members.data, settled])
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
export function DiscussionTab({ cls, reportsLink = null, nav: urlNav, onExit }: { cls: SchoolClass; reportsLink?: string | null; nav?: DiscussionNav; onExit?: () => void }) {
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
  type Pick = { kind: 'class' } | { kind: 'dm'; dm: DmSummary }
  const [pick, setPick] = useState<Pick>({ kind: 'class' })
  // Phone: a student's DM made from the address alone (a reload at a thread whose DM has no message yet).
  const [opened, setOpened] = useState<DmSummary | null>(null)
  const [filter, setFilter] = useState<DiscussionFilter>('all')
  const [query, setQuery] = useState('')
  const [newDm, setNewDm] = useState(false)
  // The three screens of the tab: the conversations, the message search and the reports review (UX3-T06).
  // Desktop keeps them as state; the phone's flow is the address (UX3-T07), or local state without a router.
  const phone = useIsPhone()
  const localNav = useLocalNav({ chat: reportsLink !== null ? 'reports' : undefined })
  const nav = urlNav ?? localNav
  const [deskMode, setMode] = useState<'chat' | 'search' | 'reports'>(reportsLink !== null ? 'reports' : 'chat')
  const mode: 'chat' | 'search' | 'reports' = phone ? (nav.chat ?? 'chat') : deskMode
  // The control that opened a screen takes the focus back when its own button (Annuler, Retour, Esc) closes it.
  const opener = useRef<string | null>(null)
  const remember = () => {
    opener.current = document.activeElement?.getAttribute('data-testid') ?? null
  }
  // The screen behind is drawn again when a layer closes: give it a few frames, then the focus goes back to what opened the layer.
  const restore = () => {
    const id = opener.current
    if (!id) return
    let tries = 0
    const go = () => {
      const el = document.querySelector<HTMLElement>(`[data-testid="${CSS.escape(id)}"]`)
      if (el) el.focus()
      else if (tries++ < 10) requestAnimationFrame(go)
    }
    requestAnimationFrame(go)
  }
  const enter = (next: 'search' | 'reports') => {
    remember()
    if (phone) nav.go({ chat: next }, 'push')
    else setMode(next)
  }
  const leave = () => {
    if (phone) nav.back({})
    else setMode('chat')
    restore()
  }
  const [searchSeed, setSearchSeed] = useState('')
  const [seenLink, setSeenLink] = useState(reportsLink)
  if (reportsLink !== seenLink) {
    setSeenLink(reportsLink)
    if (reportsLink !== null) setMode('reports')
  }
  // Phone: a thread is open (the address names it), the screens above it closed.
  const threadOpen = phone && mode === 'chat' && nav.thread !== undefined
  const [detailsOpen, setDetailsOpen] = useState(false)
  const meId = useQuery({ ...meQuery, enabled: false }).data?.id ?? ''
  const openSearch = (q = '') => {
    setSearchSeed(q)
    enter('search')
  }
  const [draft, setDraft] = useState<{ text: string; seq: number; channelId: string } | null>(null)
  // A DM that left the list (its member removed) is no longer selected; one just opened, without a message yet, stays.
  const listed = dmList.data?.dms ?? []
  // On a phone with a thread open, the address says which one (back and reload follow it); else the picked one.
  const wantMember = phone && nav.thread !== undefined && nav.thread !== 'class' ? nav.thread : null
  const urlDm = wantMember === null ? undefined : (listed.find((d) => d.member_id === wantMember) ?? (opened?.member_id === wantMember ? opened : undefined) ?? (pick.kind === 'dm' && pick.dm.member_id === wantMember ? pick.dm : undefined))
  const shown: Pick = phone && nav.thread !== undefined ? (urlDm ? { kind: 'dm', dm: urlDm } : { kind: 'class' }) : pick
  const dmSel = shown.kind === 'dm' ? (listed.find((d) => d.channel_id === shown.dm.channel_id) ?? (shown.dm.last_message_id === '' ? shown.dm : null)) : null
  const dms = dmSel && !listed.some((d) => d.channel_id === dmSel.channel_id) ? [dmSel, ...listed] : listed
  const classShown = dmSel === null
  /** Phone: a thread is a step into the flow. */
  const openThread = (thread: string) => {
    remember()
    nav.go({ thread }, 'push')
  }
  const select = (next: { kind: 'class' } | { kind: 'dm'; dm: DmSummary }) => {
    setPick(next)
    // An old jump does not fire again in the other conversation.
    setFocus(null)
    if (phone) openThread(next.kind === 'class' ? 'class' : next.dm.member_id)
  }
  // A report's "Voir le message" and a pin: the class channel, older pages read until it is held.
  const [focus, setFocus] = useState<{ id: string; seq: number } | null>(null)
  const [focusMissing, setFocusMissing] = useState<'absent' | 'gave_up' | null>(null)
  const jump = (messageId: string) => {
    setFocusMissing(null)
    setPick({ kind: 'class' })
    setFocus((f) => ({ id: messageId, seq: (f?.seq ?? 0) + 1 }))
    // The thread of the class channel takes the screen (from the search, the reports or another thread).
    if (phone && !(mode === 'chat' && nav.thread === 'class')) openThread('class')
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
  // Phone, a reload or a link at a student's thread: the list gives the conversation. A DM never opened is made (idempotent) only where DMs may be
  // made (on, not read only, not an impersonation) and the member is in the class; anything else (a forged id, another class, DMs off) is the list.
  const resolving = useRef<string | null>(null)
  useEffect(() => {
    if (!wantMember) {
      resolving.current = null
      return
    }
    if (urlDm || resolving.current === wantMember) return
    if (!dmList.isSuccess && !dmList.isError) return
    const member = [...members.byAccount.values()].find((m) => m.id === wantMember)
    if (!dmsOn || dmList.isError || (!member && members.settled)) {
      resolving.current = wantMember
      nav.go({}, 'replace')
      return
    }
    if (!member) return
    resolving.current = wantMember
    openDm(qc, cls.id, wantMember).then(
      (ch) => setOpened({ channel_id: ch.id, member_id: wantMember, name: member.display_name, last_message_id: '', last_message_at: '' }),
      () => nav.go({}, 'replace'),
    )
  }, [wantMember, urlDm, dmsOn, dmList.isSuccess, dmList.isError, members.byAccount, members.settled, qc, cls.id, nav])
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
  const details = (channelId: string | null, dm: { name: string; memberId: string } | null, sheet = false): ReactNode => (
    <DiscussionDetails
      channelId={channelId}
      dm={dm ? { ...dm, online: online?.includes(dm.memberId) ?? false } : null}
      classTitle={cls.title}
      onlineIds={online}
      names={members.names}
      reports={channel ? { open: reportCount } : null}
      onExamine={() => {
        setDetailsOpen(false)
        enter('reports')
      }}
      onJump={(id) => {
        setDetailsOpen(false)
        setMode('chat')
        jump(id)
      }}
      classSwitch={switchState(classSwitch, chat.data?.class_enabled ?? false)}
      dmSwitch={switchState(dmSwitch, chat.data?.dm_enabled ?? false)}
      sheet={sheet}
      onSearch={
        sheet
          ? () => {
              setDetailsOpen(false)
              openSearch()
            }
          : undefined
      }
    />
  )
  const openDmOf = (dm: { channelId: string; memberId: string; name: string }) => {
    const existing = dmList.data?.dms.find((d) => d.channel_id === dm.channelId)
    select({ kind: 'dm', dm: existing ?? { channel_id: dm.channelId, member_id: dm.memberId, name: dm.name, last_message_id: '', last_message_at: '' } })
    setMode('chat')
  }
  const emojis = chat.data?.reaction_emojis ?? []
  // The open conversation: a student's DM, the class channel, or nothing while the channel was never made (one tree for the columns and the phone).
  const thread: ReactNode =
    dmSel && dmChannel && chat.data ? (
      <div data-testid="class-dm-open" className="flex min-h-0 flex-1 flex-col">
        <ChatConversation
          key={dmChannel.id}
          testId="class-dm-conversation"
          dm
          fill
          phone={phone}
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
            help: t(phone ? 'discussion.help.phone' : 'discussion.help.noFile', { who: t('discussion.who.dm', { name: dmSel.name }) }),
            draft: draft?.channelId === dmChannel.id ? draft : undefined,
          }}
          onChannelChanged={onChannelChanged}
        />
      </div>
    ) : channel && chat.data ? (
      <div data-testid="class-chat-conversation-wrap" className="flex min-h-0 flex-1 flex-col">
        <ChatConversation
          key={channel.id}
          testId="class-chat-conversation"
          fill
          phone={phone}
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
            placeholder: t(phone ? 'discussion.placeholder.classShort' : 'discussion.placeholder.class'),
            label: t('discussion.label.class'),
            help: memberCount !== undefined ? t(phone ? 'discussion.help.phone' : 'discussion.help.noFile', { who: t('discussion.who.class', { count: memberCount }) }) : undefined,
          }}
          focus={focus}
          onFocusDone={() => setFocus(null)}
          onFocusMissing={setFocusMissing}
          onChannelChanged={() => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })}
        />
      </div>
    ) : (
      <EmptyState testId="class-chat-never" icon="message" title={t('chat.neverOn')} />
    )
  const focusNote =
    focusMissing && classShown ? (
      <p data-testid="class-chat-focus-missing" role="status" className="bg-surface-muted px-4 py-2 text-sm text-fg-muted">
        {t(focusMissing === 'absent' ? 'chat.reports.missing' : 'chat.reports.notReached')}
      </p>
    ) : null
  const searchMode = (
    <Suspense fallback={<ModeFallback />}>
      <DiscussionSearchMode
        classId={cls.id}
        initialQuery={searchSeed}
        people={[...members.byAccount.values()].map((m) => ({ accountId: m.account_id, name: m.display_name }))}
        meId={meId}
        phone={phone}
        previewing={phone ? nav.preview === '1' : undefined}
        onPreview={phone ? (open) => (open ? nav.go({ chat: 'search', preview: '1' }, 'push') : nav.back({ chat: 'search' })) : undefined}
        onClose={leave}
        onOpenDm={openDmOf}
        onOpenClassMessage={(id) => {
          setMode('chat')
          jump(id)
        }}
        details={(pick) => details(pick?.channelId ?? null, pick?.kind === 'dm' && pick.memberId ? { name: pick.name ?? '', memberId: pick.memberId } : null)}
      />
    </Suspense>
  )
  const reportsMode = (
    <Suspense fallback={<ModeFallback />}>
      <DiscussionReportsMode
        classId={cls.id}
        readOnly={readOnly}
        link={phone ? null : reportsLink}
        phone={phone}
        reportId={nav.report ?? null}
        onReport={(id) => nav.go({ chat: 'reports', ...(id && { report: id }) }, 'replace')}
        onBack={leave}
        onJump={(id) => {
          setMode('chat')
          jump(id)
        }}
      />
    </Suspense>
  )
  const classMeta =
    memberCount === undefined
      ? null
      : presence.data?.online_count !== undefined
        ? { online: presence.data.online_count > 0, text: t('discussion.presence', { online: presence.data.online_count, count: memberCount }) }
        : { online: false, text: t('class.studentsCount', { count: memberCount }) }

  // ---- The phone's flow: one full-screen layer per screen.
  const phoneScreen = (): ReactNode => {
    if (mode === 'search') {
      return (
        <PhoneScreen testId="class-phone-search" label={t('discussion.search.title')}>
          {searchMode}
        </PhoneScreen>
      )
    }
    if (mode === 'reports') {
      return (
        <PhoneScreen testId="class-phone-reports" label={t('chat.reports.title')}>
          {reportsMode}
        </PhoneScreen>
      )
    }
    if (threadOpen) {
      const memberId = dmSel?.member_id ?? ''
      const loading = wantMember !== null && dmSel?.member_id !== wantMember
      return (
        <PhoneScreen testId="class-phone-thread" label={t('discussion.conversation', { name: dmSel ? dmSel.name : t('discussion.allClass') })}>
          <PhoneThread
            testId="class-phone-thread"
            back={() => {
              nav.back({})
              restore()
            }}
            leading={
              dmSel ? (
                <span data-testid="class-phone-thread-avatar-wrap" className="relative shrink-0">
                  <ChatAvatar testId="class-phone-thread-avatar" name={dmSel.name} toneKey={dmSel.member_id} size={40} />
                  {online?.includes(memberId) && <PresenceDot testId="class-phone-thread-online" online className="absolute -end-px -bottom-px size-2.75 border-2 border-surface bg-success" />}
                </span>
              ) : (
                <ClassTile testId="class-phone-thread-tile" />
              )
            }
            title={dmSel ? dmSel.name : t('discussion.allClass')}
            subtitle={
              dmSel || classMeta ? (
                <>
                  {!dmSel && classMeta?.online && <PresenceDot testId="class-phone-thread-presence-dot" online className="size-1.75 bg-success" />}
                  <span data-testid="class-phone-thread-sub">{dmSel ? (online?.includes(memberId) ? t('chat.presence.online') : t('discussion.dmWith')) : classMeta?.text}</span>
                </>
              ) : undefined
            }
            banner={
              <>
                {classShown && channel && !loading && <PinnedBanner testId="class-chat-pinned" channelId={channel.id} onJump={jump} />}
                {focusNote}
              </>
            }
            details={details(dmSel ? dmSel.channel_id : (channel?.id ?? null), dmSel ? { name: dmSel.name, memberId: dmSel.member_id } : null, true)}
            detailsOpen={detailsOpen}
            onDetails={setDetailsOpen}
          >
            {loading ? (
              <div data-testid="class-phone-thread-loading" className="p-4">
                <SkeletonText testId="class-phone-thread-loading-text" lines={4} />
              </div>
            ) : (
              thread
            )}
          </PhoneThread>
        </PhoneScreen>
      )
    }
    return (
      <PhoneScreen testId="class-phone-discussion" label={t('discussion.title')}>
        <MobileAppHeader
          testId="class-phone-discussion-header"
          title={t('discussion.title')}
          context={cls.title}
          headingLevel={2}
          back={onExit ? { label: t('discussion.phone.backToClass'), onNavigate: onExit } : undefined}
          actions={
            <>
              {/* The two switches live in the details sheet: reachable from the list too (a class whose discussion was never on has no thread to open). */}
              <IconButton testId="class-phone-discussion-settings" label={t('discussion.settings.title')} icon="settings" size="lg" tone="muted" onClick={() => setDetailsOpen(true)} />
              {dmsOn && <IconButton testId="class-discussion-new" label={t('discussion.newDm')} icon="pencil" size="lg" round className="bg-surface-muted" onClick={() => setNewDm(true)} />}
            </>
          }
        />
        {listNode(true)}
        <BottomSheet testId="class-phone-discussion-settings-sheet" open={detailsOpen} onClose={() => setDetailsOpen(false)} title={t('discussion.settings.title')} closeLabel={t('common.close')}>
          {details(channel?.id ?? null, null, true)}
        </BottomSheet>
      </PhoneScreen>
    )
  }
  const listNode = (isPhone: boolean): ReactNode =>
    chat.data && (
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
        onSearch={openSearch}
        phone={isPhone}
        classMeta={classMeta}
        onReports={channel && canModerate ? () => enter('reports') : null}
      />
    )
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
      ) : phone ? (
        <div data-testid="class-chat-phone" className="min-h-24">
          {phoneScreen()}
        </div>
      ) : (
        <div data-testid="class-chat" className="flex flex-wrap overflow-hidden rounded-4xl border border-border bg-surface">
          {mode === 'search' ? (
            searchMode
          ) : mode === 'reports' ? (
            reportsMode
          ) : (
            <>
              {listNode(false)}
              <section data-testid="class-discussion-thread" aria-label={t('discussion.conversation', { name: dmSel ? dmSel.name : t('discussion.allClass') })} className="flex min-w-0 flex-[999_1_440px] flex-col md:h-170">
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
                    <IconButton testId="class-dm-open-search" label={t('discussion.search.open')} icon="search" tone="muted" onClick={() => openSearch()} />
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
                    <IconButton testId="class-chat-search-open" label={t('discussion.search.open')} icon="search" tone="muted" onClick={() => openSearch()} />
                  </div>
                )}
                {classShown && channel && <PinnedBanner testId="class-chat-pinned" channelId={channel.id} onJump={jump} />}
                {focusNote}
                {thread}
              </section>
              {details(dmSel ? dmSel.channel_id : (channel?.id ?? null), dmSel ? { name: dmSel.name, memberId: dmSel.member_id } : null)}
            </>
          )}
        </div>
      )}
      <NewDmDialog
        phone={phone}
        open={newDm}
        onClose={() => setNewDm(false)}
        members={[...members.byAccount.values()]}
        busy={openDmWith.isPending}
        onPick={(m) => openDmWith.mutate({ memberId: m.id, name: m.display_name })}
      />
    </div>
  )
}

/** "Nouveau message privé": the class's active students, narrowed by name; a pick opens (or makes) the DM. A bottom sheet on the phone. */
function NewDmDialog({ open, onClose, members, busy, onPick, phone }: { open: boolean; onClose: () => void; members: Member[]; busy: boolean; onPick: (m: Member) => void; phone: boolean }) {
  const { t } = useI18n()
  const [q, setQ] = useState('')
  const shown = members.filter((m) => fold(m.display_name).includes(fold(q.trim()))).sort((a, b) => a.display_name.localeCompare(b.display_name))
  const close = () => {
    setQ('')
    onClose()
  }
  const body = (
    <div data-testid="class-discussion-new-dialog-body" className={phone ? 'flex flex-col gap-3 pb-2' : 'flex flex-col gap-3 p-5'}>
      <SearchField testId="class-discussion-new-search" label={t('discussion.newDm.search')} placeholder={t('discussion.newDm.search')} value={q} onChange={setQ} variant="bordered" />
      {shown.length === 0 ? (
        <p data-testid="class-discussion-new-empty" className="text-sm text-fg-muted">
          {t('discussion.newDm.empty')}
        </p>
      ) : (
        <ul data-testid="class-discussion-new-list" className={cn('flex flex-col overflow-y-auto', phone ? 'max-h-[50dvh]' : 'max-h-72')}>
          {shown.map((m) => (
            <li key={m.id} data-testid={`class-discussion-new-item-${m.id}`}>
              <button
                type="button"
                data-testid={`class-discussion-new-pick-${m.id}`}
                disabled={busy}
                onClick={() => onPick(m)}
                className="flex min-h-11 w-full items-center gap-3 rounded-lg px-2 py-2 text-start hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
              >
                <ChatAvatar testId={`class-discussion-new-avatar-${m.id}`} name={m.display_name} toneKey={m.id} size={34} />
                <bdi data-testid={`class-discussion-new-name-${m.id}`}>{m.display_name}</bdi>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
  return phone ? (
    <BottomSheet testId="class-discussion-new-dialog" open={open} onClose={close} busy={busy} title={t('discussion.newDm.title')} closeLabel={t('common.close')}>
      {body}
    </BottomSheet>
  ) : (
    <Modal testId="class-discussion-new-dialog" open={open} onClose={close} busy={busy} title={t('discussion.newDm.title')} closeLabel={t('common.close')}>
      {body}
    </Modal>
  )
}

/** The columns of the search or the reports review while their chunk loads. */
function ModeFallback() {
  return (
    <div data-testid="class-chat-mode-loading" className="min-h-96 flex-1 p-5 max-md:min-h-0 md:h-170">
      <SkeletonText testId="class-chat-mode-loading-text" lines={4} />
    </div>
  )
}
