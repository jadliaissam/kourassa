// The class's discussion on the student's class page (M8-T01b): a card
// (anchor #discussion) under the announcements, shown only while the class
// channel is on (chat.settings hides or shows it live). The conversation has
// a fixed height, so its messages loading never moves the cards below.
// Read only (no composer) on a read-only class and under impersonation.
// Unread, presence (M8-T05b): each card's unread badge and whether the
// professor is online (the class channel's card, else the DM's).
// Spec: docs/specs/chat.md.
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { changesChannel, chatErrorText, chatNotice, myClassChatKey, openDm, type ClassChat } from '../app/chat-api'
import { ProfessorPresence, UnreadBadge } from '../app/ChatLive'
import { PinnedBanner } from '../app/ChatPinned'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { ChatConversation } from './ChatConversation'

/** The page reads the channel list with the rest of its content and hands it here. */
export function ChatCard({ classId, data: chat }: { classId: string; data: UseQueryResult<ClassChat> }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const [focus, setFocus] = useState<{ id: string; seq: number } | null>(null)
  const channel = chat.data?.channels.find((c) => c.kind === 'class' && c.enabled)
  if (!chat.data || !channel) return null
  const notice = chatNotice(chat.data, channel, impersonating)
  return (
    <section
      id="discussion"
      data-testid="student-chat"
      aria-labelledby="student-chat-title"
      className="mb-4 scroll-mt-20 rounded-2xl border border-border bg-surface shadow-sm"
    >
      <div data-testid="student-chat-head" className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 border-b border-border px-4 py-3">
        <h2 id="student-chat-title" data-testid="student-chat-title" className="flex items-center gap-2 font-semibold">
          {t('chat.title')}
          <UnreadBadge testId="student-chat-unread" count={channel.unread ?? 0} />
        </h2>
        <ProfessorPresence testId="student-chat-presence" classId={classId} />
      </div>
      {/* The owner's pins, read only (UX3-T05); a click brings the message into view. */}
      <PinnedBanner testId="student-chat-pinned" channelId={channel.id} onJump={(id) => setFocus((f) => ({ id, seq: (f?.seq ?? 0) + 1 }))} />
      <div data-testid="student-chat-body" className="p-4">
        <ChatConversation
          key={channel.id}
          testId="student-chat-conversation"
          focus={focus}
          onFocusDone={() => setFocus(null)}
          emojis={chat.data.reaction_emojis ?? []}
          channelId={channel.id}
          canSend={channel.can_send}
          upload={chat.data.upload ?? null}
          notice={notice && t(notice)}
          // "Signaler" (M8-T04b): a classmate's or the professor's live message; muted or not, never read only or under impersonation.
          canReport={chat.data.read_only === '' && !impersonating}
          // Her own delete stays while muted (the server allows it): on, not read only, not an impersonation.
          canDeleteOwn={channel.enabled && chat.data.read_only === '' && !impersonating}
          onChannelChanged={() => void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })}
        />
      </div>
    </section>
  )
}

/**
 * "Écrire à l'enseignant" (M8-T02b): the student's private conversation with
 * the class's professor, under the class's discussion, while the DMs are on
 * (chat.settings hides or shows it live). The DM is made on the first open
 * (`POST …/chat/dms`, no body); once made it comes in the class's list
 * (`kind: "dm"`). Collapsed until asked, so the page keeps its layout. A
 * read-only class or an impersonation reads an existing DM and opens none.
 */
export function DmCard({ classId, data: chat }: { classId: string; data: UseQueryResult<ClassChat> }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const [open, setOpen] = useState(false)
  const opening = useMutation({
    mutationFn: () => openDm(qc, classId),
    onSuccess: () => setOpen(true),
    onError: (err) => {
      if (changesChannel(err)) void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })
    },
  })
  if (!chat.data?.dm_enabled) return null
  // The list's (fresh after a switch) or, until the list is read again, the open's answer.
  const channel = chat.data.channels.find((c) => c.kind === 'dm') ?? (opening.data?.kind === 'dm' ? opening.data : undefined)
  if (!channel && (chat.data.read_only !== '' || impersonating)) return null
  const notice = channel ? chatNotice(chat.data, channel, impersonating) : null
  const classShown = chat.data.channels.some((c) => c.kind === 'class' && c.enabled)
  return (
    <section
      id="private"
      data-testid="student-dm"
      aria-labelledby="student-dm-title"
      className="mb-4 scroll-mt-20 rounded-2xl border border-border bg-surface shadow-sm"
    >
      <div data-testid="student-dm-head" className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
        <div data-testid="student-dm-heading" className="min-w-0">
          <h2 id="student-dm-title" data-testid="student-dm-title" className="flex items-center gap-2 font-semibold">
            {t('chat.dm.studentTitle')}
            <UnreadBadge testId="student-dm-unread" count={channel?.unread ?? 0} />
          </h2>
          <p data-testid="student-dm-hint" className="text-sm text-fg-muted">
            {t('chat.dm.studentHint')}
          </p>
          {/* The professor's presence once, on the class channel's card while it shows. */}
          {!classShown && <ProfessorPresence testId="student-dm-presence" classId={classId} />}
        </div>
        {open ? (
          <Button testId="student-dm-hide" variant="ghost" size="sm" onClick={() => setOpen(false)}>
            {t('chat.dm.hide')}
          </Button>
        ) : (
          <Button
            testId="student-dm-open"
            size="sm"
            loading={opening.isPending}
            onClick={() => (channel ? setOpen(true) : opening.mutate())}
          >
            {t('chat.dm.writeTeacher')}
          </Button>
        )}
      </div>
      {opening.isError && (
        <div data-testid="student-dm-error-row" className="px-4 pt-3">
          <FormError testId="student-dm-error" message={chatErrorText(t, opening.error)} />
        </div>
      )}
      {open && channel && (
        <div data-testid="student-dm-body" className="p-4">
          <ChatConversation
            key={channel.id}
            testId="student-dm-conversation"
            dm
            channelId={channel.id}
            canSend={channel.can_send}
            upload={chat.data?.upload ?? null}
            notice={notice && t(notice)}
            label={t('chat.dm.studentTitle')}
            emojis={chat.data?.reaction_emojis ?? []}
            onChannelChanged={() => void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })}
          />
        </div>
      )}
    </section>
  )
}
