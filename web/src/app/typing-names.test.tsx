import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { I18nProvider } from '../i18n/I18nProvider'
import { useTypingNames } from './chat-hooks'
import { clearTyping, noteTyping } from './chat-live'

afterEach(() => clearTyping())

const names = (locale: 'fr' | 'ar') =>
  renderHook(() => useTypingNames('ch1'), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <I18nProvider initialLocale={locale}>
        <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
      </I18nProvider>
    ),
  }).result.current

test('a typing frame carries both names; the Arabic interface shows the Arabic one when present, else the Latin one', () => {
  noteTyping('ch1', 'a', 'Amina Benali', Date.now(), 'أمينة بنعلي')
  noteTyping('ch1', 'b', 'Youssef Alaoui', Date.now(), null)
  expect(names('ar')).toEqual(['أمينة بنعلي', 'Youssef Alaoui'])
  expect(names('fr')).toEqual(['Amina Benali', 'Youssef Alaoui'])
})
