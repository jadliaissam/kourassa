// The class's discussion on the student's class page (M8-T01b): a card
// (anchor #discussion) under the announcements, shown only while the class
// channel is on (chat.settings hides or shows it live). The conversation has
// a fixed height, so its messages loading never moves the cards below.
// Read only (no composer) on a read-only class and under impersonation.
// Spec: docs/specs/chat.md.
import { useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { chatNotice, myClassChatKey, type ClassChat } from '../app/chat-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { ChatConversation } from './ChatConversation'

/** The page reads the channel list with the rest of its content and hands it here. */
export function ChatCard({ classId, data: chat }: { classId: string; data: UseQueryResult<ClassChat> }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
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
      <h2 id="student-chat-title" data-testid="student-chat-title" className="border-b border-border px-4 py-3 font-semibold">
        {t('chat.title')}
      </h2>
      <div data-testid="student-chat-body" className="p-4">
        <ChatConversation
          key={channel.id}
          testId="student-chat-conversation"
          channelId={channel.id}
          canSend={channel.can_send}
          notice={notice && t(notice)}
          onChannelChanged={() => void qc.invalidateQueries({ queryKey: myClassChatKey(classId) })}
        />
      </div>
    </section>
  )
}
