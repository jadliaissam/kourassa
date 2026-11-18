import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { ToastProvider } from '../ui/ToastProvider'

/** The app's toast viewport, with its translated dismiss label. */
export function AppToasts({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  return (
    <ToastProvider testId="toasts" dismissLabel={t('toast.dismiss')} regionLabel={t('toast.region')}>
      {children}
    </ToastProvider>
  )
}
