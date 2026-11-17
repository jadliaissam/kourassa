// The class's "Discussion" tab for the professor (M8-T01b): the class
// channel's switch (off by default; turning it on the first time makes the
// channel) and, once the channel exists, its conversation. Off: the history
// stays readable with a notice, nothing is sent. Read only on an archived
// class and under impersonation (the server refuses both too).
// Spec: docs/specs/chat.md.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { chatNotice, classChatKey, classChatQuery, setClassChat } from '../app/chat-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import type { SchoolClass } from '../workspace/classes-api'
import { ChatConversation } from './ChatConversation'

export function DiscussionTab({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const chat = useQuery(classChatQuery(cls.id))
  // Every read-only reason: an archived class or org, an inactive owner, an impersonation.
  const readOnly = impersonating || cls.archived_at !== null || (chat.data?.read_only ?? '') !== ''
  // The switch shows the change at once; the answer (or a refusal's refetch) settles it.
  const [wanted, setWanted] = useState<boolean | null>(null)
  const toggle = useMutation({
    mutationFn: (on: boolean) => setClassChat(qc, cls.id, on),
    onSettled: () => setWanted(null),
    onSuccess: (c) => toast.push({ kind: 'success', message: t(c.class_enabled ? 'chat.enabled' : 'chat.disabled') }),
    onError: () => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) }),
  })
  const channel = chat.data?.channels.find((c) => c.kind === 'class')
  const notice = chat.data && channel ? chatNotice(chat.data, channel, impersonating) : null
  return (
    <section data-testid="class-chat" aria-labelledby="class-chat-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="class-chat-heading">
        <h2 data-testid="class-chat-title" id="class-chat-title" className="text-base font-semibold">
          {t('chat.title')}
        </h2>
        <p data-testid="class-chat-hint" className="text-sm text-fg-muted">
          {t('chat.hint')}
        </p>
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
              if (readOnly) return
              setWanted(e.target.checked)
              toggle.mutate(e.target.checked)
            }}
          />
          {toggle.isError && <FormError testId="class-chat-switch-error" message={t(errorMessageKey(toggle.error, { class_read_only: 'class.error.readOnly' }))} />}
          {channel ? (
            <ChatConversation
              key={channel.id}
              testId="class-chat-conversation"
              channelId={channel.id}
              canSend={channel.can_send}
              notice={notice && t(notice)}
              onChannelChanged={() => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })}
            />
          ) : (
            <EmptyState testId="class-chat-never" icon="message" title={t('chat.neverOn')} />
          )}
        </>
      )}
    </section>
  )
}
