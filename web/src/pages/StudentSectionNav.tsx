// The student class page's tabs on a phone: the same pattern as the
// professor's class home (UX2-T04, ClassSectionNav): up to four sections in
// the section bar and "Plus", which opens the sheet listing them all. The
// student has no saved choice: the bar takes the first four the class has, by
// PINNED_ORDER.
import { useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { BottomSheet } from '../ui/BottomSheet'
import { MobileBottomNav, type MobileNavItem } from '../ui/MobileBottomNav'
import { SectionTile } from './SectionTile'
import { STUDENT_TAB_ICONS, studentTabLabel, type StudentTabBadge } from './student-class-labels'
import type { StudentClassTab } from './student-class-tabs'

const PINNED_ORDER: readonly StudentClassTab[] = ['overview', 'attendance', 'discussion', 'assignments', 'quizzes', 'course', 'labs', 'presentations', 'grades']

interface Props {
  /** The tabs the class has, in the page's order. */
  tabs: readonly StudentClassTab[]
  active: StudentClassTab
  badges: Partial<Record<StudentClassTab, StudentTabBadge>>
  hrefFor: (id: StudentClassTab) => string
  onSelect: (id: StudentClassTab) => void
}

export function StudentSectionNav({ tabs, active, badges, hrefFor, onSelect }: Props) {
  const { t } = useI18n()
  const [sheet, setSheet] = useState(false)
  // Five fit the bar; with more, four and "Plus".
  const all = tabs.length <= 5
  const first = PINNED_ORDER.filter((id) => tabs.includes(id)).slice(0, 4)
  const pinned = all ? tabs : tabs.filter((id) => first.includes(id))
  const items: MobileNavItem[] = pinned.map((id) => {
    const badge = badges[id]
    return {
      id,
      label: studentTabLabel(t, id),
      href: hrefFor(id),
      icon: STUDENT_TAB_ICONS[id],
      badge: badge && { label: badge.label, count: badge.text, tone: id === 'discussion' ? 'accent' : 'alert' },
    }
  })
  if (!all) {
    // "Plus" says there is something new when a section behind it has a badge.
    const behind = tabs.flatMap((id) => {
      const badge = badges[id]
      return badge && !pinned.includes(id) ? [`${studentTabLabel(t, id)} ${badge.label}`] : []
    })
    items.push({ id: 'more', label: t('class.sections.more'), href: hrefFor(active), icon: 'more', badge: behind.length ? { label: behind.join(', ') } : undefined })
  }
  return (
    <>
      <MobileBottomNav
        testId="student-class-section-nav"
        label={t('class.tabs')}
        variant="sections"
        items={items}
        activeId={pinned.includes(active) ? active : 'more'}
        onNavigate={(item) => (item.id === 'more' ? setSheet(true) : onSelect(item.id as StudentClassTab))}
      />
      <BottomSheet testId="student-class-sections-sheet" open={sheet} onClose={() => setSheet(false)} title={t('class.sections.title')} closeLabel={t('common.close')}>
        <ul data-testid="student-class-sections-list" className="grid grid-cols-3 gap-2">
          {tabs.map((id) => {
            const badge = badges[id]
            return (
              <li key={id} data-testid={`student-class-sections-item-${id}`} className="min-w-0">
                <SectionTile
                  testId={`student-class-sections-tile-${id}`}
                  icon={STUDENT_TAB_ICONS[id]}
                  label={studentTabLabel(t, id)}
                  current={id === active}
                  badge={badge && { ...badge, alert: id !== 'discussion' }}
                  onClick={() => {
                    setSheet(false)
                    onSelect(id)
                  }}
                />
              </li>
            )
          })}
        </ul>
      </BottomSheet>
    </>
  )
}
