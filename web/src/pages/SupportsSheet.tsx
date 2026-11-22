// The phone's release actions for one section or chapter (UX6-T02, MSupports):
// a bottom sheet from the row's "…" with its release controls, bulk show or
// hide, and its items. Lazy: a desktop never loads it.
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { BottomSheet } from '../ui/BottomSheet'
import { Badge } from '../ui/Badge'
import type { Prerequisite, SupportsNode } from '../workspace/materials-api'
import { ItemsList, NodePanel } from './SupportsRelease'
import { nodeRule, nodeStatus } from './supports-release'

interface SupportsSheetProps {
  classId: string
  node: SupportsNode
  parent: SupportsNode | null
  students: number
  timeZone: string
  readOnly: boolean
  prerequisites: Prerequisite[]
  onBulk: (mode: 'visible' | 'hidden') => void
  onClose: () => void
}

export default function SupportsSheet({ classId, node, parent, students, timeZone, readOnly, prerequisites, onBulk, onClose }: SupportsSheetProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const status = nodeStatus(node, parent, t, fmt)
  const rule = nodeRule(node, t, fmt)
  return (
    <BottomSheet testId={`materials-sheet`} open onClose={onClose} title={node.title} closeLabel={t('common.close')}>
      <div data-testid="materials-sheet-content" className="flex flex-col gap-3 pt-3">
        <Badge testId="materials-sheet-status" tone={status.tone} className="self-start">
          {status.text}
        </Badge>
        {rule && (
          <p data-testid="materials-sheet-rule" dir="auto" className="text-body-sm text-fg-muted">
            {rule}
          </p>
        )}
        <NodePanel classId={classId} node={node} timeZone={timeZone} readOnly={readOnly} prerequisites={prerequisites} onBulk={onBulk} isSection={parent === null} />
        <ItemsList node={node} students={students} />
      </div>
    </BottomSheet>
  )
}
