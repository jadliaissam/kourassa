// The class's "Discussion" tab for the professor (M8-T01b): the class
// channel's switch (off by default; turning it on the first time makes the
// channel) and, once the channel exists, its conversation. Off: the history
// stays readable with a notice, nothing is sent. Read only on an archived
// class and under impersonation (the server refuses both too).
// Below it, the private messages (M8-T02b): the DMs' switch, the list of
// the students who have a message in their DM (newest first, "Plus" for
// older ones), and the selected one's conversation.
// Spec: docs/specs/chat.md.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import {
  chatNotice,
  classChatKey,
  classChatQuery,
  dmListKey,
  dmListQuery,
  loadOlderDms,
  setChatSettings,
  type ChatChannel,
  type ClassChat,
  type DmSummary,
} from '../app/chat-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import type { SchoolClass } from '../workspace/classes-api'
import { ChatAvatar, ChatConversation } from './ChatConversation'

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

export function DiscussionTab({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const chat = useQuery(classChatQuery(cls.id))
  // Every read-only reason: an archived class or org, an inactive owner, an impersonation.
  const readOnly = impersonating || cls.archived_at !== null || (chat.data?.read_only ?? '') !== ''
  const { wanted, toggle, change } = useChatSwitch(cls.id, 'class_enabled')
  const channel = chat.data?.channels.find((c) => c.kind === 'class')
  const notice = chat.data && channel ? chatNotice(chat.data, channel, impersonating) : null
  return (
    <div data-testid="class-discussion" className="flex flex-col gap-6">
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
                if (!readOnly) change(e.target.checked)
              }}
            />
            {toggle.isError && <FormError testId="class-chat-switch-error" message={t(errorMessageKey(toggle.error, { class_read_only: 'class.error.readOnly' }))} />}
            {channel ? (
              <ChatConversation
                key={channel.id}
                testId="class-chat-conversation"
                channelId={channel.id}
                canSend={channel.can_send}
                upload={chat.data.upload ?? null}
                notice={notice && t(notice)}
                onChannelChanged={() => void qc.invalidateQueries({ queryKey: classChatKey(cls.id) })}
              />
            ) : (
              <EmptyState testId="class-chat-never" icon="message" title={t('chat.neverOn')} />
            )}
          </>
        )}
      </section>
      {chat.data && <DmSection cls={cls} chat={chat.data} readOnly={readOnly} impersonating={impersonating} />}
    </div>
  )
}

/**
 * The private messages: the switch, the list (read whatever the switch, the
 * first page again on each DM event: app/chat-api.ts) and the selected
 * conversation. The owner writes while on and not read only; off, the list
 * and the conversations stay readable with a notice.
 */
function DmSection({ cls, chat, readOnly, impersonating }: { cls: SchoolClass; chat: ClassChat; readOnly: boolean; impersonating: boolean }) {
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
                <DmRow key={d.channel_id} d={d} active={selected?.channel_id === d.channel_id} onSelect={() => setPicked(d)} />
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
                channelId={channel.id}
                canSend={channel.can_send}
                upload={chat.upload ?? null}
                notice={notice && t(notice)}
                label={t('chat.dm.with', { name: selected.name })}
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

/** A student's DM in the list: initials (no photo), the name, the last message's time in the org's zone. */
function DmRow({ d, active, onSelect }: { d: DmSummary; active: boolean; onSelect: () => void }) {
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
        <ChatAvatar testId={`${testId}-avatar`} name={d.name} />
        <span data-testid={`${testId}-text`} className="flex min-w-0 flex-col">
          <span data-testid={`${testId}-name`} dir="auto" className="truncate text-sm font-medium">
            {d.name}
          </span>
          <time data-testid={`${testId}-time`} dateTime={d.last_message_at} className="text-xs text-fg-muted">
            {fmt.dateTime(d.last_message_at)}
          </time>
        </span>
      </button>
    </li>
  )
}
