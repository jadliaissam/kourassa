import type { MouseEvent } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'
import { isPlainClick } from './plain-click'

export interface Crumb {
  /** Used in test ids (`-item-${id}`); kebab-case. */
  id: string
  label: string
  /** A link; the last crumb without one is the current page (`aria-current`). */
  href?: string
  /** A back chevron before the label (QuestionDrafts' "‹ Banque de questions"). */
  back?: boolean
}

interface BreadcrumbProps {
  /** Parts: `-list`, `-item-${id}` (the link or the current text), `-item-${id}-sep`. */
  testId: string
  /** The nav's accessible name ("Fil d’Ariane"). */
  label: string
  items: Crumb[]
  /** Called on a plain click of a link; the browser navigation is then prevented (SPA routing). */
  onNavigate?: (item: Crumb) => void
  className?: string
}

function navigate(e: MouseEvent, run?: () => void) {
  if (run && isPlainClick(e)) {
    e.preventDefault()
    run()
  }
}

/**
 * The desktop page's trail (UX0-T06; 20 desktop artboards): 13px
 * `fg-muted`, gap 8, links in `fg-muted`, `/` separators (hidden from
 * screen readers), the current page in `fg`. Wraps on narrow screens.
 */
export function Breadcrumb({ testId, label, items, onNavigate, className }: BreadcrumbProps) {
  return (
    <nav data-testid={testId} aria-label={label} className={className}>
      <ol data-testid={`${testId}-list`} className="flex flex-wrap items-center gap-2 text-body-sm text-fg-muted">
        {items.map((item, i) => {
          const id = `${testId}-item-${item.id}`
          const current = i === items.length - 1 && !item.href
          const icon = item.back && <Icon testId={`${id}-icon`} name="chevronLeft" size={16} mirror />
          return (
            <li key={item.id} data-testid={`${id}-li`} className="flex min-w-0 items-center gap-2">
              {i > 0 && (
                <span data-testid={`${id}-sep`} aria-hidden="true">
                  /
                </span>
              )}
              {current ? (
                <span data-testid={id} aria-current="page" className="min-w-0 text-fg">
                  {item.label}
                </span>
              ) : !item.href ? (
                <span data-testid={id} className={cn('min-w-0 text-fg-muted', item.back && 'inline-flex items-center gap-1.5')}>
                  {icon}
                  {item.label}
                </span>
              ) : (
                <a
                  data-testid={id}
                  href={item.href}
                  onClick={(e) => navigate(e, onNavigate && (() => onNavigate(item)))}
                  className={cn('min-w-0 text-fg-muted hover:text-fg hover:underline', item.back && 'inline-flex items-center gap-1.5')}
                >
                  {icon}
                  {item.label}
                </a>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}

interface BackLinkProps {
  /** Parts: `-icon`. */
  testId: string
  href: string
  /** "Devoirs · Administration et optimisation des bases de données — GI2". */
  label: string
  onNavigate?: () => void
  className?: string
}

/**
 * A detail page's way up (Assignment, Lab, QuizDetail, QuestionEditor…):
 * a 16px back chevron and the parent's name, 13px `fg-muted`, gap 6.
 */
export function BackLink({ testId, href, label, onNavigate, className }: BackLinkProps) {
  return (
    <a
      data-testid={testId}
      href={href}
      onClick={(e) => navigate(e, onNavigate)}
      className={cn('inline-flex max-w-full items-center gap-1.5 text-body-sm text-fg-muted hover:text-fg hover:underline', className)}
    >
      <Icon testId={`${testId}-icon`} name="chevronLeft" size={16} mirror />
      <span data-testid={`${testId}-label`} className="min-w-0 truncate">
        {label}
      </span>
    </a>
  )
}
