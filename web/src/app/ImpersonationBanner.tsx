import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLayoutEffect, useRef } from 'react'
import { Outlet, useNavigate } from '@tanstack/react-router'
import { errorMessageKey } from '../api/messages'
import { stopImpersonation } from '../auth/impersonation-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { useToast } from '../ui/toast-context'
import { PreferencesSync } from './PreferencesSync'

/**
 * Above every page while a platform admin impersonates an account
 * (`impersonator_id` on /me): read-only, and the way back. Stopping returns
 * to the professor's admin page, or to login when the admin's own session
 * ended meanwhile.
 */
export function ImpersonationBanner() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const toast = useToast()
  // Observe only: signed-in routes load /me in their guards, and public pages
  // (login, invite, reset) must not pay a request for a banner they never show.
  const me = useQuery({ ...meQuery, enabled: false }).data
  const stop = useMutation({
    // The impersonated account's id is read before /me changes.
    mutationFn: async (professorId: string) => ({ admin: await stopImpersonation(queryClient), professorId }),
    onSuccess: ({ admin, professorId }) => {
      if (!admin) return void navigate({ to: '/login' })
      void navigate({ to: '/admin/professors/$professorId', params: { professorId } })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const ref = useRef<HTMLDivElement>(null)
  const shown = Boolean(me?.impersonator_id)
  // The sticky app header and sidebar sit below the banner: publish its height.
  useLayoutEffect(() => {
    const el = ref.current
    const root = document.documentElement
    if (!shown || !el) return
    const publish = () => root.style.setProperty('--banner-h', `${el.offsetHeight}px`)
    publish()
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(publish)
    ro?.observe(el)
    return () => {
      ro?.disconnect()
      root.style.removeProperty('--banner-h')
    }
  }, [shown])
  if (!me?.impersonator_id) return null
  return (
    <div
      ref={ref}
      data-testid="impersonation-banner"
      role="status"
      className="sticky top-0 z-40 flex flex-wrap items-center justify-center gap-x-4 gap-y-2 border-b border-warning-fg/20 bg-warning-subtle px-4 py-2 text-sm text-warning-fg motion-safe:animate-step-in"
    >
      <p data-testid="impersonation-banner-text">
        <span data-testid="impersonation-banner-title" className="font-semibold">
          {t('impersonation.banner.title')}
        </span>{' '}
        {/* <bdi>: a Latin name stays whole inside the Arabic sentence. */}
        <span data-testid="impersonation-banner-who">
          {t('impersonation.banner.who')} <bdi data-testid="impersonation-banner-name">{me.display_name}</bdi>
        </span>
      </p>
      <Button testId="impersonation-banner-stop" variant="secondary" size="sm" loading={stop.isPending} onClick={() => stop.mutate(me.id)}>
        {t('impersonation.stop')}
      </Button>
    </div>
  )
}

/** The root route's layout: every page sits under the banner (shown only while impersonating). */
export function RootLayout() {
  return (
    <>
      <ImpersonationBanner />
      <PreferencesSync />
      <Outlet />
    </>
  )
}
