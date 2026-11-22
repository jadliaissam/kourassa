import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { fakeApi, json } from '../test/fakeApi'
import { NO_FILTERS, useStudentsFeed, useStudentsList } from './students-api'
import { neighbour, readStudentsOrder } from './students-order'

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

// The phone list loads pages by cursor and records the whole block it holds: the arrows walk it, and past either end read the page beside it.
test('the phone feed records its loaded block: the arrows are right inside it and across its edges', async () => {
  sessionStorage.clear()
  const all = Array.from({ length: 70 }, (_, i) => `s${String(i).padStart(2, '0')}`)
  fakeApi({
    routes: {
      'GET /app/classes/k/students': (_init, url) => {
        const start = url.searchParams.get('cursor') ? Number(atob(url.searchParams.get('cursor')!)) : 0
        const limit = Number(url.searchParams.get('limit'))
        const end = Math.min(start + limit, all.length)
        return json(200, {
          students: all.slice(start, end).map((id) => ({ id })), next: end < all.length ? btoa(String(end)) : '', total: all.length, from: start + 1,
          counts: {}, groups: [], has_roster: false, risk_enabled: false, capped: false,
        })
      },
    },
  })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const request = { filters: NO_FILTERS, sort: { key: 'name', direction: 'asc' } as const }
  const { result } = renderHook(() => useStudentsFeed('k', request), { wrapper })
  await waitFor(() => expect(result.current.rows).toHaveLength(20))
  act(() => result.current.loadMore())
  await waitFor(() => expect(result.current.rows).toHaveLength(40))
  await waitFor(() => expect(readStudentsOrder('k')).toMatchObject({ page: 2, firstPage: 1, from: 1, total: 70, next: btoa('40'), cursors: ['', btoa('20')] }))
  expect(readStudentsOrder('k')!.ids).toHaveLength(40)
  // Inside the block, across the page boundary of the feed: no request.
  expect(await neighbour(qc, 'k', 's19', 1)).toBe('s20')
  expect(await neighbour(qc, 'k', 's20', -1)).toBe('s19')
  // Before the block: nothing.
  expect(await neighbour(qc, 'k', 's00', -1)).toBeNull()
  // Past the block: the next page is read; going back from it lands on the block's last student, not on a page of the feed.
  expect(await neighbour(qc, 'k', 's39', 1)).toBe('s40')
  expect(readStudentsOrder('k')).toMatchObject({ page: 3, from: 41 })
  expect(readStudentsOrder('k')!.firstPage).toBeUndefined()
  expect(await neighbour(qc, 'k', 's40', -1)).toBe('s39')
  expect(readStudentsOrder('k')).toMatchObject({ page: 2, from: 21 })
  expect(await neighbour(qc, 'k', 's20', -1)).toBe('s19')
})
