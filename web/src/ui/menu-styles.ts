/**
 * A Menu item's look; also for router Links rendered as menu items (role="menuitem", tabIndex -1).
 * Keyboard focus draws the ring colour inside the item (at least 3:1 against the surface), not only a tint.
 */
export const menuItemClass =
  'flex w-full items-center gap-2 rounded-lg px-3 py-2 text-start text-fg transition-colors duration-150 hover:bg-surface-muted focus-visible:bg-surface-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none'
