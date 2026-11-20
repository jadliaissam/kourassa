// A cloze question as a student answers it (M10-T03b): the prompt with, at each
// {{n}} marker, a text field to type in or a native select to pick from. A
// native control works with touch, keyboard, screen readers and right-to-left
// text on every screen size.
//
// The prompt goes through the Markdown renderer with each marker as one
// private-use character (as WordBagAnswer does), and the fields are then put
// in place of those characters in text nodes only, after the sanitizer: a
// marker in code, in a link or in an attribute (an image's alt) stays text,
// and escaped text (\{\{1}}) was never a marker. A blank whose marker could
// not take a field is answered below the text, so none is lost. The fields
// are React portals into slots of that DOM, so typing keeps its caret and its
// IME composition: the prompt's DOM is rebuilt only when the prompt changes.
//
// A lazy chunk (it renders Markdown): import it with React.lazy.
import { useLayoutEffect, useMemo, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '../i18n/i18n-context'
import { PROSE } from '../markdown/prose'
import { markdownHTML } from '../markdown/trusted'
import { cn } from '../ui/cn'

export interface ClozeBlankView {
  kind: 'text' | 'list'
  /** list: the options in the order to show. */
  options?: { id: string; text: string }[]
}

interface ClozeAnswerProps {
  /** Parts: `-text` (the prompt), `-hint`, `-extra` (the blanks below the text), `-{n}` (a field, 1-based), `-slot-{n}`. */
  testId: string
  /** The prompt as stored: Markdown with a marker per blank, {{1}} … {{n}}. */
  prompt: string
  blanks: ClozeBlankView[]
  /** One string per blank: the text typed, or the option's id ('' for an empty one). */
  value: string[]
  /** The next answer; null when every blank is empty. */
  onChange: (value: string[] | null) => void
  disabled?: boolean
}

const MARK = 0xe000
const MARKS = /[\ue000-\uf8ff]/g
const HAS_MARK = /[\ue000-\uf8ff]/
// A backslash escapes "{" and itself, as the server reads it: \{\{1}} is text.
const MARKER = /\\[{\\]|\{\{(\d{1,2})\}\}/g
const TEXT_MAX = 200

const FIELD =
  'min-h-11 max-w-full rounded-lg border border-border-strong bg-surface px-3 py-1.5 text-base text-fg shadow-xs transition-[border-color,box-shadow] duration-150 ease-out placeholder:text-fg-muted hover:border-fg-muted/40 focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden disabled:cursor-default disabled:opacity-70 motion-reduce:transition-none'

/** The prompt's DOM with an empty slot where each blank goes, and the slot of each blank that has one. */
function build(prompt: string, count: number, testId: string) {
  const marked = prompt.replace(MARKS, '').replace(MARKER, (m, n: string | undefined) => (n === undefined ? m : String.fromCharCode(MARK + Number(n))))
  const root = document.createElement('template')
  // A TrustedHTML where the browser has Trusted Types; innerHTML's DOM type is string only.
  root.innerHTML = markdownHTML(marked) as string
  const walker = document.createTreeWalker(root.content, NodeFilter.SHOW_TEXT)
  const texts: Text[] = []
  while (walker.nextNode()) texts.push(walker.currentNode as Text)
  const slots = new Map<number, HTMLElement>()
  for (const node of texts) {
    const data = node.data
    if (!HAS_MARK.test(data)) continue
    // A field is not put in code (a highlighted block keeps its text), a link or a button.
    const inert = node.parentElement?.closest('a, button, code, pre') != null
    const frag = document.createDocumentFragment()
    for (const part of data.split(/([\ue000-\uf8ff])/)) {
      // Only a private-use character is a marker: a lone Arabic presentation form or fullwidth sign between two blanks is text.
      const i = part.length === 1 && HAS_MARK.test(part) && part.charCodeAt(0) > MARK ? part.charCodeAt(0) - MARK - 1 : -1
      if (i < 0) {
        if (part) frag.append(part)
      } else if (i >= count || slots.has(i) || inert) {
        // Each blank once, in a place where it can take a field; otherwise its marker as text.
        frag.append(`{{${i + 1}}}`)
      } else {
        const slot = document.createElement('span')
        slot.setAttribute('data-testid', `${testId}-slot-${i + 1}`)
        slot.className = 'mx-0.5 inline-block max-w-full align-middle'
        slots.set(i, slot)
        frag.append(slot)
      }
    }
    node.replaceWith(frag)
  }
  // A marker in an image's alt or an element's title reads as written, not as a private-use character.
  for (const el of root.content.querySelectorAll('[alt], [title]')) {
    for (const name of ['alt', 'title']) {
      const v = el.getAttribute(name)
      if (v !== null && HAS_MARK.test(v)) el.setAttribute(name, v.replace(MARKS, (c) => `{{${c.charCodeAt(0) - MARK}}}`))
    }
  }
  return { nodes: [...root.content.childNodes], slots }
}

export default function ClozeAnswer({ testId, prompt, blanks, value, onChange, disabled = false }: ClozeAnswerProps) {
  const { t } = useI18n()
  const count = blanks.length
  const built = useMemo(() => build(prompt, count, testId), [prompt, count, testId])
  // The prompt's nodes go in before paint; React owns the container, not its content.
  const host = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    host.current?.replaceChildren(...built.nodes)
  }, [built])

  // What each blank holds: a list's value is one of its options, else empty.
  const current = (i: number) => {
    const v = typeof value[i] === 'string' ? value[i]! : ''
    const b = blanks[i]
    if (b?.kind === 'list') return b.options?.some((o) => o.id === v) ? v : ''
    return v.slice(0, TEXT_MAX)
  }
  const set = (i: number, v: string) => {
    const next = Array.from({ length: count }, (_, k) => (k === i ? v : current(k)))
    onChange(next.every((x) => x.trim() === '') ? null : next)
  }

  const field = (i: number): ReactNode => {
    const b = blanks[i]!
    const n = i + 1
    if (b.kind === 'list') {
      return (
        <select
          data-testid={`${testId}-${n}`}
          data-kind="list"
          aria-label={t('take.cloze.blank', { n })}
          dir="auto"
          value={current(i)}
          disabled={disabled}
          onChange={(e) => set(i, e.target.value)}
          className={cn(FIELD, 'min-w-28')}
        >
          <option data-testid={`${testId}-${n}-option-none`} value="">
            {t('take.cloze.none')}
          </option>
          {(b.options ?? []).map((o) => (
            <option key={o.id} data-testid={`${testId}-${n}-option-${o.id}`} value={o.id}>
              {o.text}
            </option>
          ))}
        </select>
      )
    }
    return (
      <input
        data-testid={`${testId}-${n}`}
        data-kind="text"
        type="text"
        inputMode="text"
        dir="auto"
        autoComplete="off"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        maxLength={TEXT_MAX}
        aria-label={t('take.cloze.blank', { n })}
        placeholder={String(n)}
        value={current(i)}
        disabled={disabled}
        onChange={(e) => set(i, e.target.value)}
        className={cn(FIELD, 'w-36')}
      />
    )
  }

  const below = blanks.map((_b, i) => i).filter((i) => !built.slots.has(i))
  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      <div ref={host} data-testid={`${testId}-text`} data-user-content="" className={cn(PROSE, 'leading-[3.25rem]')} />
      {blanks.map((_b, i) => {
        const slot = built.slots.get(i)
        return slot ? createPortal(field(i), slot, `blank-${i}`) : null
      })}
      {below.length > 0 && (
        <div data-testid={`${testId}-extra`} className="flex flex-col gap-2 rounded-xl border border-border bg-canvas p-3">
          <p data-testid={`${testId}-extra-hint`} className="text-sm text-fg-muted">
            {t('take.cloze.extra')}
          </p>
          <ol data-testid={`${testId}-extra-list`} className="flex flex-col gap-2">
            {below.map((i) => (
              <li key={i} data-testid={`${testId}-extra-${i + 1}`} className="flex flex-wrap items-center gap-2">
                <span data-testid={`${testId}-extra-${i + 1}-label`} className="text-sm font-medium">
                  {t('take.cloze.blank', { n: i + 1 })}
                </span>
                {field(i)}
              </li>
            ))}
          </ol>
        </div>
      )}
      <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
        {t('take.cloze.hint')}
      </p>
    </div>
  )
}
