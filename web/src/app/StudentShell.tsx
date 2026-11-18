import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import type { NavItem } from '../layouts/AppShell'
import { useChatNavBadge } from './chat-hooks'
import { SignedInShell } from './SignedInShell'

/** The student's tabs (M1-T06): Classes · Grades · Calendar (M7-T05a) · Me. */
export type StudentTab = 'classes' | 'grades' | 'calendar' | 'me'

/**
 * The student app shell (M1-T06): a bottom tab bar Classes · Grades · Calendar · Me on
 * phones (mirrored in RTL by the grid), the same items in the sidebar on
 * laptops. Me is the account page until M1-T07 adds the profile.
 * Spec: docs/specs/web-app.md.
 */
export function StudentShell({ testId, activeId, children }: { testId: string; activeId: StudentTab; children: ReactNode }) {
  const { t } = useI18n()
  // The chat's unread messages over the student's classes (M8-T05b).
  const unread = useChatNavBadge()
  const nav: NavItem[] = [
    { id: 'classes', label: t('nav.classes'), href: '/home', icon: 'classes', badge: unread },
    { id: 'grades', label: t('nav.grades'), href: '/home/grades', icon: 'grades' },
    { id: 'calendar', label: t('nav.calendar'), href: '/home/calendar', icon: 'calendar' },
    { id: 'me', label: t('nav.me'), href: '/account', icon: 'me' },
  ]
  return (
    <SignedInShell testId={testId} nav={nav} activeId={activeId} phoneTabbar>
      {children}
    </SignedInShell>
  )
}
