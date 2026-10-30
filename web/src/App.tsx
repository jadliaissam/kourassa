import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { I18nProvider } from './i18n/I18nProvider'
import { TimeZoneProvider } from './i18n/TimeZoneProvider'
import type { AppInstance } from './router'

export function App({ app }: { app: AppInstance }) {
  return (
    <I18nProvider>
      <TimeZoneProvider>
        <QueryClientProvider client={app.queryClient}>
          <RouterProvider router={app.router} />
        </QueryClientProvider>
      </TimeZoneProvider>
    </I18nProvider>
  )
}
