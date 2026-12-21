import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { meQuery, signOutNow } from '../auth/session'
import { AndroidAppFooter } from './AndroidAppCard'
import { VersionBadge } from './AppVersion'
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
   * students and professors also get `-topbar-bell` (+ `-badge`, the unread dot, `-panel`, `-item-${id}`, `-mark-all`, `-more`).
   */
  testId: string
  nav: NavItem[]
  activeId: string
  /** The header's start, after the logo (the professor's org button). */
  headerStart?: ReactNode
  /** The header's search slot (UX1-T02), from 768px. */
  search?: ReactNode
  /** First in the header's actions, before the language (the phone's search icon). */
  actionsStart?: ReactNode
  children: ReactNode
}

/** AppShell with the header's language, theme, bell and account menu. */
export function SignedInShell({ testId, nav, activeId, headerStart, search, actionsStart, children }: SignedInShellProps) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const me = useQuery(meQuery).data
  // Feedback is the professors' (M1-T24); an impersonation cannot write.
  const [feedback, setFeedback] = useState(false)
  const canFeedback = me?.kind === 'professor' && !me.impersonator_id
  const signOut = () => {
    void signOutNow(queryClient)
    void navigate({ to: '/login' })
  }

  return (
    <AppShell
      testId={testId}
      brand={t('app.name')}
      brandMark={t('app.logoLetter')}
      nav={nav}
      activeId={activeId}
      onNavigate={(item) => void navigate({ to: item.href })}
      labels={{ nav: t('nav.main'), skip: t('nav.skip') }}
      headerStart={headerStart}
      version={<VersionBadge testId={`${testId}-topbar-version`} />}
      search={search}
      headerActions={
        <>
          {actionsStart}
          <LanguageSwitch testId={`${testId}-topbar-language`} />
          <ThemeMenu testId={`${testId}-topbar-theme`} />
          {/* The bell (M7-T01b): every signed-in account but the platform admin, who is never notified. */}
          {me && me.kind !== 'platform_admin' && <NotificationBell testId={`${testId}-topbar-bell`} account={me} />}
          {me && (
            <UserMenu
              testId={`${testId}-topbar-user`}
              account={me}
              onSignOut={signOut}
              onFeedback={canFeedback ? () => setFeedback(true) : undefined}
            />
          )}
        </>
      }
    >
      {children}
      <AndroidAppFooter testId={`${testId}-android`} />
      {canFeedback && <FeedbackDialog open={feedback} onClose={() => setFeedback(false)} />}
    </AppShell>
  )
}
