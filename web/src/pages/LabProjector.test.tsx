import { screen, waitFor } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Projection } from '../workspace/lab-live-api'

stubDesktopViewport()

// The live lab's projector (UX10-T04): counts only, an unreleased exercise
// without its title, the waiting requests and the message; the read failing.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const NOW = '2026-12-01T09:30:00Z'
const PROJECTION: Projection = {
  lab_id: 'l1',
  title: 'TP2 — Index',
  state: 'open',
  started_at: '2026-12-01T09:00:00Z',
  room: 33,
  exercises: [
    { id: 'e1', position: 0, released_at: '2026-12-01T09:00:00Z', title: 'Créer l’index', answered: 29 },
    { id: 'e2', position: 1, released_at: null, title: null, answered: 0 },
  ],
  help_waiting: 2,
  message: { text: 'Pause de 5 minutes', at: NOW, until: NOW },
  server_time: NOW,
}

function backend(p: Projection | 'fail') {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/labs/l1/projection': () => (p === 'fail' ? apiError(500, 'internal') : json(200, p)),
    },
  })
}

test('the projector shows each exercise handed in over the room, the requests waiting and the message; an unreleased title stays hidden', async () => {
  backend(PROJECTION)
  const r = renderApp('/workspace/org-a/classes/k/labs/l1/projector')
  await waitFor(() => expect(screen.getByTestId('lab-projector-title')).toHaveTextContent('TP2 — Index'))
  expect(screen.getByTestId('lab-projector-live')).toHaveTextContent('En direct')
  expect(screen.getByTestId('lab-projector-room')).toHaveTextContent('33 présents à l’appel')
  expect(screen.getByTestId('lab-projector-ex-e1-figure')).toHaveTextContent('29 / 33')
  expect(screen.getByTestId('lab-projector-ex-e1-bar')).toHaveAttribute('aria-valuenow', '88')
  expect(screen.getByTestId('lab-projector-ex-e1-title')).toHaveTextContent('Créer l’index')
  expect(screen.getByTestId('lab-projector-ex-e2-title')).toHaveTextContent('Les étudiants ne le voient pas encore')
  expect(screen.queryByTestId('lab-projector-ex-e2-bar')).not.toBeInTheDocument()
  expect(screen.getByTestId('lab-projector-help')).toHaveTextContent('2 demandes d’aide en attente')
  expect(screen.getByTestId('lab-projector-message')).toHaveTextContent('Pause de 5 minutes')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a lab that is over says so; a failed read can be tried again', async () => {
  backend({ ...PROJECTION, state: 'closed', help_waiting: 0, message: null })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1/projector')
  expect(await screen.findByTestId('lab-projector-ended')).toHaveTextContent('Ce TP est terminé')
  expect(screen.queryByTestId('lab-projector-live')).not.toBeInTheDocument()
  r.unmount()
  backend('fail')
  renderApp('/workspace/org-a/classes/k/labs/l1/projector')
  await waitFor(() => expect(screen.getByTestId('lab-projector-failed')).toBeInTheDocument(), { timeout: 8_000 })
  expect(screen.getByTestId('lab-projector-retry')).toBeInTheDocument()
})
