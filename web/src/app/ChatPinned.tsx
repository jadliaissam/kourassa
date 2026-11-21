// The pinned messages of the class channel (UX3-T05): the banner above the
// thread (the newest pin, a click brings it into view) and the list of the
// details panel. Read through GET …/channels/{id}/pins, kept right by the
// chat.message_pinned and chat.deleted events (chat-api.ts).
import { useQuery } from '@tanstack/react-query'
import { useI18n } from '../i18n/i18n-context'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { chatPinsQuery, pinText } from './chat-api'

/** "Épinglé · …": the newest pinned message; nothing while there is none. */
export function PinnedBanner({ testId, channelId, onJump }: { testId: string; channelId: string; onJump: (messageId: string) => void }) {
  const { t } = useI18n()
  const pins = useQuery(chatPinsQuery(channelId))
  const top = pins.data?.messages[0]
  if (!top) return null
  const more = (pins.data?.messages.length ?? 1) - 1
  return (
    <button
      type="button"
      data-testid={testId}
      onClick={() => onJump(top.id)}
      className="flex w-full items-center gap-2.5 border-b max-md:min-h-11 border-border bg-canvas px-4 py-2.5 text-start text-body-sm text-fg hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
    >
      <span data-testid={`${testId}-icon-wrap`} className="flex text-accent">
        <Icon testId={`${testId}-icon`} name="pin" size={16} />
      </span>
      <span data-testid={`${testId}-text`} dir="auto" className="min-w-0 flex-1 truncate">
        <strong data-testid={`${testId}-label`} className="font-semibold">
          {t('discussion.pinnedBanner')}
        </strong>
        {' · '}
        {pinText(top)}
      </span>
      {more > 0 && (
        <span data-testid={`${testId}-more`} className="shrink-0 text-caption text-fg-muted tabular-nums">
          +{more}
        </span>
      )}
    </button>
  )
}

/** The "Épinglés" list of the details panel; a click brings the message into view. */
export function PinnedList({ testId, channelId, onJump }: { testId: string; channelId: string; onJump: (messageId: string) => void }) {
  const { t } = useI18n()
  const pins = useQuery(chatPinsQuery(channelId))
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`}>
      <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="mt-5.5 mb-2 text-body-sm font-semibold">
        {t('discussion.pinsTitle')}
      </h2>
      {pins.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={2} />
      ) : pins.isError ? (
        <p data-testid={`${testId}-error`} role="alert" className="text-caption text-danger-fg">
          {t('discussion.pinsError')}
        </p>
      ) : pins.data.messages.length === 0 ? (
        <p data-testid={`${testId}-empty`} className="text-caption text-fg-muted">
          {t('discussion.pinsEmpty')}
        </p>
      ) : (
        <ul data-testid={`${testId}-list`} className="flex flex-col">
          {pins.data.messages.map((m) => (
            <li key={m.id} data-testid={`${testId}-item-${m.id}`}>
              <button
                type="button"
                data-testid={`${testId}-item-${m.id}-open`}
                onClick={() => onJump(m.id)}
                className="flex w-full gap-2.5 py-2 text-start text-body-sm text-fg hover:text-accent max-md:min-h-11 max-md:items-center focus-visible:shadow-glow focus-visible:outline-hidden"
              >
                <span data-testid={`${testId}-item-${m.id}-icon-wrap`} className="flex text-accent">
                  <Icon testId={`${testId}-item-${m.id}-icon`} name="pin" size={16} />
                </span>
                <span data-testid={`${testId}-item-${m.id}-text`} dir="auto" className="min-w-0 flex-1 break-words">
                  {pinText(m)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
