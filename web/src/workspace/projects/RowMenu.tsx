// The "more actions" menu of a row.
import type { ReactNode } from 'react'
import { Icon } from '../../ui/Icon'
import { Menu } from '../../ui/Menu'

export function RowMenu({ testId, label, children }: { testId: string; label: string; children: (close: () => void) => ReactNode }) {
  return (
    <Menu
      testId={testId}
      label={label}
      trigger={<Icon testId={`${testId}-icon`} name="more" size={18} />}
      triggerClassName="size-11 border border-border bg-surface text-fg hover:border-border-strong hover:bg-surface-subtle md:size-9"
    >
      {children}
    </Menu>
  )
}
