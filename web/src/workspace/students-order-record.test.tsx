import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { fakeApi, json } from '../test/fakeApi'
import { NO_FILTERS, useStudentsList } from './students-api'
import { readStudentsOrder } from './students-order'

// The list records the page on show for the profile's arrows.
test('the students list records its page, request and cursors', async () => {
  sessionStorage.clear()
  fakeApi({
    routes: {
      'GET /app/classes/k/students': () => json(200, { students: [{ id: 'a' }, { id: 'b' }], next: 'c2', total: 12, from: 1, counts: {}, groups: [], has_roster: false, risk_enabled: false, capped: false }),
    },
  })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const request = { filters: NO_FILTERS, sort: { key: 'name', direction: 'asc' } as const }
  renderHook(() => useStudentsList('k', request), { wrapper })
  await waitFor(() => expect(readStudentsOrder('k')).not.toBeNull())
  expect(readStudentsOrder('k')).toMatchObject({ ids: ['a', 'b'], page: 1, cursors: [''], from: 1, total: 12, next: 'c2', params: { sort: 'name', dir: 'asc' } })
})
