import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { errorMessageKey } from '../api/messages'
import { savePinnedSections } from '../auth/account-api'
import { meQuery } from '../auth/session'
import { unreadBadge } from '../app/chat-hooks'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { MobileBottomNav, type MobileNavItem } from '../ui/MobileBottomNav'
import { useToast } from '../ui/toast-context'
import { CLASS_SECTIONS, PINNED_COUNT, resolvePinned, SECTION_ICONS, sectionSummary, type ClassSection } from '../workspace/class-sections'
import type { ClassOverviewCounts } from '../workspace/overview-api'
import { SectionTile } from './SectionTile'

// The phone's class section nav (UX2-T04, Mobile and MobileSections): the four
// sections the professor pinned and "Plus", which opens the "Sections de la
// classe" sheet (every section with a summary from the overview's counts, the
// class settings, and the choice of the four pinned ones).

export type SectionId = ClassSection | 'presentations' | 'exams' | 'surveys' | 'settings'

interface Props {
  /** The class tab on show. */
  active: SectionId
  /** The overview's counts; undefined until read (or if it failed): no badge, no summary. */
  counts: ClassOverviewCounts | undefined
  /** The URL of a section (the nav's links; a plain click goes to onSelect instead). */
  hrefFor: (id: SectionId) => string
  onSelect: (id: SectionId) => void
}

export function ClassSectionNav({ active, counts, hrefFor, onSelect }: Props) {
  const { t } = useI18n()
  const fmt = useFormat()
  const me = useQuery({ ...meQuery, enabled: false }).data
  const pinned = resolvePinned(me?.pinned_sections)
  const [sheet, setSheet] = useState(false)

  const badgeOf = (id: ClassSection): MobileNavItem['badge'] => {
    if (!counts) return undefined
    if (id === 'discussion') {
      const b = unreadBadge(t, counts.unread)
      return b && { label: b.label, count: b.text, tone: 'accent' }
    }
    if (id === 'assignments' && counts.to_grade > 0) return { label: t('class.tabCount.toGrade', { count: counts.to_grade }), count: fmt.number(counts.to_grade), tone: 'alert' }
    return undefined
  }
  const items: MobileNavItem[] = [
    ...pinned.map((id) => ({ id, label: t(`class.tab.${id}`), href: hrefFor(id), icon: SECTION_ICONS[id], badge: badgeOf(id) })),
    { id: 'more', label: t('class.sections.more'), href: hrefFor(active), icon: 'more' as const },
  ]
  const activeId = (pinned as string[]).includes(active) ? active : 'more'
  const select = (id: SectionId) => {
    setSheet(false)
    onSelect(id)
  }
  return (
    <>
      <MobileBottomNav
        testId="class-section-nav"
        label={t('class.tabs')}
        variant="sections"
        items={items}
        activeId={activeId}
        onNavigate={(item) => (item.id === 'more' ? setSheet(true) : onSelect(item.id as ClassSection))}
      />
      <SectionsSheet open={sheet} onClose={() => setSheet(false)} active={active} counts={counts} pinned={pinned} onSelect={select} />
    </>
  )
}

function SectionsSheet({ open, onClose, active, counts, pinned, onSelect }: { open: boolean; onClose: () => void; active: SectionId; counts: ClassOverviewCounts | undefined; pinned: ClassSection[]; onSelect: (id: SectionId) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  const me = useQuery({ ...meQuery, enabled: false }).data
  // The choice in progress; null while the sheet lists the sections.
  const [choice, setChoice] = useState<ClassSection[] | null>(null)
  const save = useMutation({
    mutationFn: (sections: ClassSection[]) => savePinnedSections(sections),
    onSuccess: (account) => {
      queryClient.setQueryData(meQuery.queryKey, (old: typeof account | null | undefined) => old && { ...old, pinned_sections: account.pinned_sections })
      setChoice(null)
      toast.push({ kind: 'success', message: t('class.sections.pinSaved') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const close = () => {
    setChoice(null)
    onClose()
  }
  const picking = choice !== null
  const toggle = (id: ClassSection) =>
    setChoice((c) => (c ? (c.includes(id) ? c.filter((x) => x !== id) : c.length < PINNED_COUNT ? [...c, id] : c) : c))
  return (
    <BottomSheet
      testId="class-sections-sheet"
      open={open}
      onClose={close}
      busy={save.isPending}
      title={picking ? t('class.sections.pinTitle') : t('class.sections.title')}
      closeLabel={t('common.close')}
      description={picking ? t('class.sections.pinHint') : undefined}
      footer={
        picking ? (
          <>
            <Button testId="class-sections-pin-cancel" variant="secondary" size="lg" className="flex-1" disabled={save.isPending} onClick={() => setChoice(null)}>
              {t('common.cancel')}
            </Button>
            <Button testId="class-sections-pin-save" size="lg" className="flex-1" loading={save.isPending} disabled={choice.length !== PINNED_COUNT} onClick={() => save.mutate(choice)}>
              {t('class.sections.pinSave')}
            </Button>
          </>
        ) : undefined
      }
    >
      {picking ? (
        <div data-testid="class-sections-pin">
          <p data-testid="class-sections-pin-count" aria-live="polite" className="mb-2 text-caption font-medium text-fg-muted">
            {t('class.sections.pinCount', { count: fmt.number(choice.length), max: fmt.number(PINNED_COUNT) })}
          </p>
          <ul data-testid="class-sections-pin-list" className="flex flex-col">
            {CLASS_SECTIONS.map((id) => (
              <li key={id} data-testid={`class-sections-pin-item-${id}`} className="border-b border-border py-1.5 last:border-b-0">
                <Checkbox
                  testId={`class-sections-pin-${id}`}
                  label={t(`class.tab.${id}`)}
                  checked={choice.includes(id)}
                  disabled={!choice.includes(id) && choice.length >= PINNED_COUNT}
                  onChange={() => toggle(id)}
                />
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <>
          <ul data-testid="class-sections-list" className="grid grid-cols-3 gap-2">
            {CLASS_SECTIONS.map((id) => {
              const sum = counts ? sectionSummary(id, counts) : null
              const current = id === active
              const badge = counts && (id === 'discussion' ? unreadBadge(t, counts.unread) : id === 'assignments' && counts.to_grade > 0 ? { text: fmt.number(counts.to_grade), label: t('class.tabCount.toGrade', { count: counts.to_grade }) } : undefined)
              return (
                <li key={id} data-testid={`class-sections-item-${id}`} className="min-w-0">
                  <SectionTile
                    testId={`class-sections-tile-${id}`}
                    icon={SECTION_ICONS[id]}
                    label={t(`class.tab.${id}`)}
                    summary={sum ? t(sum.key as 'class.sections.sum.overview', { count: sum.count }) : undefined}
                    current={current}
                    badge={badge ? { ...badge, alert: id === 'assignments' } : undefined}
                    onClick={() => onSelect(id)}
                  />
                </li>
              )
            })}
          </ul>
          <button
            type="button"
            data-testid="class-sections-presentations"
            aria-current={active === 'presentations' ? 'page' : undefined}
            onClick={() => onSelect('presentations')}
            className="mt-3 flex min-h-11 w-full items-center gap-3 rounded-2xl border border-border px-3.5 py-3 text-start"
          >
            <Icon testId="class-sections-presentations-icon" name="monitor" size={20} />
            <span data-testid="class-sections-presentations-text" className="flex min-w-0 flex-1 flex-col">
              <span data-testid="class-sections-presentations-label" className="text-body font-semibold">
                {t('class.tab.presentations')}
              </span>
              <span data-testid="class-sections-presentations-hint" className="text-caption text-fg-muted">
                {t('class.sections.presentationsHint')}
              </span>
            </span>
            <Icon testId="class-sections-presentations-chevron" name="chevronRight" size={16} className="text-fg-muted rtl:-scale-x-100" />
          </button>
          <button
            type="button"
            data-testid="class-sections-exams"
            aria-current={active === 'exams' ? 'page' : undefined}
            onClick={() => onSelect('exams')}
            className="mt-3 flex min-h-11 w-full items-center gap-3 rounded-2xl border border-border px-3.5 py-3 text-start"
          >
            <Icon testId="class-sections-exams-icon" name="fileText" size={20} />
            <span data-testid="class-sections-exams-text" className="flex min-w-0 flex-1 flex-col">
              <span data-testid="class-sections-exams-label" className="text-body font-semibold">
                {t('class.tab.exams')}
              </span>
              <span data-testid="class-sections-exams-hint" className="text-caption text-fg-muted">
                {t('class.sections.examsHint')}
              </span>
            </span>
            <Icon testId="class-sections-exams-chevron" name="chevronRight" size={16} className="text-fg-muted rtl:-scale-x-100" />
          </button>
          <button
            type="button"
            data-testid="class-sections-surveys"
            aria-current={active === 'surveys' ? 'page' : undefined}
            onClick={() => onSelect('surveys')}
            className="mt-3 flex min-h-11 w-full items-center gap-3 rounded-2xl border border-border px-3.5 py-3 text-start"
          >
            <Icon testId="class-sections-surveys-icon" name="clipboardCheck" size={20} />
            <span data-testid="class-sections-surveys-text" className="flex min-w-0 flex-1 flex-col">
              <span data-testid="class-sections-surveys-label" className="text-body font-semibold">
                {t('class.tab.surveys')}
              </span>
              <span data-testid="class-sections-surveys-hint" className="text-caption text-fg-muted">
                {t('class.sections.surveysHint')}
              </span>
            </span>
            <Icon testId="class-sections-surveys-chevron" name="chevronRight" size={16} className="text-fg-muted rtl:-scale-x-100" />
          </button>
          <button
            type="button"
            data-testid="class-sections-settings"
            aria-current={active === 'settings' ? 'page' : undefined}
            onClick={() => onSelect('settings')}
            className="mt-3 flex w-full items-center gap-3 rounded-2xl border border-border px-3.5 py-3 text-start"
          >
            <Icon testId="class-sections-settings-icon" name="settings" size={20} />
            <span data-testid="class-sections-settings-text" className="flex min-w-0 flex-1 flex-col">
              <span data-testid="class-sections-settings-label" className="text-body font-semibold">
                {t('class.sections.settings')}
              </span>
              <span data-testid="class-sections-settings-hint" className="text-caption text-fg-muted">
                {t('class.sections.settingsHint')}
              </span>
            </span>
            <Icon testId="class-sections-settings-chevron" name="chevronRight" size={16} className="text-fg-muted rtl:-scale-x-100" />
          </button>
          <div data-testid="class-sections-pin-row" className="mt-3 flex justify-center">
            <Button testId="class-sections-pin-open" variant="ghost" disabled={Boolean(me?.impersonator_id)} onClick={() => setChoice([...pinned])}>
              {t('class.sections.pin')}
            </Button>
          </div>
        </>
      )}
    </BottomSheet>
  )
}
