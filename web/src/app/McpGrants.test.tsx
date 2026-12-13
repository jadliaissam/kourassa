import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import { mcpServerUrl, type McpGrant } from './mcp-api'

stubDesktopViewport()

// The professor's "Assistants IA connectés" card on /account (MCP-T04).

const GRANT: McpGrant = {
  id: 'g1',
  provider: { id: 'p1', name: 'Claude', logo_url: null },
  client: { name: 'Claude Desktop', kind: 'cimd', verified: true },
  org: { id: 'org-a', name: 'ENSAM Casablanca' },
  scopes: ['kourassa.read'],
  created_at: '2026-12-01T10:00:00Z',
  last_used_at: null,
}

function backend(grants: () => McpGrant[], routes: NonNullable<Parameters<typeof fakeApi>[0]>['routes'] = {}) {
  return fakeApi({
    account: { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: true },
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/me/calendar/feed': () => json(200, { feed: null }),
      'GET /app/ai/keys': () => json(200, { keys: [] }),
      'GET /app/mcp/grants': () => json(200, { grants: grants() }),
      ...routes,
    },
  })
}

afterEach(() => vi.restoreAllMocks())

test('mcpServerUrl is the origin and /mcp', () => {
  expect(mcpServerUrl('https://kourassa.online')).toBe('https://kourassa.online/mcp')
  expect(mcpServerUrl('https://kourassa.online/')).toBe('https://kourassa.online/mcp')
})

test('no assistant: how to connect, with the address to copy', async () => {
  const writeText = vi.fn(() => Promise.resolve())
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  backend(() => [])
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-mcp-empty-text')).toHaveTextContent("Aucun assistant IA n'est connecté")
  expect(screen.getByTestId('account-mcp-empty-url')).toHaveValue(`${window.location.origin}/mcp`)
  fireEvent.click(screen.getByTestId('account-mcp-empty-copy'))
  await waitFor(() => expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/mcp`))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a connected assistant lists its provider, client, org and access; Déconnecter asks, then revokes', async () => {
  let grants = [GRANT, { ...GRANT, id: 'g2', scopes: ['kourassa.read', 'kourassa.write'], last_used_at: '2026-12-12T10:00:00Z' }]
  const api = backend(() => grants, {
    'DELETE /app/mcp/grants/g1': () => {
      grants = grants.filter((g) => g.id !== 'g1')
      return new Response(null, { status: 204 })
    },
  })
  const { container } = renderApp('/account')
  const row = await screen.findByTestId('account-mcp-grant-g1')
  expect(within(row).getByTestId('account-mcp-grant-g1-provider')).toHaveTextContent('Claude')
  expect(within(row).getByTestId('account-mcp-grant-g1-client-name')).toHaveTextContent('Claude Desktop')
  expect(within(row).getByTestId('account-mcp-grant-g1-scope')).toHaveTextContent('Lecture seule')
  expect(within(row).getByTestId('account-mcp-grant-g1-meta')).toHaveTextContent('ENSAM Casablanca')
  expect(within(row).getByTestId('account-mcp-grant-g1-meta')).toHaveTextContent('jamais')
  expect(screen.getByTestId('account-mcp-grant-g2-scope')).toHaveTextContent('Lecture et écriture')
  expect(screen.getByTestId('account-mcp-how-url')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('account-mcp-grant-g1-revoke'))
  expect(await screen.findByTestId('account-mcp-confirm-message')).toHaveTextContent('Claude Desktop')
  expect(api.calls('DELETE /app/mcp/grants/g1')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('account-mcp-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('account-mcp-grant-g1')).toBeNull())
  expect(api.calls('DELETE /app/mcp/grants/g1')).toHaveLength(1)
  expect(screen.getByTestId('account-mcp-grant-g2')).toBeInTheDocument()
})
