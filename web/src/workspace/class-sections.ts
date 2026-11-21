// The class's sections on the phone (UX2-T04): the section nav shows four
// pinned ones and "Plus"; the "Sections de la classe" sheet lists them all.
// The pinned four are a per-professor preference saved on the account
// (backend: internal/auth/account.go HandlePinnedSections).
import type { IconName } from '../ui/Icon'
import type { ClassOverviewCounts } from './overview-api'

/** The class tabs a professor can pin, in the sheet's order (the artboard's: the settings tab has its own row). */
export const CLASS_SECTIONS = ['overview', 'announcements', 'discussion', 'students', 'attendance', 'materials', 'quizzes', 'assignments', 'labs', 'grades'] as const
export type ClassSection = (typeof CLASS_SECTIONS)[number]

export const PINNED_COUNT = 4

/** What the nav shows until the professor chooses (the artboard's: Aperçu, Étudiants, Devoirs, Discussion). */
export const DEFAULT_PINNED: readonly ClassSection[] = ['overview', 'students', 'assignments', 'discussion']

export const SECTION_ICONS: Record<ClassSection, IconName> = {
  overview: 'dashboard',
  announcements: 'megaphone',
  discussion: 'message',
  students: 'users',
  attendance: 'qr',
  materials: 'folder',
  quizzes: 'help',
  assignments: 'clipboardCheck',
  labs: 'code',
  grades: 'grades',
}

const isSection = (id: string): id is ClassSection => (CLASS_SECTIONS as readonly string[]).includes(id)

/** The saved four if they are four distinct known sections, else the default. */
export function resolvePinned(saved: readonly string[] | null | undefined): ClassSection[] {
  if (saved && saved.length === PINNED_COUNT && new Set(saved).size === PINNED_COUNT && saved.every(isSection)) return [...(saved as ClassSection[])]
  return [...DEFAULT_PINNED]
}

/**
 * The sheet's one-line summary of a section, from the overview's counts only:
 * a key and its count, or null when the read has no figure for it (nothing is
 * invented: announcements, presence and grades have none).
 */
export function sectionSummary(id: ClassSection, counts: ClassOverviewCounts): { key: string; count: number } | null {
  switch (id) {
    case 'overview':
      return { key: 'class.sections.sum.overview', count: 0 }
    case 'discussion':
      return counts.unread > 0 ? { key: 'class.sections.sum.discussion', count: counts.unread } : null
    case 'students':
      return { key: 'class.sections.sum.students', count: counts.students }
    case 'materials':
      return { key: 'class.sections.sum.materials', count: counts.materials }
    case 'quizzes':
      return { key: 'class.sections.sum.quizzes', count: counts.quizzes }
    case 'assignments':
      return counts.to_grade > 0 ? { key: 'class.sections.sum.toGrade', count: counts.to_grade } : { key: 'class.sections.sum.assignments', count: counts.assignments }
    case 'labs':
      return { key: 'class.sections.sum.labs', count: counts.labs }
    default:
      return null
  }
}
