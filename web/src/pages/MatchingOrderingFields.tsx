// The matching and ordering parts of the question form (M10-T02b): the pairs
// (premise, its right response) and the extra responses, or the items in the
// right order; the partial-credit switch; and the question as a student will
// answer it ("Aperçu côté étudiant"), with the share it would earn.
import { lazy, Suspense, useEffect, useRef, useState, type Dispatch, type RefObject, type SetStateAction } from 'react'
import { validOrder } from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import {
  extrasOf,
  ITEMS_MAX,
  ITEMS_MIN,
  matchingProblem,
  orderingPairs,
  PAIRS_MAX,
  PAIRS_MIN,
  PART_MAX,
  partText,
  type ItemDraft,
  type PairDraft,
} from '../workspace/questions-api'

const MatchingAnswer = lazy(() => import('../quiz/MatchingAnswer'))
const OrderingAnswer = lazy(() => import('../quiz/OrderingAnswer'))

const TEXT_INPUT =
  'min-h-10 min-w-0 flex-1 rounded-lg border border-border-strong bg-surface px-3 text-sm text-fg max-sm:min-h-12 max-sm:text-base shadow-xs transition-[border-color,box-shadow] duration-150 ease-out placeholder:text-fg-muted hover:border-fg-muted/40 focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none'

/** Up, down and remove for one row; after a move the same button of the moved row keeps the focus. */
function useMoveFocus(root: RefObject<HTMLElement | null>, prefix: string, keys: string[]) {
  const moved = useRef<{ key: string; by: -1 | 1 } | null>(null)
  useEffect(() => {
    const m = moved.current
    if (!m) return
    moved.current = null
    const i = keys.indexOf(m.key)
    const button = (which: 'up' | 'down') => root.current?.querySelector<HTMLButtonElement>(`[data-testid="${prefix}-${i}-${which}"]`)
    const [first, second] = m.by === -1 ? (['up', 'down'] as const) : (['down', 'up'] as const)
    const target = button(first)
    ;(target && !target.disabled ? target : button(second))?.focus()
  })
  return {
    mark: (key: string, by: -1 | 1) => {
      moved.current = { key, by }
    },
  }
}

function move<T>(rows: T[], index: number, by: -1 | 1): T[] {
  const j = index + by
  if (j < 0 || j >= rows.length) return rows
  const next = [...rows]
  ;[next[index], next[j]] = [next[j]!, next[index]!]
  return next
}

function RowActions({
  id,
  index,
  count,
  min,
  labels,
  onMove,
  onRemove,
}: {
  id: string
  index: number
  count: number
  min: number
  labels: { up: string; down: string; remove: string }
  onMove: (by: -1 | 1) => void
  onRemove: () => void
}) {
  return (
    <div data-testid={`${id}-actions`} className="flex shrink-0 items-center pointer-coarse:gap-3">
      <Button testId={`${id}-up`} variant="ghost" size="icon" className="size-9" disabled={index === 0} aria-label={labels.up} onClick={() => onMove(-1)}>
        <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
      </Button>
      <Button testId={`${id}-down`} variant="ghost" size="icon" className="size-9" disabled={index === count - 1} aria-label={labels.down} onClick={() => onMove(1)}>
        <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
      </Button>
      <Button testId={`${id}-remove`} variant="ghost" size="icon" className="size-9" disabled={count <= min} aria-label={labels.remove} onClick={onRemove}>
        <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
      </Button>
    </div>
  )
}

interface MatchingFieldsProps {
  pairs: PairDraft[]
  extras: string
  partial: boolean
  onPairs: Dispatch<SetStateAction<PairDraft[]>>
  onExtras: (v: string) => void
  onPartial: (v: boolean) => void
  /** A fresh key for a new row. */
  newKey: () => string
}

/** A matching question's part of the form: the pairs, the extra responses, partial credit and the student preview. */
export function MatchingFields({ pairs, extras, partial, onPairs, onExtras, onPartial, newKey }: MatchingFieldsProps) {
  const { t } = useI18n()
  const root = useRef<HTMLFieldSetElement>(null)
  const focus = useMoveFocus(root, 'question-pair', pairs.map((p) => p.key))
  const setPair = (key: string, patch: Partial<PairDraft>) => onPairs((rows) => rows.map((p) => (p.key === key ? { ...p, ...patch } : p)))
  return (
    <fieldset data-testid="question-matching" ref={root} className="flex flex-col gap-3">
      <legend data-testid="question-matching-legend" className="text-sm font-medium">
        {t('questions.field.pairs')}
      </legend>
      <p data-testid="question-matching-hint" className="mb-1 text-sm text-fg-muted">
        {t('questions.field.pairsHint')}
      </p>
      <ol data-testid="question-pair-list" className="flex flex-col gap-3">
        {pairs.map((p, i) => {
          const id = `question-pair-${i}`
          const n = i + 1
          return (
            <li key={p.key} data-testid={id} className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
              <input
                data-testid={`${id}-premise`}
                aria-label={t('questions.pair.premise', { n })}
                placeholder={t('questions.pair.premise', { n })}
                dir="auto"
                value={p.premise}
                maxLength={PART_MAX}
                onChange={(e) => setPair(p.key, { premise: e.target.value })}
                className={`${TEXT_INPUT} basis-full sm:basis-0`}
              />
              <input
                data-testid={`${id}-response`}
                aria-label={t('questions.pair.response', { n })}
                placeholder={t('questions.pair.response', { n })}
                dir="auto"
                value={p.response}
                maxLength={PART_MAX}
                onChange={(e) => setPair(p.key, { response: e.target.value })}
                className={`${TEXT_INPUT} basis-0`}
              />
              <RowActions
                id={id}
                index={i}
                count={pairs.length}
                min={PAIRS_MIN}
                labels={{ up: t('questions.pair.up', { n }), down: t('questions.pair.down', { n }), remove: t('questions.pair.remove', { n }) }}
                onMove={(by) => {
                  focus.mark(p.key, by)
                  onPairs((rows) => move(rows, i, by))
                }}
                onRemove={() => onPairs((rows) => rows.filter((x) => x.key !== p.key))}
              />
            </li>
          )
        })}
      </ol>
      <div data-testid="question-pair-add-row">
        <Button
          testId="question-pair-add"
          variant="secondary"
          size="sm"
          disabled={pairs.length >= PAIRS_MAX}
          onClick={() => onPairs((rows) => [...rows, { key: newKey(), premise: '', response: '' }])}
        >
          <Icon testId="question-pair-add-icon" name="plus" className="size-4" />
          {t('questions.pair.add')}
        </Button>
      </div>
      <Textarea testId="question-pair-extra" label={t('questions.field.matchExtra')} hint={t('questions.field.matchExtraHint')} dir="auto" rows={3} value={extras} onChange={(e) => onExtras(e.target.value)} />
      <div data-testid="question-matching-partial-row">
        <Checkbox testId="question-partial" label={t('questions.field.partial')} hint={t('questions.field.partialMatchHint')} checked={partial} onChange={(e) => onPartial(e.target.checked)} />
      </div>
      <MatchingPreview pairs={pairs} extras={extras} />
    </fieldset>
  )
}

/** The question as a student will answer it; its answer is forgotten when the pairs change. */
function MatchingPreview({ pairs, extras }: { pairs: PairDraft[]; extras: string }) {
  const { t } = useI18n()
  const [answer, setAnswer] = useState<Record<string, string>>({})
  const rows = pairs.filter((p) => partText(p.premise) && partText(p.response))
  const valid = matchingProblem(pairs, extras) === null
  // Each response once, by its text, in the stored order (by text); the premise's key is its id here.
  const view = {
    premises: rows.map((p) => ({ id: p.key, text: partText(p.premise) })),
    responses: [...new Set([...rows.map((p) => partText(p.response)), ...extrasOf(extras)])].sort().map((text) => ({ id: text, text })),
  }
  const chosen = Object.keys(answer).filter((k) => view.premises.some((p) => p.id === k))
  const right = rows.filter((p) => answer[p.key] === partText(p.response)).length
  return (
    <section data-testid="question-matching-preview" aria-label={t('questions.field.studentPreview')} className="mt-2 flex flex-col gap-3 rounded-xl border border-border p-4">
      <div data-testid="question-matching-preview-heading" className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 data-testid="question-matching-preview-title" className="text-sm font-semibold">
          {t('questions.field.studentPreview')}
        </h2>
        {valid && chosen.length > 0 && (
          <span data-testid="question-matching-preview-score" className="text-sm tabular-nums text-fg-muted">
            {t('questions.field.previewPairs', { right, total: rows.length })}
          </span>
        )}
      </div>
      {rows.length < PAIRS_MIN ? (
        <p data-testid="question-matching-preview-empty" className="text-sm text-fg-muted">
          {t('questions.field.pairsHint')}
        </p>
      ) : (
        <Suspense fallback={<SkeletonText testId="question-matching-preview-loading" lines={3} />}>
          <MatchingAnswer testId="preview-match" premises={view.premises} responses={view.responses} value={answer} onChange={(v) => setAnswer(v ?? {})} />
        </Suspense>
      )}
    </section>
  )
}

interface OrderingFieldsProps {
  items: ItemDraft[]
  partial: boolean
  onItems: Dispatch<SetStateAction<ItemDraft[]>>
  onPartial: (v: boolean) => void
  newKey: () => string
}

/** An ordering question's part of the form: the items in the right order, partial credit and the student preview. */
export function OrderingFields({ items, partial, onItems, onPartial, newKey }: OrderingFieldsProps) {
  const { t } = useI18n()
  const root = useRef<HTMLFieldSetElement>(null)
  const focus = useMoveFocus(root, 'question-item', items.map((i) => i.key))
  return (
    <fieldset data-testid="question-ordering" ref={root} className="flex flex-col gap-3">
      <legend data-testid="question-ordering-legend" className="text-sm font-medium">
        {t('questions.field.items')}
      </legend>
      <p data-testid="question-ordering-hint" className="mb-1 text-sm text-fg-muted">
        {t('questions.field.itemsHint')}
      </p>
      <ol data-testid="question-item-list" className="flex flex-col gap-2">
        {items.map((item, i) => {
          const id = `question-item-${i}`
          const n = i + 1
          return (
            <li key={item.key} data-testid={id} className="flex items-center gap-2">
              <span data-testid={`${id}-rank`} className="w-6 shrink-0 text-center text-sm tabular-nums text-fg-muted">
                {n}
              </span>
              <input
                data-testid={`${id}-text`}
                aria-label={t('questions.item.text', { n })}
                placeholder={t('questions.item.text', { n })}
                dir="auto"
                value={item.text}
                maxLength={PART_MAX}
                onChange={(e) => onItems((rows) => rows.map((x) => (x.key === item.key ? { ...x, text: e.target.value } : x)))}
                className={TEXT_INPUT}
              />
              <RowActions
                id={id}
                index={i}
                count={items.length}
                min={ITEMS_MIN}
                labels={{ up: t('questions.item.up', { n }), down: t('questions.item.down', { n }), remove: t('questions.item.remove', { n }) }}
                onMove={(by) => {
                  focus.mark(item.key, by)
                  onItems((rows) => move(rows, i, by))
                }}
                onRemove={() => onItems((rows) => rows.filter((x) => x.key !== item.key))}
              />
            </li>
          )
        })}
      </ol>
      <div data-testid="question-item-add-row">
        <Button
          testId="question-item-add"
          variant="secondary"
          size="sm"
          disabled={items.length >= ITEMS_MAX}
          onClick={() => onItems((rows) => [...rows, { key: newKey(), text: '' }])}
        >
          <Icon testId="question-item-add-icon" name="plus" className="size-4" />
          {t('questions.item.add')}
        </Button>
      </div>
      <div data-testid="question-ordering-partial-row">
        <Checkbox testId="question-partial" label={t('questions.field.partial')} hint={t('questions.field.partialOrderHint')} checked={partial} onChange={(e) => onPartial(e.target.checked)} />
      </div>
      <OrderingPreview items={items} />
    </fieldset>
  )
}

/** The question as a student will answer it: the items start in the reverse of the right order, and nothing counts until the first move. */
function OrderingPreview({ items }: { items: ItemDraft[] }) {
  const { t } = useI18n()
  const [answer, setAnswer] = useState<string[] | undefined>()
  const rows = items.filter((i) => partText(i.text))
  const shown = rows.map((i) => ({ id: i.key, text: partText(i.text) })).reverse()
  const order = validOrder(shown, answer)
  const score = order ? orderingPairs(order, rows.map((i) => i.key)) : null
  return (
    <section data-testid="question-ordering-preview" aria-label={t('questions.field.studentPreview')} className="mt-2 flex flex-col gap-3 rounded-xl border border-border p-4">
      <div data-testid="question-ordering-preview-heading" className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 data-testid="question-ordering-preview-title" className="text-sm font-semibold">
          {t('questions.field.studentPreview')}
        </h2>
        {score && (
          <span data-testid="question-ordering-preview-score" className="text-sm tabular-nums text-fg-muted">
            {t('questions.field.previewOrder', score)}
          </span>
        )}
      </div>
      {rows.length < ITEMS_MIN ? (
        <p data-testid="question-ordering-preview-empty" className="text-sm text-fg-muted">
          {t('questions.field.itemsHint')}
        </p>
      ) : (
        <Suspense fallback={<SkeletonText testId="question-ordering-preview-loading" lines={3} />}>
          <OrderingAnswer testId="preview-order" items={shown} value={order ?? undefined} onChange={setAnswer} />
        </Suspense>
      )}
    </section>
  )
}
