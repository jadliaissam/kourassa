// Dev-only sample navigation for the /dev/kit gallery and the /dev/shell demo (UX0-T06).
import type { MobileNavItem } from '../ui/MobileBottomNav'

/** The phone nav of UX decision 3 (owner, Q1): Classes, Calendrier, Cours, Grilles. */
export const PHONE_NAV: MobileNavItem[] = [
  { id: 'classes', label: 'Classes', href: '#classes', icon: 'classes' },
  { id: 'calendar', label: 'Calendrier', href: '#calendar', icon: 'calendar', badge: { label: 'nouvel événement' } },
  { id: 'courses', label: 'Cours', href: '#courses', icon: 'fileText' },
  { id: 'rubrics', label: 'Grilles', href: '#rubrics', icon: 'rubric' },
]

export const SECTIONS_NAV: MobileNavItem[] = [
  { id: 'overview', label: 'Aperçu', href: '#overview', icon: 'dashboard' },
  { id: 'students', label: 'Étudiants', href: '#students', icon: 'users' },
  { id: 'assignments', label: 'Devoirs', href: '#assignments', icon: 'fileText', badge: { label: '12 à noter', count: '12', tone: 'alert' } },
  { id: 'discussion', label: 'Discussion', href: '#discussion', icon: 'message', badge: { label: '4 non lus', count: '4', tone: 'accent' } },
  { id: 'more', label: 'Plus', href: '#more', icon: 'more' },
]

