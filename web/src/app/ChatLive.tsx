// The chat's live pieces on screen (M8-T05b): the unread badge, the typing
// line, the professor's presence for a student, the online students for the
// professor. Hooks: chat-hooks.ts. Spec: docs/specs/chat.md "Screens (M8-T05b)".
import { useQuery } from '@tanstack/react-query'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { chatPresenceQuery } from './chat-api'
import { unreadBadge, useTypingNames } from './chat-hooks'

/**
 * A count of unread messages: the number ("99+" above 99) is hidden from
 * screen readers, which read "3 messages non lus" instead. Nothing when 0.
 */
export function UnreadBadge({ testId, count, className }: { testId: string; count: number; className?: string }) {
  const { t } = useI18n()
  const badge = unreadBadge(t, count)
  if (!badge) return null
  return (
    <span
      data-testid={testId}
      className={cn(
        'inline-flex h-5 min-w-5 shrink-0 animate-pop-in items-center justify-center rounded-full bg-danger px-1.5 text-xs leading-none font-semibold text-brand-fg tabular-nums motion-reduce:animate-none',
        className,
      )}
    >
      <span data-testid={`${testId}-count`} aria-hidden="true">
        {badge.text}
      </span>
      <span data-testid={`${testId}-label`} className="sr-only">
        {` ${badge.label}`}
      </span>
    </span>
  )
}

/**
 * "Amina est en train d'écrire…" under a conversation, 5 s after the last
 * frame, never for the viewer; a frame without a name reads "Quelqu'un".
 * One line always in place, so nothing moves. In a DM it is a polite live
 * region that speaks when the names change, not on every frame; in the
 * class channel it is plain text (a busy class would be too noisy).
 */
export function TypingLine({ testId, channelId, live = false, className }: { testId: string; channelId: string; live?: boolean; className?: string }) {
  const { t } = useI18n()
  // Isolated (U+2068/U+2069) so a Latin name in Arabic text, or the reverse, keeps its order.
  const names = useTypingNames(channelId).map((n) => (n ? `⁨${n}⁩` : t('chat.typing.someone')))
  const text =
    names.length === 0
      ? ''
      : names.length === 1
        ? t('chat.typing.one', { name: names[0]! })
        : names.length === 2
          ? t('chat.typing.two', { first: names[0]!, second: names[1]! })
          : t('chat.typing.many')
  return (
    <p
      data-testid={testId}
      role={live ? 'status' : undefined}
      aria-live={live ? 'polite' : undefined}
      aria-atomic={live ? true : undefined}
      dir="auto"
      className={cn('min-h-4 truncate text-xs text-fg-muted italic', className)}
    >
      {text}
    </p>
  )
}

/** A presence dot: filled while online; its meaning is told by the text beside it. */
export function PresenceDot({ testId, online, className }: { testId: string; online: boolean; className?: string }) {
  return (
    <span
      data-testid={testId}
      data-online={online}
      aria-hidden="true"
      className={cn('inline-block size-2 shrink-0 rounded-full', online ? 'bg-success-fg' : 'border border-fg-muted bg-transparent', className)}
    />
  )
}

/**
 * The student's view of the professor (`{professor_online}`): asked when the
 * card opens, then every minute while the tab is visible. Nothing while
 * unknown (or refused), never a classmate's state.
 */
export function ProfessorPresence({ testId, classId }: { testId: string; classId: string }) {
  const { t } = useI18n()
  const presence = useQuery(chatPresenceQuery(classId))
  const online = presence.data?.professor_online
  if (online === undefined) return null
  return (
    <p data-testid={testId} data-online={online} className="flex items-center gap-1.5 text-xs text-fg-muted">
      <PresenceDot testId={`${testId}-dot`} online={online} />
      <span data-testid={`${testId}-text`}>{t(online ? 'chat.presence.professorOnline' : 'chat.presence.professorOffline')}</span>
    </p>
  )
}

/** How many online students are named; the rest are counted. */
const NAMED = 12

/** The professor's view of the class: how many students are online and their names (`names`: member id → name, when known). */
export function OnlineStudents({ testId, ids, names }: { testId: string; ids: string[]; names: Map<string, string> }) {
  const { t } = useI18n()
  const named = ids.map((id) => ({ id, name: names.get(id) })).filter((x): x is { id: string; name: string } => Boolean(x.name))
  return (
    <div data-testid={testId} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-fg-muted">
      <span data-testid={`${testId}-count`} className="flex items-center gap-1.5">
        <PresenceDot testId={`${testId}-count-dot`} online={ids.length > 0} />
        {ids.length === 0 ? t('chat.presence.none') : t('chat.presence.students', { count: ids.length })}
      </span>
      {named.length > 0 && (
        <ul data-testid={`${testId}-list`} aria-label={t('chat.presence.online')} className="flex flex-wrap gap-x-3 gap-y-1">
          {named.slice(0, NAMED).map((x) => (
            <li key={x.id} data-testid={`${testId}-member-${x.id}`} className="flex items-center gap-1">
              <PresenceDot testId={`${testId}-member-${x.id}-dot`} online />
              <bdi data-testid={`${testId}-member-${x.id}-name`}>{x.name}</bdi>
            </li>
          ))}
          {named.length > NAMED && (
            <li data-testid={`${testId}-more`} aria-hidden="true">
              …
            </li>
          )}
        </ul>
      )}
    </div>
  )
}
