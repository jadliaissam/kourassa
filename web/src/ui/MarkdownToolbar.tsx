import { useRef, type KeyboardEvent } from 'react'
import { IconButton } from './IconButton'
import type { IconName } from './Icon'

/** The Markdown tools the artboards draw (QuestionEditor, CourseContent), in their order. */
export type MarkdownTool = 'bold' | 'list' | 'link' | 'code' | 'formula' | 'image'

const ICONS: Record<MarkdownTool, IconName> = {
  bold: 'bold',
  list: 'list',
  link: 'link',
  code: 'brackets',
  formula: 'formula',
  image: 'image',
}

interface MarkdownToolbarProps {
  /** data-testid of the toolbar; each tool is `${testId}-${tool}` (the caller's ids: the editor passes its own prefix). */
  testId: string
  /** Accessible name of the toolbar. */
  label: string
  /** The tools shown, in order, each with its accessible name ("Gras"). */
  /** `busy`: an action of the tool is running (an image uploading): a spinner, aria-busy, still focusable. */
  tools: { tool: MarkdownTool; label: string; disabled?: boolean; busy?: boolean }[]
  onTool: (tool: MarkdownTool) => void
  /** Test id prefix of the buttons, when it differs from the toolbar's (default `testId`). */
  toolTestId?: string
}

/**
 * The editor toolbar of the artboards: 34px icon buttons on a canvas-tinted
 * track (r10, 3px padding, 2px gap). A single tab stop (role toolbar): the
 * arrow keys move along it in the reading direction, Home and End jump to
 * its ends.
 */
export function MarkdownToolbar({ testId, label, tools, onTool, toolTestId = testId }: MarkdownToolbarProps) {
  const ref = useRef<HTMLDivElement>(null)
  const focusAt = (from: HTMLElement, step: number | 'first' | 'last') => {
    const buttons = Array.from(ref.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])
    if (buttons.length === 0) return
    const at = buttons.indexOf(from as HTMLButtonElement)
    const next = step === 'first' ? 0 : step === 'last' ? buttons.length - 1 : (at + step + buttons.length) % buttons.length
    for (const b of buttons) b.tabIndex = -1
    buttons[next]!.tabIndex = 0
    buttons[next]!.focus()
  }
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const target = e.target as HTMLElement
    const rtl = getComputedStyle(target).direction === 'rtl'
    if (e.key === (rtl ? 'ArrowLeft' : 'ArrowRight')) focusAt(target, 1)
    else if (e.key === (rtl ? 'ArrowRight' : 'ArrowLeft')) focusAt(target, -1)
    else if (e.key === 'Home') focusAt(target, 'first')
    else if (e.key === 'End') focusAt(target, 'last')
    else return
    e.preventDefault()
  }
  const first = tools.findIndex((t) => !t.disabled)
  return (
    <div
      ref={ref}
      data-testid={testId}
      role="toolbar"
      aria-label={label}
      onKeyDown={onKeyDown}
      className="inline-flex flex-wrap items-center gap-0.5 rounded-md bg-canvas p-0.75 pointer-coarse:gap-3.5"
    >
      {tools.map((t, i) => (
        <IconButton
          key={t.tool}
          testId={`${toolTestId}-${t.tool}`}
          label={t.label}
          title={t.label}
          icon={ICONS[t.tool]}
          size="sm"
          tone="secondary"
          disabled={t.disabled}
          loading={t.busy}
          tabIndex={i === first ? 0 : -1}
          className="hover:bg-surface"
          onClick={() => onTool(t.tool)}
        />
      ))}
    </div>
  )
}
