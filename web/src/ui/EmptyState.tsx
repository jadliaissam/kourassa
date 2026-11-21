import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

interface EmptyStateProps {
  /** Parts: `-icon`, `-title`, `-description`, `-action`. */
  testId: string
  title: string
  description?: string
  icon?: IconName
  /** Usually a primary Button. */
  action?: ReactNode
}

/**
 * An empty list or panel (restyled UX0-T05). The artboards draw no empty
 * state, so it takes their parts: a 44px r12 `surface-muted` icon tile with
 * a 20px muted icon (the tiles of the lists), the 15px 600 card title, a
 * 13px muted line and the action, centered.
 */
export function EmptyState({ testId, title, description, icon = 'inbox', action }: EmptyStateProps) {
  return (
    <div data-testid={testId} className="flex flex-col items-center gap-2 px-6 py-10 text-center">
      <span
        data-testid={`${testId}-icon`}
        className="mb-1 flex size-11 animate-pop-in items-center justify-center rounded-lg bg-surface-muted text-fg-muted motion-reduce:animate-none"
      >
        <Icon testId={`${testId}-icon-svg`} name={icon} size={20} />
      </span>
      <h2 data-testid={`${testId}-title`} className="text-heading text-fg">
        {title}
      </h2>
      {description && (
        <p data-testid={`${testId}-description`} className="max-w-prose text-body-sm text-fg-muted">
          {description}
        </p>
      )}
      {action && (
        <div data-testid={`${testId}-action`} className="mt-2">
          {action}
        </div>
      )}
    </div>
  )
}
