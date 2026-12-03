// The phone's schedule form for one section or chapter (UX6-T02, MSupports;
// UX6-T05): the popover of a desktop becomes a bottom sheet. Lazy: a desktop
// never loads it.
import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { BottomSheet } from '../ui/BottomSheet'

interface SupportsSheetProps {
  testId: string
  title: string
  children: ReactNode
  onClose: () => void
}

export default function SupportsSheet({ testId, title, children, onClose }: SupportsSheetProps) {
  const { t } = useI18n()
  return (
    <BottomSheet testId={testId} open onClose={onClose} title={title} closeLabel={t('common.close')}>
      <div data-testid={`${testId}-content`} className="flex flex-col gap-3 pt-3">
        {children}
      </div>
    </BottomSheet>
  )
}
