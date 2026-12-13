import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { I18nProvider } from './i18n/I18nProvider'
import { AccountTimeZone } from './app/AccountTimeZone'
import { AppToasts } from './app/AppToasts'
import { AppVersion } from './app/AppVersion'
import { LocaleQueryReset } from './app/LocaleQueryReset'
import { RealtimeProvider } from './realtime/RealtimeProvider'
import type { AppInstance } from './router'

export function App({ app }: { app: AppInstance }) {
  return (
    <I18nProvider>
      <QueryClientProvider client={app.queryClient}>
        {/* Dates in the account's org zone (M7-T09); signed out, the default. */}
        <AccountTimeZone>
          <RealtimeProvider socket={app.socket}>
            {/* Inside the provider: a language switch reconnects the socket. */}
            <LocaleQueryReset />
            <AppToasts>
              <RouterProvider router={app.router} />
            </AppToasts>
            <AppVersion />
          </RealtimeProvider>
        </AccountTimeZone>
      </QueryClientProvider>
    </I18nProvider>
  )
}
