import { QueryClient } from '@tanstack/react-query'
import { fakeApi, json } from '../test/fakeApi'
import { acceptReadyDrafts, discardAllDrafts, draftsWithCountsQuery, regenerateDraft } from './ai-drafts-api'

// The draft review calls (UX7-T05s): the status filter and counts, the
// regeneration, the bulk accept and the bulk discard.

const COUNTS = { ready: 2, review: 1, duplicate: 0, off_source: 1 }

test('the list asks for one status and returns the drafts with the counts per status', async () => {
  const api = fakeApi({ routes: { 'GET /app/courses/c1/ai/drafts': () => json(200, { drafts: [], counts: COUNTS }) } })
  const qc = new QueryClient()
  const res = await qc.fetchQuery(draftsWithCountsQuery('c1', 'review'))
  expect(res).toEqual({ drafts: [], counts: COUNTS })
  expect(api.fetchMock.mock.calls[0]?.[0]).toBe('/app/courses/c1/ai/drafts?status=review')
  await qc.fetchQuery(draftsWithCountsQuery('c1'))
  expect(api.fetchMock.mock.calls[1]?.[0]).toBe('/app/courses/c1/ai/drafts')
})

test('regenerate, accept the ready ones and discard all call the new routes and refresh the drafts', async () => {
  const api = fakeApi({
    routes: {
      'POST /app/courses/c1/ai/drafts/d1/regenerate': () => json(202, { id: 'r1', status: 'queued' }),
      'POST /app/courses/c1/ai/drafts/accept-ready': () => json(200, { accepted: 3, failed: ['d9'] }),
      'DELETE /app/courses/c1/ai/drafts': () => json(200, { discarded: 4 }),
    },
  })
  const qc = new QueryClient()
  const spy = vi.spyOn(qc, 'invalidateQueries')
  expect(await regenerateDraft(qc, 'c1', 'd1')).toEqual({ id: 'r1', status: 'queued' })
  expect(await acceptReadyDrafts(qc, 'c1')).toEqual({ accepted: 3, failed: ['d9'] })
  expect(await discardAllDrafts(qc, 'c1', 'g 1')).toEqual({ discarded: 4 })
  expect(api.fetchMock.mock.calls.map(([i, init]) => `${init?.method} ${i}`)).toEqual([
    'POST /app/courses/c1/ai/drafts/d1/regenerate',
    'POST /app/courses/c1/ai/drafts/accept-ready',
    'DELETE /app/courses/c1/ai/drafts?generation=g%201',
  ])
  expect(spy).toHaveBeenCalledWith({ queryKey: ['ai', 'drafts', 'c1'] })
})
