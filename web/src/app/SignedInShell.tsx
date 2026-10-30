import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { logout, meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { AppShell, type NavItem } from '../layouts/AppShell'
import { Button } from '../ui/Button'
import { Preferences } from './Preferences'

interface SignedInShellProps {
  /**
   * Root data-testid; see AppShell for the parts. The footer adds
   * `-{sidebar|drawer}-account`, `-account-email`, `-logout` and `-prefs-*`.
   */
  testId: string
  nav: NavItem[]
  activeId: string
  /** Above the account in the sidebar footer (the professor's org switcher); `place` keeps test ids unique. */
  footerExtra?: (place: 'sidebar' | 'drawer') => ReactNode
  children: ReactNode
}

/** AppShell (sidebar variant) with the account, logout and preference switches in the sidebar footer. */
export function SignedInShell({ testId, nav, activeId, footerExtra, children }: SignedInShellProps) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const me = useQuery(meQuery).data
  const signOut = useMutation({
    mutationFn: () => logout(queryClient),
    onSettled: () => navigate({ to: '/login' }),
  })

  return (
    <AppShell
      testId={testId}
      variant="sidebar"
      brand="Kourassa"
      nav={nav}
      activeId={activeId}
      onNavigate={(item) => void navigate({ to: item.href })}
      labels={{ nav: t('nav.main'), menu: t('nav.menu'), close: t('nav.close') }}
      sidebarFooter={(place) => (
        <>
          {footerExtra?.(place)}
          <div data-testid={`${testId}-${place}-account`} className="flex flex-col gap-0.5 px-3 text-sm">
            <span data-testid={`${testId}-${place}-account-label`} className="text-fg-muted">
              {t('session.signedInAs')}
            </span>
            {/* <bdi>: the address reads left to right but stays aligned with its label in Arabic. */}
            {/* The account page: devices and sign-out of the others. */}
            <Link
              data-testid={`${testId}-${place}-account-email`}
              to="/account"
              className="truncate font-medium transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
            >
              <bdi data-testid={`${testId}-${place}-account-email-text`}>{me?.email}</bdi>
            </Link>
          </div>
          <Button
            testId={`${testId}-${place}-logout`}
            variant="secondary"
            loading={signOut.isPending}
            onClick={() => signOut.mutate()}
          >
            {t('session.logout')}
          </Button>
          <Preferences testId={`${testId}-${place}-prefs`} />
        </>
      )}
    >
      {children}
    </AppShell>
  )
}
