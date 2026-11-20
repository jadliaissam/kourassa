// An ordering question as a student answers it (M10-T02b): the items in a
// list, each with "Monter" and "Descendre" buttons (44 px). No drag. Nothing
// is saved until the first move, so an untouched ordering is unanswered. A
// move is announced politely and the focus stays on the moved item.
//
// A lazy chunk, like WordBagAnswer. "Monter / Descendre" are vertical, so
// nothing is mirrored in right-to-left text; the item's text is dir="auto".
import { useEffect, useRef, useState } from 'react'
import { validOrder } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { Icon } from '../ui/Icon'

interface OrderingAnswerProps {
  /** Parts: `-hint`, `-status`, `-live`, `-{n}` (an item, from 0), `-{n}-up`, `-{n}-down`. */
  testId: string
  /** The items in the attempt's order (shuffled by the server, never the right order). */
  items: { id: string; text: string }[]
  /** The saved order (every item id once); undefined or invalid: not answered, the items as given. */
  value: string[] | undefined
  /** Called on a move with the whole new order. */
  onChange: (order: string[]) => void
  disabled?: boolean
}

const BUTTON =
  'inline-flex size-11 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-surface text-fg transition-[border-color,scale] duration-150 hover:border-brand focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:cursor-default disabled:opacity-40 motion-safe:active:scale-95 motion-reduce:transition-none'

export default function OrderingAnswer({ testId, items, value, onChange, disabled = false }: OrderingAnswerProps) {
  const { t } = useI18n()
  const saved = validOrder(items, value)
  const order = saved ?? items.map((i) => i.id)
  const text = new Map(items.map((i) => [i.id, i.text]))
  const [announce, setAnnounce] = useState('')
  const list = useRef<HTMLOListElement>(null)
  // After a move: the moved item's same button keeps the focus (the other one at an end, where it is disabled).
  const focus = useRef<{ id: string; by: -1 | 1 } | null>(null)
  useEffect(() => {
    const moved = focus.current
    if (!moved) return
    focus.current = null
    const i = order.indexOf(moved.id)
    const button = (which: 'up' | 'down') => list.current?.querySelector<HTMLButtonElement>(`[data-testid="${testId}-${i}-${which}"]`)
    const [first, second] = moved.by === -1 ? (['up', 'down'] as const) : (['down', 'up'] as const)
    const target = button(first)
    ;(target && !target.disabled ? target : button(second))?.focus()
  })

  const move = (index: number, by: -1 | 1) => {
    const j = index + by
    if (disabled || j < 0 || j >= order.length) return
    const id = order[index]!
    const next = [...order]
    next[index] = order[j]!
    next[j] = id
    focus.current = { id, by }
    setAnnounce(t('take.ordering.moved', { item: text.get(id) ?? '', n: j + 1, count: order.length }))
    onChange(next)
  }

  return (
    <div data-testid={testId} className="flex flex-col gap-3">
      <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
        {t('take.ordering.hint')}
      </p>
      <p data-testid={`${testId}-status`} className="text-sm font-medium">
        {saved ? t('take.ordering.saved') : t('take.ordering.untouched')}
      </p>
      <ol ref={list} data-testid={`${testId}-list`} className="flex flex-col gap-2">
        {order.map((id, i) => {
          const label = text.get(id) ?? ''
          return (
            <li key={id} data-testid={`${testId}-${i}`} data-item={id} className="flex items-center gap-2 rounded-xl border border-border bg-surface p-2">
              <span data-testid={`${testId}-${i}-rank`} className="w-6 shrink-0 text-center text-sm tabular-nums text-fg-muted">
                {i + 1}
              </span>
              <span data-testid={`${testId}-${i}-text`} dir="auto" className="min-w-0 flex-1 break-words text-base">
                {label}
              </span>
              <button
                type="button"
                data-testid={`${testId}-${i}-up`}
                className={BUTTON}
                disabled={disabled || i === 0}
                aria-label={t('take.ordering.up', { item: label, n: i + 1, count: order.length })}
                onClick={() => move(i, -1)}
              >
                <Icon testId={`${testId}-${i}-up-icon`} name="chevronUp" className="size-5" />
              </button>
              <button
                type="button"
                data-testid={`${testId}-${i}-down`}
                className={BUTTON}
                disabled={disabled || i === order.length - 1}
                aria-label={t('take.ordering.down', { item: label, n: i + 1, count: order.length })}
                onClick={() => move(i, 1)}
              >
                <Icon testId={`${testId}-${i}-down-icon`} name="chevronDown" className="size-5" />
              </button>
            </li>
          )
        })}
      </ol>
      <p data-testid={`${testId}-live`} role="status" aria-live="polite" className="sr-only">
        {announce}
      </p>
    </div>
  )
}
