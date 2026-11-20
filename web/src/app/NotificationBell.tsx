import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { errorMessageKey } from '../api/messages'
import type { Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { memberNameQuery } from '../workspace/member-details-api'
import { badgeText, describe, str, type Shown } from './notification-kinds'
import { markAllRead, markRead, notificationsQuery, unreadCountQuery, type Notification } from './notifications-api'

// The bell (M7-T01b): the unread count, and a panel with the latest
// notifications of the active org. Spec: docs/specs/notifications.md.

/** Items of the panel `id`, for the arrow keys. */
function itemsOf(id: string): HTMLElement[] {
  return Array.from(document.getElementById(id)?.querySelectorAll<HTMLElement>('[data-notification-item]') ?? [])
}

export function NotificationBell({ testId, account }: { testId: string; account: Account }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const id = useId()
  const buttonId = `${id}-button`
  const panelId = `${id}-panel`
  const rootRef = useRef<HTMLDivElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  // A read-only impersonation sees the list and never marks anything read.
  const readOnly = Boolean(account.impersonator_id)

  const count = useQuery(unreadCountQuery)
  const list = useInfiniteQuery({ ...notificationsQuery, enabled: open })
  const unread = count.data ?? 0
  const items = list.data?.pages.flatMap((p) => p.notifications) ?? []

  const read = useMutation({ mutationFn: (nid: string) => markRead(queryClient, nid) })
  const readAll = useMutation({ mutationFn: () => markAllRead(queryClient) })

  const close = (focusButton = false) => {
    setOpen(false)
    if (focusButton) document.getElementById(buttonId)?.focus()
  }

  // A click or a focus outside closes it.
  useEffect(() => {
    if (!open) return
    const outside = (e: Event) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', outside)
    document.addEventListener('focusin', outside)
    return () => {
      document.removeEventListener('mousedown', outside)
      document.removeEventListener('focusin', outside)
    }
  }, [open])

  // The panel takes the focus when it opens (its name is read out); Tab and
  // the arrows then reach the items.
  useEffect(() => {
    if (open) panelRef.current?.focus()
  }, [open])

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      close(true)
      return
    }
    const nav = itemsOf(panelId)
    if (nav.length === 0) return
    const at = nav.indexOf(document.activeElement as HTMLElement)
    const move = (i: number) => {
      e.preventDefault()
      nav[(i + nav.length) % nav.length]?.focus()
    }
    if (e.key === 'ArrowDown') move(at + 1)
    else if (e.key === 'ArrowUp') move(at < 0 ? nav.length - 1 : at - 1)
    else if (e.key === 'Home') move(0)
    else if (e.key === 'End') move(nav.length - 1)
  }

  const openItem = (n: Notification, shown: Shown) => {
    if (!n.read_at && !readOnly) read.mutate(n.id)
    if (!shown.target) return
    close()
    // A history state of its own (M8-T04b): opening an item again where one already is still navigates, so the page can react (the reports' filter).
    void navigate({ ...shown.target, state: { bell: crypto.randomUUID() } })
  }

  const label = unread === 0 ? t('notifications.bell') : unread > 99 ? t('notifications.bellUnreadMany') : t('notifications.bellUnread', { count: unread })

  return (
    // Not relative on phones: the panel then spans the header (its containing block).
    <div data-testid={`${testId}-root`} ref={rootRef} className="sm:relative">
      <button
        id={buttonId}
        type="button"
        data-testid={testId}
        aria-label={label}
        title={t('notifications.title')}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && open) {
            e.preventDefault()
            setOpen(false)
          }
        }}
        className={cn(
          'relative inline-flex size-9 items-center justify-center rounded-lg text-fg-muted transition-[background-color,color,scale] duration-150 ease-out motion-reduce:transition-none',
          'hover:bg-surface-muted hover:text-fg focus-visible:shadow-glow focus-visible:outline-hidden motion-safe:active:scale-95',
        )}
      >
        <Icon testId={`${testId}-icon`} name="bell" className="size-5" />
        {unread > 0 && (
          <span
            data-testid={`${testId}-badge`}
            aria-hidden="true"
            className="absolute -end-0.5 -top-0.5 flex h-4 min-w-4 animate-pop-in items-center justify-center rounded-full bg-danger px-1 text-[0.625rem] leading-none font-semibold text-brand-fg tabular-nums motion-reduce:animate-none"
          >
            {badgeText(unread)}
          </span>
        )}
      </button>
      {open && (
        <div
          id={panelId}
          ref={panelRef}
          data-testid={`${testId}-panel`}
          role="dialog"
          aria-label={t('notifications.title')}
          tabIndex={-1}
          onKeyDown={onKeyDown}
          className={cn(
            // Phones: a sheet under the header, its full width; larger: a popover at the bell.
            'absolute inset-x-0 top-full z-40 flex max-h-[calc(100dvh-3.5rem-var(--banner-h,0px))] animate-pop-in flex-col border-b border-border bg-surface text-sm shadow-md outline-hidden motion-reduce:animate-none',
            'sm:inset-x-auto sm:end-0 sm:mt-2 sm:max-h-[70vh] sm:w-96 sm:rounded-xl sm:border',
          )}
        >
          <div data-testid={`${testId}-panel-header`} className="flex items-center justify-between gap-3 border-b border-border px-4 py-3">
            <h2 data-testid={`${testId}-panel-title`} className="font-semibold">
              {t('notifications.title')}
            </h2>
            {!readOnly && unread > 0 && (
              <button
                type="button"
                data-testid={`${testId}-mark-all`}
                disabled={readAll.isPending}
                onClick={() => readAll.mutate()}
                className="rounded-md px-2 py-1 text-xs font-medium text-accent hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden disabled:opacity-60"
              >
                {t('notifications.markAll')}
              </button>
            )}
          </div>
          {readOnly && (
            <p data-testid={`${testId}-read-only`} className="border-b border-border bg-surface-muted px-4 py-2 text-xs text-fg-muted">
              {t('notifications.readOnly')}
            </p>
          )}
          <div data-testid={`${testId}-body`} className="min-h-0 flex-1 overflow-y-auto">
            {list.isPending ? (
              <div data-testid={`${testId}-loading`} className="p-4">
                <SkeletonText testId={`${testId}-loading-text`} lines={3} />
              </div>
            ) : list.isError && items.length === 0 ? (
              <div data-testid={`${testId}-error`} role="alert" className="flex flex-col items-center gap-3 p-6 text-center text-danger-fg">
                <p data-testid={`${testId}-error-text`}>{t(errorMessageKey(list.error))}</p>
                <Button testId={`${testId}-retry`} variant="secondary" size="sm" onClick={() => void list.refetch()}>
                  {t('notifications.retry')}
                </Button>
              </div>
            ) : items.length === 0 ? (
              <EmptyState testId={`${testId}-empty`} icon="bell" title={t('notifications.empty')} description={t('notifications.emptyHint')} />
            ) : (
              <ul data-testid={`${testId}-list`} className="divide-y divide-border">
                {items.map((n) => {
                  const shown = describe(n, account)
                  const unreadItem = !n.read_at
                  return (
                    <li key={n.id} data-testid={`${testId}-item-${n.id}-row`}>
                      <button
                        type="button"
                        data-testid={`${testId}-item-${n.id}`}
                        data-kind={n.kind}
                        data-unread={unreadItem ? 'true' : 'false'}
                        data-notification-item=""
                        onClick={() => openItem(n, shown)}
                        className={cn(
                          // Keyboard focus: the ring colour inside the row (at least 3:1), not only a tint.
                          'flex w-full items-start gap-3 px-4 py-3 text-start transition-colors duration-150 hover:bg-surface-muted focus-visible:bg-surface-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none',
                          unreadItem && 'bg-brand-subtle/50',
                        )}
                      >
                        <span
                          data-testid={`${testId}-item-${n.id}-icon`}
                          className={cn('mt-0.5 rounded-full p-1.5', unreadItem ? 'bg-brand-subtle text-accent' : 'bg-surface-muted text-fg-muted')}
                        >
                          <Icon testId={`${testId}-item-${n.id}-icon-svg`} name={shown.icon} className="size-4" />
                        </span>
                        <span data-testid={`${testId}-item-${n.id}-content`} className="flex min-w-0 flex-1 flex-col gap-0.5">
                          <span data-testid={`${testId}-item-${n.id}-text`} className={cn('break-words', unreadItem ? 'font-medium text-fg' : 'text-fg-muted')}>
                            <Sentence n={n} shown={shown} />
                          </span>
                          <time data-testid={`${testId}-item-${n.id}-time`} dateTime={n.created_at} className="text-xs text-fg-muted">
                            {fmt.relative(n.created_at)}
                          </time>
                        </span>
                        {unreadItem && (
                          <span data-testid={`${testId}-item-${n.id}-dot`} className="mt-2 size-2 shrink-0 rounded-full bg-brand">
                            <span data-testid={`${testId}-item-${n.id}-dot-label`} className="sr-only">
                              {t('notifications.unread')}
                            </span>
                          </span>
                        )}
                      </button>
                    </li>
                  )
                })}
              </ul>
            )}
          </div>
          {list.hasNextPage && (
            <div data-testid={`${testId}-footer`} className="border-t border-border p-2">
              <button
                type="button"
                data-testid={`${testId}-more`}
                disabled={list.isFetchingNextPage}
                onClick={() => void list.fetchNextPage()}
                className="w-full rounded-md px-3 py-2 text-sm font-medium text-accent hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden disabled:opacity-60"
              >
                {t('notifications.more')}
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

/** Isolated (FSI … PDI): a Latin title or name stays whole in an Arabic sentence. */
const isolate = (text: string) => `\u2068${text}\u2069`

/**
 * An item's sentence: the class and item titles, the alert's numbers, and
 * the student it names (absence.limit_reached, M7-T07), whose name is read
 * from the class's members when shown (the payload holds the member id
 * only). Until it loads, or when the member is gone (a cached null), "Un étudiant".
 */
function Sentence({ n, shown }: { n: Notification; shown: Shown }) {
  const { t } = useI18n()
  const classId = n.class_id ?? str(n.payload.class)
  const name = useQuery({ ...memberNameQuery(classId, shown.member ?? ''), enabled: Boolean(classId && shown.member) }).data
  return t(shown.key, {
    class: isolate(str(n.payload.class_title)),
    item: isolate(shown.item),
    student: name ? isolate(name) : t('notifications.someStudent'),
    ...shown.numbers,
  })
}
