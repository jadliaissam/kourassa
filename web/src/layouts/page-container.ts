import { cn } from '../ui/cn'

/**
 * The page paddings of the artboards (UX decision 5, UX0-T06): desktop
 * `16px 28px 40px` (`20px 28px 40px` beside Main's rail), phones 16px a
 * side. The content column inside is `PAGE_COLUMN`.
 */
export function pagePadding(rail = false): string {
  return cn('px-4 pt-4 pb-10 md:px-7', rail && 'md:pt-5')
}

/** The centered 1400px content column (`max-width: 1400px; margin: 0 auto`). */
export const PAGE_COLUMN = 'mx-auto w-full max-w-page'
