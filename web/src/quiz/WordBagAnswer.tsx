// A word-bag question as a student answers it (M3-T03): the prompt with its
// blanks, and the bag of words under it. On a phone, tap: a word goes into
// the selected blank (the first empty one by default); a filled blank gives
// its word back. With a mouse, words can also be dragged into a blank, or
// from one blank to another. A word is a single tile: placed once.
//
// A lazy chunk (it renders Markdown): import it with React.lazy. The
// professor's form shows it as the student preview; the quiz screen
// (M3-T07) uses it for the answer.
import { useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { PROSE } from '../markdown/prose'
import { renderMarkdown } from '../markdown/render'
import { cn } from '../ui/cn'

export interface BagWord {
  id: string
  text: string
}

interface WordBagAnswerProps {
  /** Parts: `-text` (the prompt), `-blank-${n}` (1-based), `-bag`, `-word-${id}`, `-hint`. */
  testId: string
  /** The prompt as stored: Markdown with a marker per blank, [[1]] … [[n]]. */
  prompt: string
  words: BagWord[]
  /** The word id in each blank ('' for an empty one). */
  value: string[]
  onChange: (value: string[]) => void
  disabled?: boolean
}

const escapeHtml = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

const SLOT =
  'mx-0.5 inline-flex min-h-9 min-w-18 items-center justify-center rounded-lg border-2 px-2 align-middle text-sm font-medium transition-[border-color,background-color] duration-150 motion-reduce:transition-none'

export default function WordBagAnswer({ testId, prompt, words, value, onChange, disabled = false }: WordBagAnswerProps) {
  const { t } = useI18n()
  // The blank the next word goes to; null: the first empty one.
  const [active, setActive] = useState<number | null>(null)
  const textOf = useMemo(() => new Map(words.map((w) => [w.id, w.text])), [words])
  const blanks = useMemo(() => [...prompt.matchAll(/\[\[(\d{1,2})\]\]/g)].length, [prompt])
  const filled = (i: number) => (value[i] && textOf.has(value[i]) ? value[i] : '')
  const firstEmpty = () => {
    for (let i = 0; i < blanks; i++) if (!filled(i)) return i
    return null
  }
  const target = active !== null && active < blanks ? active : firstEmpty()

  /** Puts a word in a blank: it leaves the blank it was in, and the blank's word goes back to the bag. */
  const place = (blank: number, wordId: string) => {
    const next = Array.from({ length: blanks }, (_, i) => (filled(i) === wordId ? '' : filled(i)))
    next[blank] = wordId
    onChange(next)
    const empty = next.findIndex((v) => !v)
    setActive(empty === -1 ? null : empty)
  }
  const clear = (blank: number) => {
    onChange(Array.from({ length: blanks }, (_, i) => (i === blank ? '' : filled(i))))
    setActive(blank)
  }

  // The sanitized prompt, then each marker as a slot. The slots are built
  // here (digits and escaped text only), after the sanitizer.
  const html = useMemo(() => {
    let n = 0
    return renderMarkdown(prompt).replace(/\[\[(\d{1,2})\]\]/g, () => {
      const i = n++
      const id = value[i] && textOf.has(value[i]) ? value[i] : ''
      const word = id ? textOf.get(id)! : ''
      const label = word ? t('wordbag.blankFilled', { n: i + 1, word }) : t('wordbag.blankEmpty', { n: i + 1 })
      const look = word
        ? 'border-brand bg-brand-subtle text-accent'
        : cn('border-dashed text-fg-muted', i === target ? 'border-brand bg-brand-subtle' : 'border-border-strong bg-surface')
      return (
        `<button type="button" data-testid="${escapeHtml(testId)}-blank-${i + 1}" data-blank="${i}" data-word="${escapeHtml(id)}"` +
        ` aria-label="${escapeHtml(label)}" aria-pressed="${i === target && !word}" draggable="${word && !disabled ? 'true' : 'false'}"` +
        `${disabled ? ' disabled' : ''} class="${SLOT} ${look}"><span dir="auto">${word ? escapeHtml(word) : '&nbsp;'}</span></button>`
      )
    })
  }, [prompt, value, textOf, target, disabled, testId, t])

  // The slots are rebuilt with the text: a blank tapped or cleared from the keyboard keeps the focus.
  const text = useRef<HTMLDivElement>(null)
  const refocus = useRef<number | null>(null)
  useEffect(() => {
    const blank = refocus.current
    if (blank === null) return
    refocus.current = null
    text.current?.querySelector<HTMLButtonElement>(`[data-blank="${blank}"]`)?.focus()
  }, [html])

  const blankOf = (el: EventTarget) => {
    const slot = (el as HTMLElement).closest?.('[data-blank]')
    return slot ? Number(slot.getAttribute('data-blank')) : null
  }
  const onTextClick = (e: MouseEvent) => {
    const blank = blankOf(e.target)
    if (blank === null || disabled) return
    refocus.current = blank
    if (filled(blank)) clear(blank)
    else setActive(blank)
  }
  const onDragStart = (e: DragEvent, wordId: string) => {
    e.dataTransfer.setData('text/plain', wordId)
    e.dataTransfer.effectAllowed = 'move'
  }
  const onTextDragStart = (e: DragEvent) => {
    const blank = blankOf(e.target)
    if (blank !== null && filled(blank)) onDragStart(e, filled(blank))
  }
  const onTextDrop = (e: DragEvent) => {
    const blank = blankOf(e.target)
    const wordId = e.dataTransfer.getData('text/plain')
    if (blank === null || disabled || !textOf.has(wordId)) return
    e.preventDefault()
    place(blank, wordId)
  }
  /** A tile dropped on the bag goes back to it. */
  const onBagDrop = (e: DragEvent) => {
    const wordId = e.dataTransfer.getData('text/plain')
    const from = value.findIndex((v, i) => i < blanks && v === wordId)
    if (disabled || from === -1) return
    e.preventDefault()
    clear(from)
  }

  const placed = new Set(Array.from({ length: blanks }, (_, i) => filled(i)).filter(Boolean))
  const left = words.filter((w) => !placed.has(w.id))
  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      <div
        ref={text}
        data-testid={`${testId}-text`}
        data-user-content=""
        className={cn(PROSE, 'leading-10')}
        onClick={onTextClick}
        onDragStart={onTextDragStart}
        onDragOver={(e) => blankOf(e.target) !== null && !disabled && e.preventDefault()}
        onDrop={onTextDrop}
        dangerouslySetInnerHTML={{ __html: html }}
      />
      <div
        data-testid={`${testId}-bag`}
        role="group"
        aria-label={t('wordbag.bag')}
        className="flex min-h-14 flex-wrap items-center gap-2 rounded-xl border border-border bg-canvas p-3"
        onDragOver={(e) => !disabled && e.preventDefault()}
        onDrop={onBagDrop}
      >
        {left.length === 0 ? (
          <p data-testid={`${testId}-bag-empty`} className="text-sm text-fg-muted">
            {t('wordbag.bagEmpty')}
          </p>
        ) : (
          left.map((w) => (
            <button
              key={w.id}
              data-testid={`${testId}-word-${w.id}`}
              type="button"
              dir="auto"
              draggable={!disabled}
              disabled={disabled || target === null}
              onClick={() => target !== null && place(target, w.id)}
              onDragStart={(e) => onDragStart(e, w.id)}
              className="min-h-11 cursor-grab rounded-lg border border-border-strong bg-surface px-3 text-sm font-medium shadow-xs transition-[border-color,scale] duration-150 hover:border-brand motion-safe:active:scale-95 disabled:cursor-default disabled:opacity-60 motion-reduce:transition-none"
            >
              {w.text}
            </button>
          ))
        )}
      </div>
      <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
        {t('wordbag.hint')}
      </p>
    </div>
  )
}
