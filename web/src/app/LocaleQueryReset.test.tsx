import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { useI18n } from '../i18n/i18n-context'
import { LocaleQueryReset } from './LocaleQueryReset'

let calls = 0

function Probe() {
  const { locale, setLocale } = useI18n()
  const list = useQuery({ queryKey: ['members'], queryFn: () => Promise.resolve(`fetch-${++calls}`) })
  return (
    <>
      <button data-testid="switch" onClick={() => setLocale(locale === 'fr' ? 'ar' : 'fr')} />
      <span data-testid="data">{list.data ?? 'loading'}</span>
    </>
  )
}

function setup() {
  calls = 0
  const qc = new QueryClient()
  qc.setQueryData(['me'], { id: 'a1' })
  const reset = vi.spyOn(qc, 'resetQueries')
  render(
    <I18nProvider initialLocale="fr">
      <QueryClientProvider client={qc}>
        <LocaleQueryReset />
        <Probe />
      </QueryClientProvider>
    </I18nProvider>,
  )
  return { qc, reset }
}

test('a language switch resets the queries (the server picks names per language) but not the account', async () => {
  const { qc, reset } = setup()
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-1'))
  expect(reset).not.toHaveBeenCalled() // mounting is not a switch
  act(() => screen.getByTestId('switch').click())
  await waitFor(() => expect(screen.getByTestId('data')).toHaveTextContent('fetch-2'))
  expect(reset).toHaveBeenCalledTimes(1)
  expect(qc.getQueryData(['me'])).toEqual({ id: 'a1' })
})
