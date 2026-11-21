import type { MouseEvent, ReactNode } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'
import { iconButtonClasses } from './icon-button-styles'
import { isPlainClick } from './plain-click'

export interface MobileBack {
  /** Accessible name ("Retour", "Retour aux étudiants"). */
  label: string
  /** A link (the artboards draw an <a>); without it, a button. */
  href?: string
  /** Called on a plain click; with `href`, the browser navigation is prevented (SPA routing). */
  onNavigate?: () => void
}

interface MobileAppHeaderProps {
  /** Parts: `-back` (+ `-back-icon`), `-text`, `-context`, `-title`, `-actions`. */
  testId: string
  title: string
  /**
   * The 12px muted line: above the title with a back button (the class or
   * the item's status: MAssignment, MQuizzes), below it without (the org:
   * MClasses).
   */
  context?: string
  back?: MobileBack
  /** Trailing 44px IconButtons (`size="lg"`). */
  actions?: ReactNode
  /** Sticks to the top while the page scrolls (every phone detail page). Default true. */
  sticky?: boolean
  /** The title's heading level: 1 (default), or 2 when another h1 is on the page (a preview frame). */
  headingLevel?: 1 | 2
}

/**
 * The phone app header (UX0-T06): white, bottom border.
 * - With `back` (MAssignment, MQuizzes, MobileStudentProfile): padding
 *   `8px 8px 8px 4px`, gap 4, a 44px back chevron, then the context line and
 *   the Space Grotesk 20 title, both cut with an ellipsis.
 * - Without (a root page: MClasses): padding `12px 8px 8px 16px`, the title
 *   at 24px with the context below.
 * The top padding grows with the device's safe area (notch); it sits under
 * the impersonation banner (--banner-h).
 */
export function MobileAppHeader({ testId, title, context, back, actions, sticky = true, headingLevel = 1 }: MobileAppHeaderProps) {
  const contextLine = context && (
    <div data-testid={`${testId}-context`} className="truncate text-caption text-fg-muted">
      {context}
    </div>
  )
  const Heading = headingLevel === 2 ? 'h2' : 'h1'
  const backClasses = iconButtonClasses({ size: 'lg' })
  const backIcon = <Icon testId={`${testId}-back-icon`} name="chevronLeft" size={22} mirror />
  return (
    <header
      data-testid={testId}
      className={cn(
        'flex items-center gap-1 border-b border-border bg-surface pe-2 pb-2',
        sticky && 'sticky top-[var(--banner-h,0px)] z-20',
        back ? 'ps-1 pt-[max(0.5rem,env(safe-area-inset-top))]' : 'ps-4 pt-[max(0.75rem,env(safe-area-inset-top))]',
      )}
    >
      {back &&
        (back.href ? (
          <a
            data-testid={`${testId}-back`}
            href={back.href}
            aria-label={back.label}
            className={backClasses}
            onClick={(e: MouseEvent) => {
              if (back.onNavigate && isPlainClick(e)) {
                e.preventDefault()
                back.onNavigate()
              }
            }}
          >
            {backIcon}
          </a>
        ) : (
          <button data-testid={`${testId}-back`} type="button" aria-label={back.label} className={backClasses} onClick={() => back.onNavigate?.()}>
            {backIcon}
          </button>
        ))}
      <div data-testid={`${testId}-text`} className="min-w-0 flex-1">
        {back && contextLine}
        <Heading data-testid={`${testId}-title`} className={cn('truncate font-display', back ? 'text-title-2' : 'text-title-root')}>
          {title}
        </Heading>
        {!back && contextLine}
      </div>
      {actions && (
        <div data-testid={`${testId}-actions`} className="flex shrink-0 items-center">
          {actions}
        </div>
      )}
    </header>
  )
}
