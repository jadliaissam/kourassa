// A word-bag question as a student answers it (M3-T03): the prompt with its
// blanks, and the bag of words under it. On a phone, tap: a word goes into
// the selected blank (the first empty one by default); a filled blank gives
// its word back. With a mouse, words can also be dragged into a blank, or
// from one blank to another. A word is a single tile: placed once.
//
// A lazy chunk (it renders Markdown): import it with React.lazy. The
// professor's form shows it as the student preview; the quiz screen
// (M3-T07) uses it for the answer.
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { PROSE } from '../markdown/prose'
import { markdownHTML } from '../markdown/trusted'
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

// A blank travels through the Markdown renderer as one private-use character
// (U+E000 + its number): no digit or letter for the code highlighter to wrap,
// nothing Markdown reads as syntax. The slots are then put in place of those
// characters in text nodes only, by the marker's own number: a marker in a
// highlighted code block keeps its blank, and one that ended up in an
// attribute (an image's alt, a link's title) is left alone.
const MARK = 0xe000
const MARKS = /[\ue000-\uf8ff]/g
const HAS_MARK = /[\ue000-\uf8ff]/
const STORED = /\[\[(\d{1,2})\]\]/g

const SLOT =
  'mx-0.5 inline-flex min-h-11 min-w-18 items-center justify-center rounded-lg border-2 px-2 align-middle text-sm font-medium transition-[border-color,background-color] duration-150 motion-reduce:transition-none'

export default function WordBagAnswer({ testId, prompt, words, value, onChange, disabled = false }: WordBagAnswerProps) {
  const { t } = useI18n()
  // The blank the next word goes to; null: the first empty one.
  const [active, setActive] = useState<number | null>(null)
  const textOf = useMemo(() => new Map(words.map((w) => [w.id, w.text])), [words])
  // The blanks are numbered 1 to n in the stored prompt: n is the highest marker.
  const blanks = useMemo(() => Math.max(0, ...[...prompt.matchAll(STORED)].map((m) => Number(m[1]))), [prompt])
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

  // The sanitized prompt (TrustedHTML from the sanitize-html policy,
  // M8-T09), then a slot for each blank. The slots are built here, after
  // the sanitizer, as DOM nodes (createElement, textContent): no string of
  // HTML reaches a sink, so Trusted Types has nothing to refuse.
  const content = useMemo(() => {
    const marked = prompt.replace(MARKS, '').replace(STORED, (_m, n: string) => String.fromCharCode(MARK + Number(n)))
    const slot = (i: number) => {
      const id = value[i] && textOf.has(value[i]) ? value[i] : ''
      const word = id ? textOf.get(id)! : ''
      const label = word ? t('wordbag.blankFilled', { n: i + 1, word }) : t('wordbag.blankEmpty', { n: i + 1 })
      const look = word
        ? 'border-brand bg-brand-subtle text-accent'
        : cn('border-dashed text-fg-muted', i === target ? 'border-brand bg-brand-subtle' : 'border-border-strong bg-surface')
      const button = document.createElement('button')
      button.type = 'button'
      button.setAttribute('data-testid', `${testId}-blank-${i + 1}`)
      button.setAttribute('data-blank', String(i))
      button.setAttribute('data-word', id)
      button.setAttribute('aria-label', label)
      if (i === target && !word) button.setAttribute('aria-current', 'true')
      button.setAttribute('draggable', word && !disabled ? 'true' : 'false')
      button.disabled = disabled
      button.className = `${SLOT} ${look}`
      const span = document.createElement('span')
      span.dir = 'auto'
      span.textContent = word || '\u00a0'
      button.append(span)
      return button
    }
    const root = document.createElement('template')
    // A TrustedHTML where the browser has Trusted Types; innerHTML's DOM type is string only.
    root.innerHTML = markdownHTML(marked) as string
    const walker = document.createTreeWalker(root.content, NodeFilter.SHOW_TEXT)
    const texts: Text[] = []
    while (walker.nextNode()) texts.push(walker.currentNode as Text)
    const seen = new Set<number>()
    for (const node of texts) {
      const data = node.data
      if (!HAS_MARK.test(data)) continue
      // A slot is a button: not inside a link (it would follow the link) or another button.
      const inert = node.parentElement?.closest('a, button') != null
      const frag = document.createDocumentFragment()
      for (const part of data.split(/([\ue000-\uf8ff])/)) {
        const i = part.length === 1 ? part.charCodeAt(0) - MARK - 1 : -1
        if (i < 0 || part.charCodeAt(0) < MARK || part.charCodeAt(0) > 0xf8ff) {
          if (part) frag.append(part)
        } else if (i >= blanks || seen.has(i) || inert) {
          // Each blank once, in a place where it can be a button; otherwise its marker as text.
          frag.append(`[[${i + 1}]]`)
        } else {
          seen.add(i)
          frag.append(slot(i))
        }
      }
      node.replaceWith(frag)
    }
    return root.content
  }, [prompt, blanks, value, textOf, target, disabled, testId, t])

  // The slots are rebuilt with the text: a blank tapped or cleared from the keyboard keeps the focus.
  const text = useRef<HTMLDivElement>(null)
  const refocus = useRef<number | null>(null)
  // The prompt's nodes go in before paint; React owns the container, not its content.
  useLayoutEffect(() => {
    text.current?.replaceChildren(content.cloneNode(true))
  }, [content])
  useEffect(() => {
    const blank = refocus.current
    if (blank === null) return
    refocus.current = null
    text.current?.querySelector<HTMLButtonElement>(`[data-blank="${blank}"]`)?.focus()
  })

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
        className={cn(PROSE, 'leading-[3.25rem]')}
        onClick={onTextClick}
        onDragStart={onTextDragStart}
        onDragOver={(e) => blankOf(e.target) !== null && !disabled && e.preventDefault()}
        onDrop={onTextDrop}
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
              disabled={disabled}
              // Every blank filled: the tile stays draggable (onto a blank, to replace its word) but a tap has nowhere to go.
              aria-disabled={target === null || undefined}
              onClick={() => {
                if (target === null) return
                // The tile leaves the bag: the focus goes to the next empty blank, or stays on the one just filled.
                const next = Array.from({ length: blanks }, (_, i) => (i === target ? w.id : filled(i))).findIndex((v) => !v)
                refocus.current = next === -1 ? target : next
                place(target, w.id)
              }}
              onDragStart={(e) => onDragStart(e, w.id)}
              className="min-h-11 cursor-grab rounded-lg border border-border-strong bg-surface px-3 text-sm font-medium shadow-xs transition-[border-color,scale] duration-150 hover:border-brand motion-safe:active:scale-95 disabled:cursor-default disabled:opacity-60 aria-disabled:opacity-60 motion-reduce:transition-none"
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
