// One chat channel's conversation (M8-T01b), shared by the professor's
// "Discussion" tab and the student's card: the messages oldest at the top and
// newest at the bottom, older pages on scroll-up (keyset `before`), day
// separators and times in the org's zone (ROADMAP 2.9 rule 13), sender name
// and initials (no photos), the professor marked, one's own messages on the
// end side, tombstones, links as plain anchors (text only, no HTML, no
// preview), the composer (Enter sends, Shift+Enter a new line, 2,000
// characters), the optimistic send with pending and failed states and a retry
// that keeps the client_id, and the own delete after a confirmation.
// Attachments (M8-T03b): the composer's attach button (checked in the
// browser first), the local preview while uploading (progress, cancel),
// images inline in a fixed box (lazy, no layout shift), others as a chip.
// Moderation (M8-T04b): the owner's actions on another's message (delete
// after a confirmation, mute or unmute its author in the class channel),
// the student's "Signaler" (an optional reason, 300 characters), and the
// jump to a reported message (older pages read until it is held).
// Unread, typing (M8-T05b): the read mark while the newest message is in
// view and the tab visible (never under impersonation), the composer's
// typing frames and the "… est en train d'écrire" line.
// Data and live updates: app/chat-api.ts. Spec: docs/specs/chat.md.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ChangeEvent, type FormEvent, type KeyboardEvent, type UIEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { fileUrl } from '../api/files'
import {
  CHAT_BODY_MAX,
  acceptOf,
  canRetry,
  cancelChatUpload,
  changesChannel,
  checkChatFile,
  chatErrorText,
  chatMessagesQuery,
  deleteChatMessage,
  setAnswered,
  setPinned,
  toggleReaction,
  discardPending,
  isImageName,
  isInlineImage,
  loadOlder,
  loadUntil,
  newClientId,
  normalizeBody,
  REPORT_REASON_MAX,
  reasonLength,
  reportChatMessage,
  sendChatMessage,
  sendTyping,
  splitLinks,
  type ChatFile,
  type ChatReplyTo,
  type ChatMessage,
  type ChatSender,
  type ChatUpload,
  type FileRefusal,
  type PendingMessage,
  type ReportKind,
} from '../app/chat-api'
import { EmojiPicker } from '../app/ChatEmoji'
import { COMPOSER_EMOJIS } from '../app/chat-emoji-set'
import { TypingLine } from '../app/ChatLive'
import { useDocumentVisible, useOnScreen, useReadMark } from '../app/chat-hooks'
import { meQuery } from '../auth/session'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { useSocket } from '../realtime/socket-context'
import { REPORT_KINDS } from '../app/chat-reports-api'
import { Avatar, type AvatarSize } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Menu, MenuItem } from '../ui/Menu'
import { Modal } from '../ui/Modal'
import { RadioCardGroup } from '../ui/RadioCard'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { wallClock } from '../workspace/attendance-api'

const kebab = (k: string) => k.replaceAll('_', '-')

/** Characters as the server counts them (code points, after its normalization). */
const lengthOf = (body: string) => [...normalizeBody(body)].length

interface Props {
  testId: string
  channelId: string
  canSend: boolean
  /** What may be attached in the class's org (the chat list's `upload`); null: no attach button. */
  upload?: ChatUpload | null
  /** Why nothing can be sent (read only, off, impersonation); shown in place of the composer. */
  notice: string | null
  /** A refusal said the channel's state changed (switched off, archived): its list is read again. */
  onChannelChanged: () => void
  /** The log's accessible name (default: "Discussion"; a DM names its student). */
  label?: string
  /** The class's owner may delete any message here (M8-T04b): not read only, not an impersonation. */
  canModerate?: boolean
  /** The owner's mute of a message's author (the class channel only, M8-T04b). */
  mute?: AuthorMute
  /** A student may report others' live messages here (the class channel, M8-T04b). */
  canReport?: boolean
  /** A message to bring into view and highlight (a report's "Voir le message"); `seq` repeats a jump. */
  focus?: { id: string; seq: number } | null
  /** The focused message is not in the channel ('absent'), or was not reached: too old, or a read failed ('gave_up'). */
  onFocusMissing?: (why: 'absent' | 'gave_up') => void
  /** One's own messages may be deleted (default: canSend); a muted student still deletes hers (M8-T04b). */
  canDeleteOwn?: boolean
  /** A DM (M8-T05b): its typing line is a polite live region (the class channel's is not, too noisy). */
  dm?: boolean
  /** The professor's screen (UX3-T05): the thread fills its column instead of a fixed-height box. */
  fill?: boolean
  /** The phone thread (UX3-T07, MobileChat): a tap on a message shows its actions under it, the composer keeps the safe area. */
  phone?: boolean
  /** The emoji a message may be reacted to with (the class's `reaction_emojis`); none: no reaction button. */
  emojis?: string[]
  /** May react and reply (default: canSend; a muted or read-only reader may not). */
  canReact?: boolean
  /** The owner pins and marks answers (class channel, not read only). */
  canPin?: boolean
  /** A new pin or answer needs the class switch on (the server refuses otherwise); removing one never does. Default: true. */
  canPinNew?: boolean
  /** "Répondre en privé" (the owner, class channel): opens the sender's DM with the message quoted. */
  onReplyPrivate?: (m: ChatMessage) => void
  /** Whether the button is offered for a message (its sender is still an active member). */
  canReplyPrivate?: (m: ChatMessage) => boolean
  /** The jump to `focus` ended (found or not): the page clears it so a remount does not jump again. */
  onFocusDone?: () => void
  /** The composer's texts and a text to put in it (a quote for a private reply; `seq` repeats it). */
  composer?: { placeholder?: string; label?: string; help?: string; draft?: { text: string; seq: number } }
}

/** The owner's mute of a message's author: null when the author cannot be muted (not an active student). */
export interface AuthorMute {
  stateOf: (sender: ChatSender) => { muted: boolean } | null
  set: (sender: ChatSender, muted: boolean) => Promise<void>
}

/**
 * The frame (list box and composer) is drawn at once with its final size;
 * the rows wait for the org's zone and the first page inside it, so nothing
 * below moves when they come.
 */
export function ChatConversation(props: Props) {
  return <Conversation {...props} tz={useTimeZone()} />
}

type Row = { kind: 'day'; key: string; at: string } | { kind: 'message'; key: string; m: ChatMessage } | { kind: 'pending'; key: string; p: PendingMessage }

function Conversation({
  testId,
  channelId,
  canSend,
  upload = null,
  notice,
  onChannelChanged,
  label,
  canModerate = false,
  mute,
  canReport = false,
  focus = null,
  onFocusMissing,
  canDeleteOwn = canSend,
  dm = false,
  fill = false,
  phone = false,
  emojis = [],
  canReact = canSend,
  canPin = false,
  canPinNew = true,
  onReplyPrivate,
  canReplyPrivate,
  onFocusDone,
  composer: composerText,
  tz,
}: Props & { tz: string | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const socket = useSocket()
  const toast = useToast()
  const log = useQuery(chatMessagesQuery(qc, channelId))
  const [deleting, setDeleting] = useState<ChatMessage | null>(null)
  const [reporting, setReporting] = useState<ChatMessage | null>(null)
  const [highlighted, setHighlighted] = useState<string | null>(null)
  // Phone: the message whose actions are shown (a tap on its bubble toggles them).
  const [tapped, setTapped] = useState<string | null>(null)
  const [replyTo, setReplyTo] = useState<ChatMessage | null>(null)
  const listRef = useRef<HTMLDivElement>(null)

  // Rows: the day separators (the org's calendar day), the stored messages, then those pending.
  const rows: Row[] = []
  let day = ''
  const dayOf = (at: string) => {
    const d = wallClock(at, tz!).slice(0, 10)
    if (d !== day) {
      day = d
      rows.push({ kind: 'day', key: `day-${d}`, at })
    }
  }
  const ready = log.isSuccess && tz !== null
  const messages = ready ? log.data.messages : []
  // Hidden: a listed message of one's own stands for it until its ack.
  const pending = ready ? log.data.pending.filter((p) => !p.shadowedBy) : []
  for (const m of messages) {
    dayOf(m.created_at)
    rows.push({ kind: 'message', key: m.id, m })
  }
  // Pending ones go after the last stored one, on its day if the clock says earlier.
  const lastAt = messages.at(-1)?.created_at ?? ''
  for (const p of pending) {
    dayOf(lastAt > p.at ? lastAt : p.at)
    rows.push({ kind: 'pending', key: `p-${p.client_id}`, p })
  }
  // What "new" means for following and for the button: the last stored
  // message and how many are pending (a failed one at the end freezes neither).
  const lastStored = messages.at(-1)
  const lastKey = `${lastStored?.id ?? ''}:${pending.length}`
  const lastMine = lastStored?.mine ?? false
  const firstId = messages[0]?.id ?? ''

  // Scrolling: at the bottom it follows new messages; scrolled up, a
  // "new messages" button appears instead. Older pages keep the reader's place.
  const atBottomRef = useRef(true)
  const [atBottom, setAtBottom] = useState(true)
  const [seenKey, setSeenKey] = useState('')
  const restoreRef = useRef<{ height: number; top: number } | null>(null)
  // Scrolling to the top asks once; it is armed again once the reader scrolls away (or presses the button).
  const olderArmedRef = useRef(true)
  const older = useMutation({
    mutationFn: () => loadOlder(qc, channelId),
  })
  const askOlder = () => {
    const el = listRef.current
    if (!el || older.isPending || !log.data?.more) return
    restoreRef.current = { height: el.scrollHeight, top: el.scrollTop }
    older.mutate()
  }
  const toBottom = () => {
    const el = listRef.current
    if (el) el.scrollTop = el.scrollHeight
  }
  useLayoutEffect(() => {
    const el = listRef.current
    const r = restoreRef.current
    if (el && r) {
      el.scrollTop = r.top + (el.scrollHeight - r.height)
      restoreRef.current = null
    }
  }, [firstId])
  useLayoutEffect(() => {
    if (atBottomRef.current || lastMine) toBottom()
  }, [lastKey, lastMine])
  const onScroll = (e: UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget
    const bottom = el.scrollHeight - el.scrollTop - el.clientHeight < 48
    if (bottom || atBottomRef.current) setSeenKey(lastKey)
    atBottomRef.current = bottom
    setAtBottom(bottom)
    if (el.scrollTop >= 40) olderArmedRef.current = true
    else if (olderArmedRef.current) {
      olderArmedRef.current = false
      askOlder()
    }
  }
  const unseen = !atBottom && lastKey !== ':0' && lastKey !== seenKey

  // Phone: the virtual keyboard shrinks the visible screen; a reader at the bottom stays at the bottom, above the composer.
  useEffect(() => {
    const vv = phone ? window.visualViewport : null
    if (!vv) return
    const keep = () => {
      const el = listRef.current
      if (el && atBottomRef.current) el.scrollTop = el.scrollHeight
    }
    vv.addEventListener('resize', keep)
    return () => vv.removeEventListener('resize', keep)
  }, [phone])

  // The read mark (M8-T05b): the newest stored message in view (the list at
  // its bottom and on screen), the page visible; never under impersonation.
  const visible = useDocumentVisible()
  const onScreen = useOnScreen(listRef)
  useReadMark(channelId, lastStored, ready && visible && onScreen && atBottom)
  // Typing frames from a composer that may send (canSend: on, not read only, not muted here, not an impersonation).
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const onTyping = canSend && !impersonating ? () => sendTyping(socket, channelId) : undefined

  // The jump to a message (a report's "Voir le message"): older pages are
  // read until it is held, then it is scrolled to, focused and highlighted.
  const logReady = log.isSuccess
  const onMissingRef = useRef(onFocusMissing)
  const onDoneRef = useRef(onFocusDone)
  useEffect(() => {
    onMissingRef.current = onFocusMissing
    onDoneRef.current = onFocusDone
  })
  useEffect(() => {
    if (!focus || !logReady || tz === null) return
    // Cancelled when another jump starts or the conversation leaves (checked between pages).
    const ctrl = new AbortController()
    void loadUntil(qc, channelId, focus.id, { signal: ctrl.signal }).then((found) => {
      if (ctrl.signal.aborted) return
      if (found !== 'found') {
        setHighlighted(null)
        onMissingRef.current?.(found)
        onDoneRef.current?.()
        return
      }
      setHighlighted(focus.id)
      // After the rows are drawn.
      requestAnimationFrame(() => {
        const el = listRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(focus.id)}"]`)
        if (!el) return
        el.scrollIntoView?.({ block: 'center' })
        el.focus({ preventScroll: true })
        onDoneRef.current?.()
      })
    })
    return () => ctrl.abort()
  }, [focus, logReady, tz, qc, channelId])

  // A quoted message's click: scrolled to when held, else older pages are read until it is.
  const goTo = (id: string) => {
    const show = () => {
      const el = listRef.current?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(id)}"]`)
      if (!el) return false
      setHighlighted(id)
      el.scrollIntoView?.({ block: 'center' })
      return true
    }
    if (show()) return
    void loadUntil(qc, channelId, id).then((found) => {
      if (found === 'found') requestAnimationFrame(show)
      else toast.push({ kind: 'error', message: t('chat.reports.missing') })
    })
  }
  const fail = (err: unknown) => {
    toast.push({ kind: 'error', message: chatErrorText(t, err) })
    if (changesChannel(err)) onChannelChanged()
  }
  const react = useMutation({ mutationFn: (v: { m: ChatMessage; emoji: string }) => toggleReaction(qc, channelId, v.m.id, v.emoji), onError: fail })
  const pin = useMutation({ mutationFn: (v: { m: ChatMessage; on: boolean }) => setPinned(qc, channelId, v.m.id, v.on), onError: fail })
  const answer = useMutation({ mutationFn: (v: { m: ChatMessage; on: boolean }) => setAnswered(qc, channelId, v.m, v.on), onError: fail })

  const remove = useMutation({
    mutationFn: (m: ChatMessage) => deleteChatMessage(qc, channelId, m.id),
    onSuccess: () => {
      remove.reset()
      setDeleting(null)
    },
    onError: (err) => {
      if (changesChannel(err)) onChannelChanged()
    },
  })
  const closeDelete = () => {
    remove.reset()
    setDeleting(null)
  }
  // A send (or a retry, with the same client_id) brings the end into view.
  const send = async (clientId: string, body: string, file?: File, reply?: ChatReplyTo | null) => {
    atBottomRef.current = true
    const err = await sendChatMessage(socket, qc, channelId, clientId, body, file, reply)
    if (changesChannel(err)) onChannelChanged()
  }

  return (
    <div data-testid={testId} className={cn('flex min-h-0 flex-col', fill ? 'min-w-0 flex-1 gap-0' : 'gap-3')}>
      <div data-testid={`${testId}-frame`} className={cn('relative', fill && 'min-h-0 flex-1')}>
        <div
          ref={listRef}
          data-testid={`${testId}-list`}
          role="log"
          aria-live="polite"
          aria-label={label ?? t('chat.title')}
          tabIndex={0}
          onScroll={onScroll}
          className={cn(
            'overflow-y-auto overscroll-contain focus-visible:shadow-glow focus-visible:outline-hidden',
            fill ? (phone ? 'h-full px-3.5 py-3' : 'h-full px-5 py-4.5') : 'h-[min(60dvh,32rem)] rounded-xl border border-border bg-canvas px-3 py-3',
          )}
        >
          {log.isError ? (
            <FormError testId={`${testId}-error`} message={chatErrorText(t, log.error)} />
          ) : tz === null ? (
            // Waiting for the org's zone (or its failure, with a retry).
            <WithTimeZone testId={testId}>{() => null}</WithTimeZone>
          ) : !ready ? (
            <SkeletonText testId={`${testId}-loading`} lines={4} />
          ) : (
            <>
              {log.data!.more && (
                <div data-testid={`${testId}-older-row`} className="flex justify-center pb-2">
                  <Button testId={`${testId}-older`} variant="ghost" size="sm" loading={older.isPending} onClick={askOlder}>
                    {t('chat.older')}
                  </Button>
                </div>
              )}
              {older.isError && <FormError testId={`${testId}-older-error`} message={chatErrorText(t, older.error)} />}
              {rows.length === 0 ? (
                <p data-testid={`${testId}-empty`} className="flex h-full items-center justify-center text-sm text-fg-muted">
                  {t('chat.empty')}
                </p>
              ) : (
                <ol data-testid={`${testId}-messages`} className="flex flex-col gap-3.5">
                  {rows.map((r) =>
                    r.kind === 'day' ? (
                      // A list item (not role="separator": an <ol> holds list items only, M8-T06b Lighthouse); the date is its text.
                      <li key={r.key} data-testid={`${testId}-${r.key}`} className="flex items-center gap-3 py-1 text-xs text-fg-muted">
                        <span data-testid={`${testId}-${r.key}-rule-start`} aria-hidden="true" className="h-px flex-1 bg-border" />
                        <time data-testid={`${testId}-${r.key}-label`} dateTime={wallClock(r.at, tz).slice(0, 10)}>
                          {fmt.date(r.at, 'long')}
                        </time>
                        <span data-testid={`${testId}-${r.key}-rule-end`} aria-hidden="true" className="h-px flex-1 bg-border" />
                      </li>
                    ) : r.kind === 'message' ? (
                      <MessageRow
                        key={r.key}
                        testId={`${testId}-m-${r.m.id}`}
                        m={r.m}
                        canDelete={canDeleteOwn || canModerate}
                        canModerate={canModerate}
                        mute={mute}
                        canReport={canReport}
                        highlighted={highlighted === r.m.id}
                        phone={phone}
                        tapped={tapped === r.m.id}
                        onTap={() => setTapped((cur) => (cur === r.m.id ? null : r.m.id))}
                        emojis={emojis}
                        canReact={canReact}
                        canReply={canSend}
                        canPin={canPin && !dm}
                        canPinNew={canPinNew}
                        onDelete={() => setDeleting(r.m)}
                        onReport={() => setReporting(r.m)}
                        onReact={(emoji) => react.mutate({ m: r.m, emoji })}
                        onReply={() => setReplyTo(r.m)}
                        onReplyPrivate={onReplyPrivate && !r.m.mine && r.m.sender?.role === 'student' && (canReplyPrivate?.(r.m) ?? true) ? () => onReplyPrivate(r.m) : undefined}
                        onPin={(on) => pin.mutate({ m: r.m, on })}
                        onAnswer={(on) => answer.mutate({ m: r.m, on })}
                        onGoTo={goTo}
                      />
                    ) : (
                      <PendingRow
                        key={r.key}
                        testId={`${testId}-p-${r.p.client_id}`}
                        p={r.p}
                        phone={phone}
                        canSend={canSend}
                        onRetry={() => void send(r.p.client_id, r.p.body)}
                        onRetryPlain={() => void send(r.p.client_id, r.p.body, undefined, null)}
                        onDiscard={() => discardPending(qc, channelId, r.p.client_id)}
                        onCancel={() => cancelChatUpload(qc, channelId, r.p.client_id)}
                      />
                    ),
                  )}
                </ol>
              )}
            </>
          )}
        </div>
        {unseen && (
          <div data-testid={`${testId}-new-row`} className="pointer-events-none absolute inset-x-0 bottom-3 flex justify-center">
            <Button testId={`${testId}-new`} size="sm" className="pointer-events-auto shadow-raised" onClick={toBottom}>
              <Icon testId={`${testId}-new-icon`} name="chevronDown" className="size-4" />
              {t('chat.newMessages')}
            </Button>
          </div>
        )}
      </div>
      <TypingLine testId={`${testId}-typing`} channelId={channelId} live={dm} className={fill ? (phone ? 'px-3.5' : 'px-5') : undefined} />
      {canSend ? (
        // Drawn while the rows load (disabled), so its place is kept.
        <Composer
          testId={`${testId}-composer`}
          disabled={!ready}
          upload={upload}
          reply={replyTo}
          onCancelReply={() => setReplyTo(null)}
          text={composerText}
          fill={fill}
          phone={phone}
          onSend={(body, file) => {
            const q = replyTo && { id: replyTo.id, author: replyTo.sender?.name ?? null, excerpt: excerptOf(replyTo), deleted: false }
            setReplyTo(null)
            void send(newClientId(), body, file, q ?? undefined)
          }}
          onTyping={onTyping}
        />
      ) : (
        notice && (
          <p data-testid={`${testId}-notice`} role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
            {notice}
          </p>
        )
      )}
      <Modal
        testId={`${testId}-delete`}
        open={deleting !== null}
        onClose={closeDelete}
        busy={remove.isPending}
        title={deleting && !deleting.mine ? t('chat.deleteOtherTitle') : t('chat.deleteTitle')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId={`${testId}-delete-cancel`} variant="ghost" disabled={remove.isPending} onClick={closeDelete}>
              {t('common.cancel')}
            </Button>
            <Button testId={`${testId}-delete-confirm`} variant="danger" loading={remove.isPending} onClick={() => deleting && remove.mutate(deleting)}>
              {t('common.delete')}
            </Button>
          </>
        }
      >
        {deleting && (
          <div data-testid={`${testId}-delete-content`} className="flex flex-col gap-3 p-5">
            <p data-testid={`${testId}-delete-quote`} dir="auto" className="line-clamp-3 rounded-lg bg-surface-muted px-3 py-2 text-sm whitespace-pre-wrap">
              {deleting.body || deleting.file?.name}
            </p>
            <p data-testid={`${testId}-delete-text`} className="text-sm text-fg-muted">
              {deleting.mine ? t('chat.deleteBody') : t('chat.deleteOtherBody', { name: deleting.sender?.name ?? t('chat.accountDeleted') })}
            </p>
            {remove.isError && <FormError testId={`${testId}-delete-error`} message={chatErrorText(t, remove.error)} />}
          </div>
        )}
      </Modal>
      <ReportModal
        testId={`${testId}-report`}
        message={reporting}
        onClose={() => setReporting(null)}
        onDone={() => {
          setReporting(null)
          toast.push({ kind: 'success', message: t('chat.report.sent') })
        }}
        onChannelChanged={onChannelChanged}
      />
    </div>
  )
}

/**
 * "Signaler" (M8-T04b): an optional reason of 300 characters at most
 * (counted as the server counts), then the report. A second report of the
 * same message is told plainly (409 already_reported).
 */
function ReportModal({
  testId,
  message,
  onClose,
  onDone,
  onChannelChanged,
}: {
  testId: string
  message: ChatMessage | null
  onClose: () => void
  onDone: () => void
  onChannelChanged: () => void
}) {
  const { t } = useI18n()
  const phone = useIsPhone()
  const [reason, setReason] = useState('')
  // The phone sheet (MobileReport) names the kind; the first one is preselected as the artboard draws it.
  const [kind, setKind] = useState<ReportKind>('disrespectful')
  const reasonRef = useRef<HTMLTextAreaElement>(null)
  const count = reasonLength(reason)
  const over = count > REPORT_REASON_MAX
  const send = useMutation({
    mutationFn: (m: ChatMessage) => reportChatMessage(m.id, reason, phone ? kind : undefined),
    onSuccess: () => {
      setReason('')
      setKind('disrespectful')
      send.reset()
      onDone()
    },
    onError: (err) => {
      if (changesChannel(err)) onChannelChanged()
    },
  })
  const close = () => {
    setReason('')
    setKind('disrespectful')
    send.reset()
    onClose()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (message && !over) send.mutate(message)
  }
  if (phone) {
    return (
      <BottomSheet
        testId={testId}
        open={message !== null}
        onClose={close}
        busy={send.isPending}
        // No focus on the details field: the phone keyboard would cover the kinds. The sheet takes it (its first control).
        title={t('chat.report.label')}
        closeLabel={t('common.close')}
        leading={
          <span data-testid={`${testId}-leading-tile`} className="grid size-10 place-items-center rounded-xl bg-warning-subtle text-warning-fg">
            <Icon testId={`${testId}-leading-tile-icon`} name="flag" size={20} />
          </span>
        }
        description={t('chat.report.sheet.privacy')}
        footer={
          <div data-testid={`${testId}-actions`} className="flex w-full flex-col gap-1">
            <Button testId={`${testId}-submit`} type="submit" form={`${testId}-form`} variant="dark" size="lg" disabled={over} loading={send.isPending}>
              {t('chat.report.send')}
            </Button>
            <Button testId={`${testId}-cancel`} variant="ghost" size="lg" disabled={send.isPending} onClick={close}>
              {t('common.cancel')}
            </Button>
          </div>
        }
      >
        {message && (
          <form id={`${testId}-form`} data-testid={`${testId}-form`} onSubmit={submit} noValidate className="flex flex-col gap-3">
            <p data-testid={`${testId}-quote`} dir="auto" className="line-clamp-2 rounded-lg bg-surface-muted px-3 py-2 text-body-sm whitespace-pre-wrap">
              {message.body || message.file?.name}
            </p>
            <RadioCardGroup
              testId={`${testId}-kind`}
              legend={t('chat.report.kindLegend')}
              hideLegend
              name={`${testId}-kind`}
              variant="row"
              // Test ids are kebab-case: the kind's value personal_data reads personal-data here.
              value={kebab(kind)}
              onChange={(v) => setKind(REPORT_KINDS.find((k) => kebab(k) === v) ?? 'other')}
              options={REPORT_KINDS.map((k) => ({ value: kebab(k), title: t(`chat.report.kindFull.${k}`) }))}
            />
            <Textarea
              testId={`${testId}-reason`}
              label={t('chat.report.details')}
              placeholder={t('chat.report.detailsPlaceholder')}
              dir="auto"
              rows={3}
              ref={reasonRef}
              value={reason}
              aria-invalid={over || undefined}
              onChange={(e) => setReason(e.target.value)}
            />
            <span data-testid={`${testId}-counter`} aria-live="polite" className={cn('self-end text-xs tabular-nums text-fg-muted', over && 'font-medium text-danger-fg')}>
              {t('chat.counter', { count, max: REPORT_REASON_MAX })}
            </span>
            {send.isError && <FormError testId={`${testId}-error`} message={chatErrorText(t, send.error)} />}
          </form>
        )}
      </BottomSheet>
    )
  }
  return (
    <Modal
      testId={testId}
      open={message !== null}
      onClose={close}
      busy={send.isPending}
      initialFocus={reasonRef}
      title={t('chat.report.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-cancel`} variant="ghost" disabled={send.isPending} onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" form={`${testId}-form`} disabled={over} loading={send.isPending}>
            {t('chat.report.submit')}
          </Button>
        </>
      }
    >
      {message && (
        <form id={`${testId}-form`} data-testid={`${testId}-form`} onSubmit={submit} noValidate className="flex flex-col gap-3">
          <p data-testid={`${testId}-quote`} dir="auto" className="line-clamp-3 rounded-lg bg-surface-muted px-3 py-2 text-sm whitespace-pre-wrap">
            {message.body || message.file?.name}
          </p>
          <p data-testid={`${testId}-text`} className="text-sm text-fg-muted">
            {t('chat.report.body')}
          </p>
          <Textarea
            testId={`${testId}-reason`}
            label={t('chat.report.reason')}
            hint={t('chat.report.reasonHint')}
            dir="auto"
            rows={3}
            ref={reasonRef}
            value={reason}
            aria-invalid={over || undefined}
            onChange={(e) => setReason(e.target.value)}
          />
          <span data-testid={`${testId}-counter`} aria-live="polite" className={cn('self-end text-xs tabular-nums text-fg-muted', over && 'font-medium text-danger-fg')}>
            {t('chat.counter', { count, max: REPORT_REASON_MAX })}
          </span>
          {send.isError && <FormError testId={`${testId}-error`} message={chatErrorText(t, send.error)} />}
        </form>
      )}
    </Modal>
  )
}

/** A message's text as a one-line excerpt for a quote (the server cuts its own at 140). */
const excerptOf = (m: ChatMessage) => {
  const text = m.body.replace(/\s+/g, ' ').trim() || m.file?.name || ''
  return text.length > 140 ? `${text.slice(0, 139)}…` : text
}

export function ChatAvatar({ testId, name, size = 32, toneKey }: { testId: string; name: string | null; size?: AvatarSize; toneKey?: string }) {
  return <Avatar testId={testId} name={name ?? '?'} toneKey={toneKey} size={size} />
}

/** The text with its links as anchors; React escapes the rest (never HTML). */
function Body({ testId, body, onAccent = false }: { testId: string; body: string; onAccent?: boolean }) {
  return (
    <p data-testid={testId} dir="auto" className="max-w-full text-body wrap-anywhere whitespace-pre-wrap">
      {splitLinks(body).map((part, i) =>
        part.href ? (
          <a
            key={i}
            data-testid={`${testId}-link-${i}`}
            href={part.href}
            target="_blank"
            rel="noopener noreferrer nofollow"
            className={cn('underline underline-offset-2 hover:no-underline', onAccent ? 'text-brand-fg' : 'text-accent')}
          >
            {part.text}
          </a>
        ) : (
          <Fragment key={i}>{part.text}</Fragment>
        ),
      )}
    </p>
  )
}

/** The quoted parent of a reply (UX3-T01s): its author and excerpt; a click goes to it unless it was deleted. */
function Quote({ testId, reply, onAccent, onGoTo }: { testId: string; reply: ChatReplyTo; onAccent: boolean; onGoTo?: (id: string) => void }) {
  const { t } = useI18n()
  const body = (
    <>
      <span data-testid={`${testId}-author`} dir="auto" className="block truncate text-caption font-semibold">
        {reply.author ?? t('chat.accountDeleted')}
      </span>
      <span data-testid={`${testId}-excerpt`} dir="auto" className={cn('block truncate text-caption', reply.deleted && 'italic')}>
        {reply.deleted ? t('discussion.replyDeleted') : reply.excerpt}
      </span>
    </>
  )
  const cls = cn('block w-full min-w-0 rounded-lg border-s-2 px-2.5 py-1 text-start', onAccent ? 'border-brand-fg/70 bg-brand-fg/15 text-brand-fg' : 'border-accent bg-surface text-fg')
  return reply.deleted || !onGoTo ? (
    <span data-testid={testId} className={cls}>
      {body}
    </span>
  ) : (
    <button type="button" data-testid={testId} aria-label={t('discussion.replyJump')} onClick={() => onGoTo(reply.id)} className={cn(cls, 'focus-visible:shadow-glow focus-visible:outline-hidden')}>
      {body}
    </button>
  )
}

function MessageRow({
  testId,
  m,
  canDelete,
  canModerate,
  mute,
  canReport,
  highlighted,
  phone,
  tapped,
  onTap,
  emojis,
  canReact,
  canReply,
  canPin,
  canPinNew,
  onDelete,
  onReport,
  onReact,
  onReply,
  onReplyPrivate,
  onPin,
  onAnswer,
  onGoTo,
}: {
  testId: string
  m: ChatMessage
  canDelete: boolean
  canModerate: boolean
  mute?: AuthorMute
  canReport: boolean
  highlighted: boolean
  phone: boolean
  tapped: boolean
  onTap: () => void
  emojis: string[]
  canReact: boolean
  canReply: boolean
  canPin: boolean
  canPinNew: boolean
  onDelete: () => void
  onReport: () => void
  onReact: (emoji: string) => void
  onReply: () => void
  onReplyPrivate?: () => void
  onPin: (on: boolean) => void
  onAnswer: (on: boolean) => void
  onGoTo: (id: string) => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const name = m.sender?.name ?? null
  const tombstone = m.deleted
    ? t(
        m.deleted.by === 'author'
          ? 'chat.deletedByAuthor'
          : m.deleted.by === 'professor'
            ? 'chat.deletedByProfessor'
            : m.deleted.by === 'account'
              ? 'chat.deletedAccount'
              : 'chat.deletedUnknown',
      )
    : null
  const reactions = m.reactions ?? []
  const react = canReact && emojis.length > 0
  const menu = canModerate && !m.mine
  const quoted = Boolean(m.reply_to && !m.reply_to.deleted)
  const ownDelete = m.mine && canDelete
  const report = !m.mine && !canModerate && canReport
  // Phone: 44 px buttons in a bar under the tapped message, instead of the hover bar over it.
  const btn = phone ? 'size-11' : 'size-7.5'
  const hasToolbar = react || canReply || Boolean(onReplyPrivate) || menu || ownDelete || report || (canPin && m.mine)
  const tapToggle = phone && hasToolbar
  return (
    <li
      data-testid={testId}
      data-message-id={m.id}
      data-mine={m.mine || undefined}
      data-highlighted={highlighted || undefined}
      tabIndex={highlighted ? -1 : undefined}
      className={cn(
        'group flex gap-2.5 rounded-xl transition-[background-color,box-shadow] duration-300 motion-reduce:transition-none focus-visible:outline-hidden',
        m.mine ? 'flex-row-reverse' : 'flex-row',
        highlighted && 'bg-warning-subtle ring-1 ring-warning-fg/30',
      )}
    >
      {!m.mine && <ChatAvatar testId={`${testId}-avatar`} name={name} toneKey={m.sender?.id} />}
      <div data-testid={`${testId}-column`} className={cn('flex min-w-0 flex-col gap-1', phone ? 'max-w-[88%]' : 'max-w-[78%]', m.mine ? 'items-end' : 'items-start')}>
        <div data-testid={`${testId}-meta`} className="flex flex-wrap items-center gap-x-2 text-micro text-fg-muted">
          {!m.mine && (
            <span data-testid={`${testId}-name`} dir="auto" className="text-body-sm font-semibold text-fg">
              {name ?? t('chat.accountDeleted')}
            </span>
          )}
          {m.sender?.role === 'professor' && (
            <Badge testId={`${testId}-professor`} tone="brand">
              {t('chat.professor')}
            </Badge>
          )}
          <time data-testid={`${testId}-time`} dateTime={m.created_at} title={fmt.dateTime(m.created_at, 'long')}>
            {fmt.time(m.created_at)}
          </time>
          {m.pinned && (
            <span data-testid={`${testId}-pinned`} className="inline-flex items-center gap-1 text-accent">
              <Icon testId={`${testId}-pinned-icon`} name="pin" size={12} />
              {t('discussion.pinnedBadge')}
            </span>
          )}
        </div>
        {tombstone ? (
          <p data-testid={`${testId}-tombstone`} className="rounded-2xl border border-dashed border-border px-3.5 py-2.5 text-body text-fg-muted italic">
            {tombstone}
          </p>
        ) : (
          <div data-testid={`${testId}-bubble`} className="relative flex max-w-full min-w-0 flex-col gap-1.5">
            <div data-testid={`${testId}-bubble-row`} className={cn('flex min-w-0 items-end gap-1', m.mine && 'flex-row-reverse')}>
            <div
              data-testid={`${testId}-bubble-box`}
              className={cn(
                'flex min-w-0 flex-col gap-2 px-3.5 py-2.5',
                m.mine ? 'items-end rounded-ss-3xl rounded-se-2xs rounded-ee-3xl rounded-es-3xl bg-accent text-brand-fg' : 'items-start rounded-ss-2xs rounded-se-3xl rounded-ee-3xl rounded-es-3xl bg-surface-muted text-fg',
              )}
            >
              {m.reply_to && <Quote testId={`${testId}-quote`} reply={m.reply_to} onAccent={m.mine} onGoTo={onGoTo} />}
              {m.file && <Attachment testId={`${testId}-file`} file={m.file} />}
              {m.body !== '' && <Body testId={`${testId}-body`} body={m.body} onAccent={m.mine} />}
            </div>
            {tapToggle && (
              <button
                type="button"
                data-testid={`${testId}-actions-toggle`}
                aria-label={t('discussion.messageActions')}
                aria-expanded={tapped}
                aria-controls={`${testId}-toolbar`}
                onClick={onTap}
                className="relative grid size-8 shrink-0 place-items-center rounded-full text-fg-muted after:absolute after:-inset-1.5 hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
              >
                <Icon testId={`${testId}-actions-toggle-icon`} name="more" size={18} />
              </button>
            )}
            </div>
            {hasToolbar && (!phone || tapped) && (
              <div
                data-testid={`${testId}-toolbar`}
                id={`${testId}-toolbar`}
                role={phone ? 'group' : undefined}
                aria-label={phone ? t('discussion.messageActions') : undefined}
                onKeyDown={
                  phone
                    ? (e) => {
                        if (e.key === 'Escape') {
                          e.stopPropagation()
                          onTap()
                          document.querySelector<HTMLElement>(`[data-testid="${CSS.escape(`${testId}-actions-toggle`)}"]`)?.focus()
                        }
                      }
                    : undefined
                }
                className={cn(
                  phone
                    ? cn('z-10 flex flex-wrap items-center gap-0.5 rounded-2xl border border-border bg-surface p-1 shadow-raised', m.mine ? 'self-end' : 'self-start')
                    : cn(
                        'absolute -top-4 z-10 flex items-center gap-0.5 rounded-md border border-border bg-surface p-0.5 opacity-0 shadow-raised has-[[aria-expanded=true]]:opacity-100 transition-opacity duration-150 group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100 motion-reduce:transition-none',
                        m.mine ? 'start-2' : 'end-2',
                      ),
                )}
              >
                {react && (
                  <EmojiPicker
                    testId={`${testId}-react`}
                    label={t('discussion.react')}
                    emojis={emojis}
                    onPick={onReact}
                    iconSize={16}
                    triggerClassName={cn(btn, 'rounded-lg')}
                  />
                )}
                {canReply && (
                  <button
                    type="button"
                    data-testid={`${testId}-reply`}
                    aria-label={t('discussion.reply')}
                    title={t('discussion.reply')}
                    onClick={onReply}
                    className={cn('grid place-items-center rounded-lg text-fg-muted hover:bg-surface-muted hover:text-fg focus-visible:shadow-glow focus-visible:outline-hidden', btn)}
                  >
                    <Icon testId={`${testId}-reply-icon`} name="reply" size={16} mirror />
                  </button>
                )}
                {onReplyPrivate && (
                  <button
                    type="button"
                    data-testid={`${testId}-reply-private`}
                    onClick={onReplyPrivate}
                    className={cn('inline-flex items-center gap-1.5 rounded-lg bg-accent-subtle px-2.5 text-caption font-semibold whitespace-nowrap text-accent-fg-strong focus-visible:shadow-glow focus-visible:outline-hidden', phone ? 'h-11' : 'h-7.5')}
                  >
                    <Icon testId={`${testId}-reply-private-icon`} name="lock" size={14} />
                    {t('discussion.replyPrivate')}
                  </button>
                )}
                {menu && <ModerationMenu testId={`${testId}-actions`} size={btn} m={m} mute={mute} canPin={canPin} canPinNew={canPinNew} onDelete={onDelete} onPin={onPin} onAnswer={onAnswer} />}
                {m.mine && canPin && (m.pinned || canPinNew) && (
                  <button
                    type="button"
                    data-testid={`${testId}-pin`}
                    aria-pressed={m.pinned || undefined}
                    aria-label={m.pinned ? t('discussion.unpin') : t('discussion.pin')}
                    title={m.pinned ? t('discussion.unpin') : t('discussion.pin')}
                    onClick={() => onPin(!m.pinned)}
                    className={cn('grid place-items-center rounded-lg hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden', btn, m.pinned ? 'text-accent' : 'text-fg-muted hover:text-fg')}
                  >
                    <Icon testId={`${testId}-pin-icon`} name="pin" size={16} />
                  </button>
                )}
                {m.mine && canPin && quoted && (m.answer || canPinNew) && (
                  <button
                    type="button"
                    data-testid={`${testId}-answer`}
                    aria-pressed={Boolean(m.answer)}
                    aria-label={m.answer ? t('discussion.unmarkAnswer') : t('discussion.markAnswer')}
                    title={m.answer ? t('discussion.unmarkAnswer') : t('discussion.markAnswer')}
                    onClick={() => onAnswer(!m.answer)}
                    className={cn('grid place-items-center rounded-lg hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden', btn, m.answer ? 'text-success-fg' : 'text-fg-muted hover:text-fg')}
                  >
                    <Icon testId={`${testId}-answer-icon`} name="check" size={16} />
                  </button>
                )}
                {report && (
                  <Button
                    testId={`${testId}-report`}
                    variant="ghost"
                    size="icon"
                    aria-label={t('chat.report.label')}
                    className={btn}
                    onClick={onReport}
                  >
                    <Icon testId={`${testId}-report-icon`} name="flag" className="size-4" />
                  </Button>
                )}
                {ownDelete && (
                  <Button testId={`${testId}-delete`} variant="ghost" size="icon" aria-label={t('chat.deleteLabel')} className={btn} onClick={onDelete}>
                    <Icon testId={`${testId}-delete-icon`} name="trash" className="size-4" />
                  </Button>
                )}
              </div>
            )}
          </div>
        )}
        {!tombstone && reactions.length > 0 && (
          <ul data-testid={`${testId}-reactions`} aria-label={t('discussion.reactionOthers')} className="flex flex-wrap gap-1.5">
            {reactions.map((r, i) => (
              <li key={r.emoji} data-testid={`${testId}-reaction-${i}`}>
                <button
                  type="button"
                  data-testid={`${testId}-reaction-${i}-button`}
                  aria-pressed={r.mine}
                  aria-label={t('discussion.reactionChip', { emoji: r.emoji, count: r.count, state: r.mine ? t('discussion.reactionMine') : t('discussion.reactionOthers') })}
                  disabled={!canReact}
                  onClick={() => onReact(r.emoji)}
                  className={cn(
                    'inline-flex h-6 items-center gap-1 rounded-pill border px-2 text-caption tabular-nums focus-visible:shadow-glow focus-visible:outline-hidden',
                    r.mine ? 'border-accent bg-accent-subtle text-accent-fg-strong' : 'border-border bg-surface text-fg',
                  )}
                >
                  <span data-testid={`${testId}-reaction-${i}-emoji`} aria-hidden="true">
                    {r.emoji}
                  </span>
                  <span data-testid={`${testId}-reaction-${i}-count`} aria-hidden="true">
                    {r.count}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
        {!tombstone && m.answer && (
          <Badge testId={`${testId}-answered`} tone="success" icon="check">
            {t('discussion.answered')}
          </Badge>
        )}
      </div>
    </li>
  )
}

/** The owner's actions on a message: delete another's, mute its author (class channel, an active student), pin it, mark it as the answer. */
function ModerationMenu({
  testId,
  size,
  m,
  mute,
  canPin,
  canPinNew,
  onDelete,
  onPin,
  onAnswer,
}: {
  testId: string
  /** The trigger's size class (44 px on the phone). */
  size: string
  m: ChatMessage
  mute?: AuthorMute
  canPin: boolean
  canPinNew: boolean
  onDelete: () => void
  onPin: (on: boolean) => void
  onAnswer: (on: boolean) => void
}) {
  const { t } = useI18n()
  const toast = useToast()
  const sender = m.sender
  const state = sender && mute ? mute.stateOf(sender) : null
  const toggle = useMutation({
    mutationFn: (muted: boolean) => mute!.set(sender!, muted),
    onSuccess: (_, muted) => toast.push({ kind: 'success', message: t(muted ? 'chat.mute.done' : 'chat.mute.undone', { name: sender!.name }) }),
    onError: (err) => toast.push({ kind: 'error', message: chatErrorText(t, err) }),
  })
  const quoted = m.reply_to && !m.reply_to.deleted
  return (
    <Menu
      testId={testId}
      label={t('chat.actions', { name: sender?.name ?? t('chat.accountDeleted') })}
      align="start"
      triggerClassName={cn(size, 'text-fg-muted hover:bg-surface-muted hover:text-fg focus-visible:opacity-100')}
      trigger={<Icon testId={`${testId}-icon`} name="more" className="size-4" />}
    >
      {(close) => (
        <>
          {canPin && (m.pinned || canPinNew) && (
            <MenuItem testId={`${testId}-pin`} close={close} onSelect={() => onPin(!m.pinned)}>
              {m.pinned ? t('discussion.unpin') : t('discussion.pin')}
            </MenuItem>
          )}
          {canPin && quoted && (m.answer || canPinNew) && (
            <MenuItem testId={`${testId}-answer`} close={close} onSelect={() => onAnswer(!m.answer)}>
              {m.answer ? t('discussion.unmarkAnswer') : t('discussion.markAnswer')}
            </MenuItem>
          )}
          <MenuItem testId={`${testId}-delete`} close={close} onSelect={onDelete}>
            {t('chat.deleteOther')}
          </MenuItem>
          {state && (
            <MenuItem testId={`${testId}-mute`} close={close} onSelect={() => toggle.mutate(!state.muted)}>
              {state.muted ? t('chat.mute.off', { name: sender!.name }) : t('chat.mute.on', { name: sender!.name })}
            </MenuItem>
          )}
        </>
      )}
    </Menu>
  )
}

function PendingRow({
  testId,
  p,
  canSend,
  onRetry,
  onRetryPlain,
  onDiscard,
  onCancel,
  phone = false,
}: {
  testId: string
  p: PendingMessage
  /** Below 768 px: the wider column of the phone thread. */
  phone?: boolean
  canSend: boolean
  onRetry: () => void
  /** The quoted message is gone (invalid_reply): the same text, sent without the quote. */
  onRetryPlain: () => void
  onDiscard: () => void
  onCancel: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const failed = p.status === 'failed'
  const uploading = p.status === 'uploading'
  return (
    <li data-testid={testId} data-mine className="flex flex-row-reverse gap-2">
      <div data-testid={`${testId}-column`} className={cn('flex min-w-0 flex-col items-end gap-0.5', phone ? 'max-w-[88%]' : 'max-w-[80%]')}>
        <span data-testid={`${testId}-status`} role={failed ? 'alert' : undefined} className={cn('text-xs', failed ? 'text-danger-fg' : 'text-fg-muted')}>
          {failed ? t('chat.failed') : uploading ? t('chat.uploading', { percent: fmt.percent(p.file?.progress ?? 0) }) : t('chat.sending')}
        </span>
        <div
          data-testid={`${testId}-bubble-box`}
          className={cn(
            'flex min-w-0 flex-col items-end gap-2 rounded-ss-3xl rounded-se-2xs rounded-ee-3xl rounded-es-3xl px-3.5 py-2.5',
            failed ? 'border border-danger bg-danger-subtle text-fg' : 'bg-accent text-brand-fg',
            p.status === 'sending' && 'opacity-70',
          )}
        >
          {p.reply && <Quote testId={`${testId}-quote`} reply={p.reply} onAccent={!failed} />}
          {p.file && <LocalAttachment testId={`${testId}-file`} file={p.file.local} />}
          {p.body.trim() !== '' && <Body testId={`${testId}-body`} body={p.body} onAccent={!failed} />}
        </div>
        {uploading && p.file && (
          <div data-testid={`${testId}-upload`} className="flex items-center gap-2">
            <progress
              data-testid={`${testId}-progress`}
              max={1}
              value={p.file.progress ?? 0}
              aria-label={t('chat.uploadProgress', { name: p.file.local.name })}
              className="h-1.5 w-32 accent-accent"
            />
            <Button testId={`${testId}-cancel`} variant="ghost" size="sm" onClick={onCancel}>
              {t('chat.cancelUpload')}
            </Button>
          </div>
        )}
        {failed && (
          <div data-testid={`${testId}-failed`} className="flex flex-col items-end gap-1">
            <p data-testid={`${testId}-error`} className="text-xs text-danger-fg">
              {chatErrorText(t, p.error)}
            </p>
            <div data-testid={`${testId}-actions`} className="flex gap-1 pointer-coarse:gap-3">
              {/* A type, size or name the server refused is refused again: only "Abandonner". */}
              {canSend && canRetry(p.error) && (
                <Button testId={`${testId}-retry`} variant="secondary" size="sm" onClick={onRetry}>
                  {t('chat.retry')}
                </Button>
              )}
              {canSend && p.reply && isApiError(p.error) && p.error.code === 'invalid_reply' && (
                <Button testId={`${testId}-retry-plain`} variant="secondary" size="sm" onClick={onRetryPlain}>
                  {t('chat.retryPlain')}
                </Button>
              )}
              <Button testId={`${testId}-discard`} variant="ghost" size="sm" onClick={onDiscard}>
                {t('chat.discard')}
              </Button>
            </div>
          </div>
        )}
      </div>
    </li>
  )
}

function Composer({
  testId,
  disabled,
  upload,
  reply,
  onCancelReply,
  text: texts,
  fill,
  phone,
  onSend,
  onTyping,
}: {
  testId: string
  disabled: boolean
  upload: ChatUpload | null
  /** The message being answered (UX3-T05): quoted above the field, sent as `reply_to`. */
  reply: ChatMessage | null
  onCancelReply: () => void
  /** The professor screen's placeholder, accessible name, help line and draft text. */
  text?: { placeholder?: string; label?: string; help?: string; draft?: { text: string; seq: number } }
  fill: boolean
  phone: boolean
  onSend: (body: string, file?: File) => void
  /** The user typed (M8-T05b): the caller throttles the frames. */
  onTyping?: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [text, setText] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [pickError, setPickError] = useState<FileRefusal | null>(null)
  const picker = useRef<HTMLInputElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  // A draft handed by the page (a private reply's quote): put in the field once per `seq`.
  const [seenDraft, setSeenDraft] = useState(0)
  if (texts?.draft && texts.draft.seq !== seenDraft) {
    setSeenDraft(texts.draft.seq)
    setText(texts.draft.text)
  }
  const draftSeq = texts?.draft?.seq
  useEffect(() => {
    if (draftSeq) input.current?.focus()
  }, [draftSeq])
  const replyId = reply?.id
  useEffect(() => {
    if (replyId) input.current?.focus()
  }, [replyId])
  const count = lengthOf(text)
  const over = count > CHAT_BODY_MAX
  // A file may go without text.
  const ready = (count > 0 || file !== null) && !over && !disabled
  const submit = (e?: FormEvent) => {
    e?.preventDefault()
    if (!ready) return
    onSend(text, file ?? undefined)
    setText('')
    setFile(null)
    setPickError(null)
  }
  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    // Enter sends; Shift+Enter is a new line. Enter that confirms an IME composition
    // (isComposing, or keyCode 229 where Safari ends the composition first) does neither.
    if (e.key === 'Enter' && !e.shiftKey) {
      if (e.nativeEvent.isComposing || e.keyCode === 229) return
      e.preventDefault()
      submit()
    }
  }
  // Checked here first with the org's types and limit; the server's refusals stay the fallback.
  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const chosen = e.target.files?.[0]
    e.target.value = ''
    if (!chosen || !upload) return
    const err = checkChatFile(chosen, upload)
    setPickError(err)
    setFile(err ? null : chosen)
  }
  // An emoji goes where the caret is.
  const insert = (emoji: string) => {
    const el = input.current
    const at = el?.selectionStart ?? text.length
    const end = el?.selectionEnd ?? at
    const next = `${text.slice(0, at)}${emoji}${text.slice(end)}`
    setText(next)
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(at + emoji.length, at + emoji.length)
    })
  }
  return (
    <form data-testid={testId} onSubmit={submit} noValidate className={cn('flex flex-col gap-1', fill && (phone ? 'border-t border-border bg-surface px-3 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))]' : 'border-t border-border px-4 pt-3 pb-3.5'))}>
      {reply && (
        <div data-testid={`${testId}-reply`} className="flex items-center gap-2 rounded-lg border-s-2 border-accent bg-surface-muted px-2.5 py-1.5">
          <span data-testid={`${testId}-reply-text`} className="flex min-w-0 flex-1 flex-col">
            <span data-testid={`${testId}-reply-author`} dir="auto" className="truncate text-caption font-semibold">
              {t('discussion.replyingTo', { name: reply.sender?.name ?? t('chat.accountDeleted') })}
            </span>
            <span data-testid={`${testId}-reply-excerpt`} dir="auto" className="truncate text-caption text-fg-muted">
              {excerptOf(reply)}
            </span>
          </span>
          <Button testId={`${testId}-reply-cancel`} variant="ghost" size="icon" aria-label={t('discussion.replyCancel')} onClick={onCancelReply}>
            <Icon testId={`${testId}-reply-cancel-icon`} name="close" className="size-4" />
          </Button>
        </div>
      )}
      {file && (
        <div data-testid={`${testId}-file`} className="flex items-center gap-2 rounded-lg border border-border bg-surface px-2 py-1.5">
          {isImageName(file.name) ? (
            <LocalImage testId={`${testId}-file-preview`} file={file} className="size-12 shrink-0 rounded-md object-cover" width={48} height={48} />
          ) : (
            <Icon testId={`${testId}-file-icon`} name="file" className="size-6 text-fg-muted" />
          )}
          <span data-testid={`${testId}-file-text`} className="flex min-w-0 flex-1 flex-col text-sm">
            <bdi data-testid={`${testId}-file-name`} className="truncate">
              {file.name}
            </bdi>
            <span data-testid={`${testId}-file-size`} className="text-xs text-fg-muted">
              {formatBytes(fmt, file.size)}
            </span>
          </span>
          <Button testId={`${testId}-file-remove`} variant="ghost" size="icon" aria-label={t('chat.attachRemove')} onClick={() => setFile(null)}>
            <Icon testId={`${testId}-file-remove-icon`} name="close" className="size-4" />
          </Button>
        </div>
      )}
      <div data-testid={`${testId}-row`} className={cn('flex items-end', phone ? 'gap-1.5' : 'gap-2')}>
        {upload && (
          <>
            <input
              ref={picker}
              data-testid={`${testId}-file-input`}
              type="file"
              accept={acceptOf(upload)}
              className="sr-only"
              tabIndex={-1}
              aria-hidden="true"
              onChange={pick}
            />
            <Button
              testId={`${testId}-attach`}
              variant="ghost"
              size="icon"
              disabled={disabled}
              aria-label={t('chat.attach')}
              aria-describedby={`${testId}-attach-hint`}
              className="size-11 rounded-full text-fg-muted"
              onClick={() => picker.current?.click()}
            >
              <Icon testId={`${testId}-attach-icon`} name="paperclip" className="size-5" />
            </Button>
          </>
        )}
        <div
          data-testid={`${testId}-field`}
          className={cn(
            'flex min-h-11 min-w-0 flex-1 items-center rounded-dialog border bg-surface-muted transition-[border-color,box-shadow] duration-150 focus-within:shadow-glow motion-reduce:transition-none',
            phone ? 'gap-1 ps-3.5 pe-1' : 'gap-2 ps-4 pe-1.5',
            over ? 'border-danger' : 'border-transparent focus-within:border-ring',
          )}
        >
          <textarea
            ref={input}
            data-testid={`${testId}-input`}
            aria-label={texts?.label ?? t('chat.composer')}
            aria-describedby={`${testId}-hint`}
            aria-invalid={over || undefined}
            dir="auto"
            rows={1}
            value={text}
            disabled={disabled}
            placeholder={texts?.placeholder ?? t('chat.placeholder')}
            onChange={(e) => {
              setText(e.target.value)
              // Typing, not clearing the text.
              if (e.target.value.trim() !== '') onTyping?.()
            }}
            onKeyDown={onKeyDown}
            className="max-h-40 min-h-11 min-w-0 flex-1 resize-none bg-transparent py-3 text-body text-fg field-sizing-content max-sm:text-base placeholder:text-fg-muted focus-visible:outline-hidden"
          />
          <EmojiPicker testId={`${testId}-emoji`} label={t('discussion.emoji')} emojis={COMPOSER_EMOJIS} onPick={insert} disabled={disabled} />
        </div>
        <Button testId={`${testId}-send`} type="submit" disabled={!ready} aria-label={t('chat.send')} className="size-11 shrink-0 rounded-full p-0">
          <Icon testId={`${testId}-send-icon`} name="send" className="size-4.5" />
          <span data-testid={`${testId}-send-label`} className="sr-only">
            {t('chat.send')}
          </span>
        </Button>
      </div>
      {pickError && <FormError testId={`${testId}-file-error`} message={t(pickError.key, { max: formatBytes(fmt, pickError.max ?? 0) })} />}
      <div data-testid={`${testId}-footer`} className={cn('flex items-center justify-between gap-2 px-1 text-micro text-fg-muted', !phone && 'sm:px-13')}>
        <span data-testid={`${testId}-hints`} className={cn('flex min-w-0 flex-wrap gap-x-3', phone && 'flex-1 justify-center text-center')}>
          <span data-testid={`${testId}-hint`} id={`${testId}-hint`} className={phone ? undefined : 'max-sm:hidden'}>
            {texts?.help ?? t('chat.composerHint')}
          </span>
          {/* Visible on every screen: the attach button names it (aria-describedby). */}
          {upload && (
            <span data-testid={`${testId}-attach-hint`} id={`${testId}-attach-hint`} className={phone ? 'sr-only' : undefined}>
              {t('chat.attachHint', { max: formatBytes(fmt, upload.max_bytes) })}
            </span>
          )}
        </span>
        <span data-testid={`${testId}-counter`} aria-live="polite" className={cn('ms-auto tabular-nums', over && 'font-medium text-danger-fg', phone && count === 0 && 'sr-only')}>
          {t('chat.counter', { count, max: CHAT_BODY_MAX })}
        </span>
      </div>
    </form>
  )
}

/**
 * A local file shown as an image (the composer, a pending row): an object
 * URL made and revoked with the element (the uploader cannot read the file
 * from the server before it is sent).
 */
function LocalImage({ testId, file, className, width, height }: { testId: string; file: File; className: string; width: number; height: number }) {
  const ref = useRef<HTMLImageElement>(null)
  useEffect(() => {
    const img = ref.current
    if (!img || typeof URL.createObjectURL !== 'function') return
    const url = URL.createObjectURL(file)
    img.src = url
    return () => {
      img.removeAttribute('src')
      URL.revokeObjectURL(url)
    }
  }, [file])
  return <img ref={ref} data-testid={testId} alt={file.name} width={width} height={height} decoding="async" className={className} />
}

// Inline images sit in a fixed box (4:3, 16rem at most), so a page of them
// never moves the log while they load; the image is contained, not cropped.
const IMAGE_BOX = 'block aspect-[4/3] w-64 max-w-full overflow-hidden rounded-xl border border-border bg-surface-muted'

/** A pending message's file: its local copy (the image, or the name and size). */
function LocalAttachment({ testId, file }: { testId: string; file: File }) {
  const fmt = useFormat()
  if (isImageName(file.name)) {
    return (
      <span data-testid={`${testId}-box`} className={IMAGE_BOX}>
        <LocalImage testId={`${testId}-preview`} file={file} className="size-full object-contain" width={256} height={192} />
      </span>
    )
  }
  return (
    <span data-testid={`${testId}-chip`} className="flex max-w-[min(16rem,100%)] min-w-0 items-center gap-2 rounded-lg border border-border bg-surface px-2 py-1.5 text-sm">
      <Icon testId={`${testId}-chip-icon`} name="file" className="size-5 text-fg-muted" />
      <bdi data-testid={`${testId}-name`} className="min-w-0 truncate">
        {file.name}
      </bdi>
      <span data-testid={`${testId}-size`} className="shrink-0 text-xs text-fg-muted">
        {formatBytes(fmt, file.size)}
      </span>
    </span>
  )
}

/**
 * A stored message's file: an image inline (lazy, in its fixed box, opening
 * the full image), anything else (or an image that fails to load) a chip
 * that downloads it. Both go through GET /app/files/{id} (a redirect).
 */
function Attachment({ testId, file }: { testId: string; file: ChatFile }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [broken, setBroken] = useState(false)
  const href = fileUrl(file.id)
  if (isInlineImage(file.mime) && !broken) {
    return (
      <a data-testid={`${testId}-image`} href={href} target="_blank" rel="noopener noreferrer" aria-label={t('chat.openImage', { name: file.name })} className={IMAGE_BOX}>
        <img
          data-testid={`${testId}-image-img`}
          src={href}
          alt={file.name}
          width={256}
          height={192}
          loading="lazy"
          decoding="async"
          onError={() => setBroken(true)}
          className="size-full object-contain"
        />
      </a>
    )
  }
  return (
    <a
      data-testid={`${testId}-chip`}
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={t('chat.download', { name: file.name })}
      className="flex max-w-[min(16rem,100%)] min-w-0 items-center gap-2 rounded-lg border border-border bg-surface px-2 py-1.5 text-sm text-fg no-underline transition-colors duration-150 hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none"
    >
      <Icon testId={`${testId}-chip-icon`} name="file" className="size-5 text-fg-muted" />
      <bdi data-testid={`${testId}-name`} className="min-w-0 truncate">
        {file.name}
      </bdi>
      <span data-testid={`${testId}-size`} className="shrink-0 text-xs text-fg-muted">
        {formatBytes(fmt, file.size)}
      </span>
      <Icon testId={`${testId}-chip-download`} name="download" className="size-4 text-accent" />
    </a>
  )
}
