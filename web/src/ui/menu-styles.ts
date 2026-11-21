/**
 * A Menu item's look (the artboards' row menus: 38px, 13px, r8, 16px icon
 * with a 10px gap); also for router Links rendered as menu items
 * (role="menuitem", tabIndex -1). Keyboard focus draws the ring colour inside
 * the item (at least 3:1 against the surface), not only a tint.
 */
export const menuItemClass =
  'flex min-h-9.5 w-full items-center gap-2.5 rounded-sm px-3 py-2 text-start text-body-sm text-fg transition-colors duration-150 hover:bg-surface-muted focus-visible:bg-surface-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none'
