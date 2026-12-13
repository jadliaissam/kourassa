import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { McpAlert, McpProvider, McpSettings, ProfessorLoad, ProfessorUsage, UsageDashboard } from '../admin/mcp-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The admin's AI connector screens (MCP-T04): /admin/mcp's four tabs, the
// sidebar's alert count and a professor's MCP page.

const LIMITS = { calls_per_minute: 60, calls_per_day: 2000, writes_per_hour: 120 }

function prof(id: string, over: Partial<ProfessorLoad> = {}): ProfessorLoad {
  return {
    id,
    name: `Prof ${id}`,
    alt_name: '',
    email: `${id}@univ.test`,
    orgs: [{ id: 'org-a', name: 'UH2' }],
    calls_today: 100,
    quota_percent: 5,
    refused_today: 0,
    writes_hour: 0,
    calls_range: 300,
    limits: { effective: LIMITS, overridden: false, enabled: true },
    last_call_at: '2026-12-13T10:00:00Z',
    providers: [{ id: 'claude', name: 'Claude' }],
    ...over,
  }
}

function usage(over: Partial<UsageDashboard> = {}): UsageDashboard {
  return {
    from: '2026-12-07',
    to: '2026-12-13',
    timezone: 'Africa/Casablanca',
    totals: { calls: 4321, writes: 0, errors: 3, refused: 12, active_professors: 3, connected_professors: 5, active_grants: 6 },
    hourly_from: '2026-12-07',
    hourly_to: '2026-12-13',
    hourly: [
      { hour: '2026-12-13T09:00:00Z', calls: 40, writes: 0, errors: 0, refused: 2 },
      { hour: '2026-12-13T10:00:00Z', calls: 15, writes: 0, errors: 1, refused: 0 },
    ],
    daily: [{ day: '2026-12-13', calls: 55, writes: 0, errors: 1, refused: 2 }],
    providers: [{ id: 'claude', name: 'Claude', professors: 3, calls: 4000, writes: 0, errors: 3, refused: 12 }],
    professors: [
      prof('p1', { calls_today: 2100, quota_percent: 105, refused_today: 12 }),
      prof('p2', { calls_today: 1700, quota_percent: 85, limits: { effective: LIMITS, overridden: true, enabled: true } }),
      prof('p3', { calls_today: 10, quota_percent: 0.5, limits: { effective: LIMITS, overridden: false, enabled: false } }),
    ],
    next_cursor: null,
    ...over,
  }
}

function alert(id: string, read: boolean, over: Partial<McpAlert> = {}): McpAlert {
  return {
    id,
    kind: 'reached',
    limit: 'day',
    limit_value: 2000,
    window_start: '2026-12-13T00:00:00Z',
    created_at: `2026-12-13T1${id.slice(-1)}:00:00Z`,
    read_at: read ? '2026-12-13T12:00:00Z' : null,
    professor: { id: 'p1', name: 'Prof p1', alt_name: '' },
    ...over,
  }
}

const SETTINGS: McpSettings = {
  enabled: true,
  ...LIMITS,
  alerts_enabled: true,
  alert_warn_percent: 80,
  alert_email: true,
  global_capacity_per_day: null,
  alert_warning: true,
  alert_repeated_email: true,
  alert_capacity_email: true,
  effective_capacity_per_day: 50000,
  updated_at: '2026-12-01T10:00:00Z',
}

function provider(id: string, over: Partial<McpProvider> = {}): McpProvider {
  return {
    id,
    name: id === 'claude' ? 'Claude' : 'Outils locaux',
    logo_url: null,
    enabled: true,
    matches: [{ kind: 'redirect_host', value: id === 'claude' ? 'claude.ai' : 'localhost' }],
    professors: 2,
    created_at: '2026-12-01T10:00:00Z',
    updated_at: '2026-12-01T10:00:00Z',
    ...over,
  }
}

function body(init: RequestInit | undefined) {
  return JSON.parse(String(init?.body)) as Record<string, unknown>
}

beforeEach(() => stubDesktopViewport())

test('usage: totals, the hourly chart, providers and professors by load with their quota colours', async () => {
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/mcp/usage': (_i, url) =>
        url?.searchParams.get('cursor') === 'c2'
          ? json(200, usage({ professors: [prof('p4', { calls_today: 1, quota_percent: 0 })], next_cursor: null }))
          : json(200, usage({ next_cursor: 'c2' })),
      'GET /app/admin/mcp/alerts/count': () => json(200, { unread: 3 }),
    },
  })
  renderApp('/admin/mcp')
  await screen.findByTestId('mcp-usage-professors-table')

  expect(screen.getByTestId('mcp-tabs-tab-usage')).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByTestId('mcp-usage-total-calls')).toHaveTextContent(/4\s?321/)
  expect(screen.getByTestId('mcp-usage-total-refused')).toHaveTextContent('12')
  expect(screen.getByTestId('mcp-usage-chart-hourly')).toBeInTheDocument()
  expect(screen.queryByTestId('mcp-usage-chart-daily')).toBeNull()
  expect(screen.getByTestId('mcp-usage-provider-claude-name')).toHaveTextContent('Claude')

  // The default range: the last 7 Casablanca days.
  const first = new URL(String(api.calls('GET /app/admin/mcp/usage')[0]![0]), 'http://localhost')
  expect(first.searchParams.get('limit')).toBe('50')
  const from = screen.getByTestId('mcp-usage-from') as HTMLInputElement
  const to = screen.getByTestId('mcp-usage-to') as HTMLInputElement
  expect(first.searchParams.get('from')).toBe(from.value)
  expect(first.searchParams.get('to')).toBe(to.value)

  expect(screen.getByTestId('mcp-prof-p1-quota')).toHaveAttribute('data-tone', 'danger')
  expect(screen.getByTestId('mcp-prof-p2-quota')).toHaveAttribute('data-tone', 'warning')
  expect(screen.getByTestId('mcp-prof-p3-quota')).toHaveAttribute('data-tone', 'ok')
  expect(screen.getByTestId('mcp-prof-p2-custom')).toHaveTextContent('Limite personnalisée')
  expect(screen.queryByTestId('mcp-prof-p1-custom')).toBeNull()
  expect(screen.getByTestId('mcp-prof-p3-off')).toBeInTheDocument()
  expect(screen.getByTestId('mcp-prof-p1-link')).toHaveAttribute('href', '/admin/professors/p1/mcp')

  // The sidebar's entry counts the unread alerts.
  expect(await screen.findByTestId('admin-shell-rail-item-mcp-badge')).toHaveTextContent('3')
  expect(screen.getByTestId('mcp-tabs-tab-alerts-badge')).toHaveTextContent('3')

  fireEvent.click(screen.getByTestId('mcp-usage-load-more'))
  await screen.findByTestId('mcp-prof-p4-quota')
  expect(screen.queryByTestId('mcp-usage-load-more')).toBeNull()

  expectEveryElementHasTestId(screen.getByTestId('admin-shell'))
  expectNoDuplicateTestIds(document.body)
})

test('usage: a range over 14 days draws days, one over 31 is refused before asking', async () => {
  const api = fakeApi({
    account: ADMIN,
    routes: { 'GET /app/admin/mcp/usage': (_i, url) => json(200, usage({ from: url!.searchParams.get('from')!, to: url!.searchParams.get('to')! })) },
  })
  renderApp('/admin/mcp')
  await screen.findByTestId('mcp-usage-chart-hourly')

  const to = (screen.getByTestId('mcp-usage-to') as HTMLInputElement).value
  const shift = (days: number) => new Date(Date.parse(`${to}T00:00:00Z`) - days * 86_400_000).toISOString().slice(0, 10)
  fireEvent.change(screen.getByTestId('mcp-usage-from'), { target: { value: shift(20) } })
  expect(await screen.findByTestId('mcp-usage-chart-daily')).toBeInTheDocument()

  const asked = api.calls('GET /app/admin/mcp/usage').length
  fireEvent.change(screen.getByTestId('mcp-usage-from'), { target: { value: shift(40) } })
  expect(await screen.findByTestId('mcp-usage-range-error')).toHaveTextContent('31')
  expect(api.calls('GET /app/admin/mcp/usage')).toHaveLength(asked)
})

test('alerts: unread first, filtered, marked read one by one or all at once', async () => {
  let alerts = [alert('a1', true), alert('a2', false), alert('a3', false, { kind: 'global_capacity', limit: 'capacity_day', professor: null })]
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/mcp/alerts': (_i, url) =>
        json(200, { alerts: url?.searchParams.get('unread') === '1' ? alerts.filter((a) => !a.read_at) : alerts, next_cursor: null }),
      'GET /app/admin/mcp/alerts/count': () => json(200, { unread: alerts.filter((a) => !a.read_at).length }),
      'POST /app/admin/mcp/alerts/read': (init) => {
        const b = body(init)
        alerts = alerts.map((a) => (b.all || (b.ids as string[]).includes(a.id) ? { ...a, read_at: '2026-12-13T13:00:00Z' } : a))
        return json(200, { marked: 1 })
      },
    },
  })
  renderApp('/admin/mcp?tab=alerts')
  const list = await screen.findByTestId('mcp-alerts-list')
  expect(within(list).getAllByRole('listitem').map((li) => li.dataset.testid)).toEqual(['mcp-alert-a2', 'mcp-alert-a3', 'mcp-alert-a1'])
  expect(screen.getByTestId('mcp-alert-a2')).toHaveAttribute('data-unread', 'true')
  expect(screen.getByTestId('mcp-alert-a2-professor')).toHaveAttribute('href', '/admin/professors/p1/mcp')
  expect(screen.getByTestId('mcp-alert-a3-global')).toBeInTheDocument()
  expect(screen.queryByTestId('mcp-alert-a1-read')).toBeNull()

  fireEvent.click(screen.getByTestId('mcp-alerts-unread'))
  await waitFor(() => expect(screen.queryByTestId('mcp-alert-a1')).toBeNull())

  fireEvent.click(await screen.findByTestId('mcp-alert-a2-read'))
  await waitFor(() => expect(screen.queryByTestId('mcp-alert-a2')).toBeNull())
  expect(body(api.calls('POST /app/admin/mcp/alerts/read')[0]![1])).toEqual({ ids: ['a2'] })
  await waitFor(() => expect(screen.getByTestId('admin-shell-rail-item-mcp-badge')).toHaveTextContent('1'))

  fireEvent.click(screen.getByTestId('mcp-alerts-read-all'))
  expect(await screen.findByTestId('mcp-alerts-empty')).toBeInTheDocument()
  expect(body(api.calls('POST /app/admin/mcp/alerts/read')[1]![1])).toEqual({ all: true })
  await waitFor(() => expect(screen.queryByTestId('admin-shell-rail-item-mcp-badge')).toBeNull())
})

test('settings: turning the connector off asks first; the limits save', async () => {
  let saved = SETTINGS
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/mcp/settings': () => json(200, { settings: saved }),
      'PUT /app/admin/mcp/settings': (init) => {
        saved = { ...saved, ...(body(init) as Partial<McpSettings>) }
        return json(200, { settings: saved })
      },
    },
  })
  renderApp('/admin/mcp?tab=settings')
  const kill = await screen.findByTestId('mcp-kill-switch')
  expect(kill).toBeChecked()
  expect(screen.getByTestId('mcp-settings-effective')).toHaveTextContent(/50\s?000/)

  fireEvent.click(kill)
  expect(await screen.findByTestId('mcp-kill-confirm')).toBeInTheDocument()
  expect(api.calls('PUT /app/admin/mcp/settings')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('mcp-kill-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('mcp-kill-switch')).not.toBeChecked())
  expect(body(api.calls('PUT /app/admin/mcp/settings')[0]![1])).toMatchObject({ enabled: false, calls_per_day: 2000 })
  expect(body(api.calls('PUT /app/admin/mcp/settings')[0]![1])).not.toHaveProperty('effective_capacity_per_day')

  // Turning it back on needs no confirmation.
  fireEvent.click(screen.getByTestId('mcp-kill-switch'))
  await waitFor(() => expect(screen.getByTestId('mcp-kill-switch')).toBeChecked())
  expect(screen.getByTestId('mcp-kill-confirm')).not.toHaveAttribute('open')

  fireEvent.change(screen.getByTestId('mcp-settings-calls-per-day'), { target: { value: '3000' } })
  fireEvent.click(screen.getByTestId('mcp-settings-save'))
  await waitFor(() => expect(api.calls('PUT /app/admin/mcp/settings')).toHaveLength(3))
  expect(body(api.calls('PUT /app/admin/mcp/settings')[2]![1])).toMatchObject({ enabled: true, calls_per_day: 3000, global_capacity_per_day: null })

  expectNoDuplicateTestIds(document.body)
})

test('providers: switching one off warns, a provider with connections cannot be deleted', async () => {
  let providers = [provider('claude'), provider('local', { enabled: false, professors: 0 })]
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/mcp/providers': () => json(200, { providers }),
      'PUT /app/admin/mcp/providers/*': (init, url) => {
        const id = url!.pathname.split('/').pop()!
        providers = providers.map((p) => (p.id === id ? { ...p, ...(body(init) as Partial<McpProvider>) } : p))
        return json(200, { provider: providers.find((p) => p.id === id) })
      },
      'DELETE /app/admin/mcp/providers/claude': () => apiError(409, 'provider_has_grants'),
    },
  })
  renderApp('/admin/mcp?tab=providers')
  await screen.findByTestId('mcp-provider-claude')

  // On: straight away.
  fireEvent.click(screen.getByTestId('mcp-provider-local-enabled'))
  await waitFor(() => expect(screen.getByTestId('mcp-provider-local-enabled')).toBeChecked())
  expect(body(api.calls('PUT /app/admin/mcp/providers/local')[0]![1])).toMatchObject({ enabled: true, name: 'Outils locaux' })

  // Off: after a warning that connections are revoked.
  fireEvent.click(screen.getByTestId('mcp-provider-claude-enabled'))
  expect(await screen.findByTestId('mcp-provider-off-confirm')).toBeInTheDocument()
  expect(api.calls('PUT /app/admin/mcp/providers/claude')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('mcp-provider-off-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('mcp-provider-claude-enabled')).not.toBeChecked())

  fireEvent.click(screen.getByTestId('mcp-provider-claude-delete'))
  fireEvent.click(await screen.findByTestId('mcp-provider-delete-confirm-submit'))
  expect(await screen.findByTestId('mcp-provider-delete-confirm-error')).toHaveTextContent(/désactivez-le plutôt/i)
  expect(screen.getByTestId('mcp-provider-delete-confirm-submit')).toBeDisabled()
})

function professorUsage(over: Partial<ProfessorUsage> = {}): ProfessorUsage {
  return {
    professor: { id: 'p1', name: 'Prof p1', alt_name: '', email: 'p1@univ.test' },
    days: 30,
    from: '2026-11-14',
    to: '2026-12-13',
    timezone: 'Africa/Casablanca',
    totals: { calls: 900, writes: 0, errors: 1, refused: 2 },
    daily: [{ day: '2026-12-13', calls: 120, writes: 0, errors: 0, refused: 2 }],
    tools: [{ tool: 'list_classes', calls: 600, writes: 0, errors: 0, refused: 0 }],
    calls_today: 1700,
    quota_percent: 85,
    refused_today: 2,
    writes_hour: 0,
    grants: [
      {
        id: 'g1',
        provider: { id: 'claude', name: 'Claude', logo_url: null },
        client: { name: 'Claude', kind: 'cimd', verified: true },
        org: { id: 'org-a', name: 'UH2' },
        scopes: ['kourassa.read'],
        created_at: '2026-12-01T10:00:00Z',
        last_used_at: '2026-12-13T10:00:00Z',
        revoked_at: null,
        revoked_reason: null,
      },
    ],
    limits: {
      override: { enabled: null, calls_per_minute: null, calls_per_day: null, writes_per_hour: null, note: null },
      global: LIMITS,
      effective: LIMITS,
      enabled: true,
    },
    overridden: false,
    ...over,
  }
}

test("a professor's page: usage, revoking a connection and their own limits", async () => {
  let current = professorUsage()
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/professors/p1/mcp-usage': () => json(200, current),
      'POST /app/admin/professors/p1/mcp-grants/g1/revoke': () => {
        current = { ...current, grants: current.grants.map((g) => ({ ...g, revoked_at: '2026-12-13T12:00:00Z', revoked_reason: 'admin' })) }
        return new Response(null, { status: 204 })
      },
      'PUT /app/admin/professors/p1/mcp-limits': (init) => {
        const b = body(init) as unknown as ProfessorUsage['limits']['override']
        current = { ...current, overridden: true, limits: { ...current.limits, override: { ...b, updated_at: '2026-12-13T12:05:00Z' }, effective: { ...LIMITS, calls_per_day: b.calls_per_day ?? 2000 } } }
        return json(200, current.limits)
      },
      'DELETE /app/admin/professors/p1/mcp-limits': () => {
        current = { ...current, overridden: false, limits: professorUsage().limits }
        return json(200, current.limits)
      },
    },
  })
  renderApp('/admin/professors/p1/mcp')
  await screen.findByTestId('mcp-prof')
  expect(screen.getByTestId('mcp-prof-back')).toHaveAttribute('href', '/admin/mcp')
  expect(screen.getByTestId('mcp-prof-account')).toHaveAttribute('href', '/admin/professors/p1')
  expect(screen.getByTestId('mcp-prof-tool-list-classes')).toHaveTextContent('list_classes')
  expect(screen.getByTestId('mcp-limits-reset')).toBeDisabled()

  fireEvent.click(screen.getByTestId('mcp-prof-grant-g1-revoke'))
  fireEvent.click(await screen.findByTestId('mcp-prof-revoke-confirm-submit'))
  expect(await screen.findByTestId('mcp-prof-grant-g1-revoked')).toBeInTheDocument()
  expect(screen.queryByTestId('mcp-prof-grant-g1-revoke')).toBeNull()

  // Empty fields inherit; a number overrides.
  fireEvent.change(screen.getByTestId('mcp-limits-calls-per-day'), { target: { value: '5000' } })
  fireEvent.change(screen.getByTestId('mcp-limits-note'), { target: { value: 'Pilote' } })
  fireEvent.click(screen.getByTestId('mcp-limits-save'))
  await waitFor(() => expect(api.calls('PUT /app/admin/professors/p1/mcp-limits')).toHaveLength(1))
  expect(body(api.calls('PUT /app/admin/professors/p1/mcp-limits')[0]![1])).toEqual({
    enabled: null,
    calls_per_minute: null,
    calls_per_day: 5000,
    writes_per_hour: null,
    note: 'Pilote',
  })
  await waitFor(() => expect(screen.getByTestId('mcp-limits-reset')).toBeEnabled())
  expect(screen.getByTestId('mcp-prof-custom')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('mcp-limits-reset'))
  await waitFor(() => expect(api.calls('DELETE /app/admin/professors/p1/mcp-limits')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId('mcp-prof-custom')).toBeNull())
  expect(screen.getByTestId('mcp-limits-calls-per-day')).toHaveValue('')

  expectEveryElementHasTestId(screen.getByTestId('admin-shell'))
  expectNoDuplicateTestIds(document.body)
})
