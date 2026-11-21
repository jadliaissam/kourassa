import type { ReactNode } from 'react'
import { cn } from '../ui/cn'
import { PAGE_COLUMN, pagePadding } from './page-container'

interface PageContainerProps {
  /** Parts: `-column`. */
  testId: string
  /** Main's top padding (20px instead of 16) beside the icon rail. */
  rail?: boolean
  /** The element: `main` when the page has no shell around it. */
  as?: 'div' | 'main'
  className?: string
  children: ReactNode
}

/**
 * A page's paddings and its centered 1400px column (every desktop artboard:
 * `main` padded, then `max-width: 1400px; margin: 0 auto`). The sidebar
 * shell (AppShell) applies the same classes to its <main>, so pages inside
 * it do not add this; it is for pages outside a shell and the UX1 shell.
 */
export function PageContainer({ testId, rail = false, as: As = 'div', className, children }: PageContainerProps) {
  return (
    <As data-testid={testId} className={cn(pagePadding(rail), className)}>
      <div data-testid={`${testId}-column`} className={PAGE_COLUMN}>
        {children}
      </div>
    </As>
  )
}
