import { cn } from './cn'

export type ListRowVariant = 'entity' | 'item'

/**
 * The row look, for a <Link> or <a> wrapping ListRowContent:
 * - `entity` (MAssignment, MobileStudents, MGradebookSettings): an avatar,
 *   name 14 600 and meta, a value at the end; gap 10 (12 on phones with a
 *   40px avatar), min-h 56, py8 px16 on phones.
 * - `item` (Assignments, Quizzes, Labs): title 15 600 with its pills, a meta
 *   line 12px with icons; py16 px18, gap 14/20, wrapping.
 * A divider line above each row; interactive rows tint on hover. Rows inside
 * a padded card (MAssignment's submissions) take `px-0`; the first row of a
 * card takes `border-t-0`.
 */
export function listRowClasses(variant: ListRowVariant = 'entity', interactive = false, className?: string): string {
  return cn(
    'flex w-full items-center border-t border-divider text-start text-fg',
    variant === 'item' ? 'flex-wrap gap-x-5 gap-y-3.5 px-4.5 py-4 max-md:px-4 max-md:py-3' : 'min-h-14 gap-2.5 px-4.5 py-2 max-md:gap-3 max-md:px-4',
    interactive &&
      'cursor-pointer transition-colors duration-150 ease-out hover:bg-surface-subtle focus-visible:outline-offset-[-2px] motion-reduce:transition-none',
    className,
  )
}
