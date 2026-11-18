import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { logout, meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { AppShell, type NavItem } from '../layouts/AppShell'
import { FeedbackDialog } from './FeedbackDialog'
import { LanguageSwitch, ThemeMenu, UserMenu } from './HeaderControls'
import { NotificationBell } from './NotificationBell'

interface SignedInShellProps {
  /**
   * Root data-testid; see AppShell for the parts. The header adds
   * `-topbar-language`, `-topbar-theme` (+ `-light|dark|system`) and
   * `-topbar-user` (+ `-initials`, `-menu`, `-name`, `-email`, `-account`, `-logout`);
   * students and professors also get `-topbar-bell` (+ `-badge`, `-panel`, `-item-${id}`, `-mark-all`, `-more`).
   */
  testId: string
  nav: NavItem[]
  activeId: string
  /** The header's start, opposite the user controls (the professor's org switcher, tablets and laptops). */
  headerStart?: ReactNode
  /** In the phone drawer, where the header has no room (the org switcher again). */
  drawerExtra?: ReactNode
  /** Students (M1-T06): a bottom tab bar on phones instead of the drawer. */
  phoneTabbar?: boolean
  children: ReactNode
}

/** AppShell (sidebar variant) with the header's language, theme and account menu. */
export function SignedInShell({ testId, nav, activeId, headerStart, drawerExtra, phoneTabbar, children }: SignedInShellProps) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const me = useQuery(meQuery).data
  // Feedback is the professors' (M1-T24); an impersonation cannot write.
  const [feedback, setFeedback] = useState(false)
  const canFeedback = me?.kind === 'professor' && !me.impersonator_id
  const signOut = useMutation({
    mutationFn: () => logout(queryClient),
    onSettled: () => navigate({ to: '/login' }),
  })

  return (
    <AppShell
      testId={testId}
      variant="sidebar"
      phoneTabbar={phoneTabbar}
      brand="Kourassa"
      nav={nav}
      activeId={activeId}
      onNavigate={(item) => void navigate({ to: item.href })}
      labels={{ nav: t('nav.main'), menu: t('nav.menu'), close: t('nav.close'), skip: t('nav.skip'), collapse: t('nav.collapse'), expand: t('nav.expand') }}
      sidebarFooter={drawerExtra ? (place) => (place === 'drawer' ? drawerExtra : null) : undefined}
      headerStart={headerStart}
      headerActions={
        <>
          <LanguageSwitch testId={`${testId}-topbar-language`} />
          <ThemeMenu testId={`${testId}-topbar-theme`} />
          {/* The bell (M7-T01b): every signed-in account but the platform admin, who is never notified. */}
          {me && me.kind !== 'platform_admin' && <NotificationBell testId={`${testId}-topbar-bell`} account={me} />}
          {me && (
            <UserMenu
              testId={`${testId}-topbar-user`}
              account={me}
              onSignOut={() => signOut.mutate()}
              onFeedback={canFeedback ? () => setFeedback(true) : undefined}
            />
          )}
        </>
      }
    >
      {children}
      {canFeedback && <FeedbackDialog open={feedback} onClose={() => setFeedback(false)} />}
    </AppShell>
  )
}
