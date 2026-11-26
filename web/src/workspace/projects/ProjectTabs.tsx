// A project page's tabs (professor and student). The selected tab is the
// caller's (it lives in the URL). A panel mounts on its first visit and then
// stays mounted, hidden, so unsaved form text survives a change of tab; a
// tab never visited is not mounted.
import { useEffect, useState } from 'react'
import { Tabs, type TabItem } from '../../ui/Tabs'

export function ProjectTabs({
  testId,
  label,
  value,
  onChange,
  tabs,
}: {
  testId: string
  label: string
  value: string
  onChange: (id: string) => void
  tabs: TabItem[]
}) {
  const [visited, setVisited] = useState<ReadonlySet<string>>(() => new Set([value]))
  if (!visited.has(value)) setVisited(new Set(visited).add(value))

  // On a phone the row scrolls sideways: the selected tab is brought into view.
  useEffect(() => {
    document.querySelector(`[data-testid="${testId}-tab-${value}"]`)?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
  }, [testId, value])

  return (
    <Tabs
      testId={testId}
      label={label}
      value={value}
      onChange={onChange}
      // A change navigates: the arrows only move the focus.
      activation="manual"
      tabs={tabs.map((tab) => ({ ...tab, keepMounted: visited.has(tab.id) }))}
    />
  )
}
