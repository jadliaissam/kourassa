// The chat's live hooks (M8-T05b): the navigation's unread total (read again
// after a socket reconnect), the read marks of an open conversation, who is
// typing in a channel, and the page's visibility. Spec: docs/specs/chat.md
// "Screens (M8-T05b)".
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useContext, useEffect, useState, useSyncExternalStore, type RefObject } from 'react'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { personName } from '../i18n/person-name'
import type { TranslateFn } from '../i18n/translate'
import { SocketContext } from '../realtime/socket-context'
import { chatUnreadQuery, readMarker, refetchChatCounts } from './chat-api'
import { setReading, subscribeTyping, typersOf, typingNow, unreadText } from './chat-live'

/** A badge as the UI kit draws it: the visible number ("99+" above 99) and the text a screen reader reads. */
export interface BadgeContent {
  text: string
  label: string
}

/** "3 messages non lus" (or "Plus de 99 …"); undefined when nothing is unread. */
export function unreadBadge(t: TranslateFn, count: number): BadgeContent | undefined {
  if (count <= 0) return undefined
  return { text: unreadText(count), label: count > 99 ? t('chat.unreadMany') : t('chat.unread', { count }) }
}

/**
 * The navigation's total of unread messages (`GET /app/chat/unread`), as a
 * badge for the "Classes" entry. Read again whenever the socket comes back
 * after being offline: events missed meanwhile are replayed or refetched,
 * and the counts are read once more so they are right after a reconnect.
 */
export function useChatNavBadge(): BadgeContent | undefined {
  const { t } = useI18n()
  const me = useQuery({ ...meQuery, enabled: false }).data
  const enabled = Boolean(me) && me?.kind !== 'platform_admin'
  const unread = useQuery({ ...chatUnreadQuery(me?.active_org_id), enabled })
  useCountsAfterReconnect()
  return unreadBadge(t, enabled ? (unread.data?.total ?? 0) : 0)
}

/** The counts are read again when the socket is back online after being offline. */
export function useCountsAfterReconnect() {
  const socket = useContext(SocketContext)
  const qc = useQueryClient()
  useEffect(() => {
    if (!socket) return
    let prev = socket.getState().status
    return socket.subscribe(() => {
      const status = socket.getState().status
      if (status === 'online' && prev === 'offline') refetchChatCounts(qc)
      prev = status
    })
  }, [socket, qc])
}

const subscribeVisibility = (onChange: () => void) => {
  document.addEventListener('visibilitychange', onChange)
  return () => document.removeEventListener('visibilitychange', onChange)
}

/** Whether the page is visible (`document.visibilityState`); a hidden tab marks nothing read. */
export function useDocumentVisible(): boolean {
  return useSyncExternalStore(subscribeVisibility, () => document.visibilityState !== 'hidden')
}

/** Whether the element is in the viewport (always true where IntersectionObserver is missing). */
export function useOnScreen(ref: RefObject<HTMLElement | null>): boolean {
  const [onScreen, setOnScreen] = useState(true)
  useEffect(() => {
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((entries) => {
      const e = entries.at(-1)
      if (e) setOnScreen(e.isIntersecting)
    })
    io.observe(el)
    return () => io.disconnect()
  }, [ref])
  return onScreen
}

/**
 * The read mark of an open conversation: while `reading` (the newest message
 * in view, the page visible, never an impersonation), the newest stored
 * message's id is marked read within a second, only forward (ReadMarker).
 * One's own newest message needs no mark (the send moved it). Leaving the
 * screen or hiding the tab before it goes cancels it.
 */
export function useReadMark(channelId: string, newest: { id: string; mine: boolean } | undefined, reading: boolean) {
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const on = reading && !impersonating
  const id = newest?.id
  const mine = newest?.mine ?? false
  useEffect(() => {
    setReading(channelId, on)
    const marker = readMarker(qc)
    if (!on) {
      marker.cancel(channelId)
      return
    }
    if (id && !mine) marker.want(channelId, id)
  }, [channelId, on, id, mine, qc])
  useEffect(
    () => () => {
      setReading(channelId, false)
      readMarker(qc).cancel(channelId)
    },
    [channelId, qc],
  )
}

const SEP = '\u0000'

/** The names typing in a channel now (frames of the last 5 s, never the viewer's own), oldest first; '' for a frame without a name. */
export function useTypingNames(channelId: string): string[] {
  const me = useQuery({ ...meQuery, enabled: false }).data?.id
  const { locale } = useI18n()
  // A string snapshot (each name after a SEP, so an empty one still counts): equal by value until the shown names change.
  const joined = useSyncExternalStore(subscribeTyping, () =>
    typingNow(typersOf(channelId), me)
      .map((x) => SEP + personName(locale, x.name, x.name_ar))
      .join(''),
  )
  return joined === '' ? [] : joined.split(SEP).slice(1)
}
