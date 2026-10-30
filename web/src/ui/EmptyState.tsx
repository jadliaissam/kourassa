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

export function EmptyState({ testId, title, description, icon = 'inbox', action }: EmptyStateProps) {
  return (
    <div data-testid={testId} className="flex flex-col items-center gap-3 px-6 py-12 text-center">
      <span data-testid={`${testId}-icon`} className="animate-pop-in rounded-full bg-brand-subtle p-3 text-accent motion-reduce:animate-none">
        <Icon testId={`${testId}-icon-svg`} name={icon} className="size-6" />
      </span>
      <h2 data-testid={`${testId}-title`} className="text-base font-semibold">
        {title}
      </h2>
      {description && (
        <p data-testid={`${testId}-description`} className="max-w-prose text-sm text-fg-muted">
          {description}
        </p>
      )}
      {action && (
        <div data-testid={`${testId}-action`} className="mt-1">
          {action}
        </div>
      )}
    </div>
  )
}
