import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AuditEntry, Professor } from '../admin/professors-api'
import { zonedDayStart } from '../i18n/format'
import { ADMIN, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const P1: Professor = { id: 'p1', email: 'ali@univ.test', display_name: 'Ali Prof', alt_name: 'علي أستاذ', status: 'active', last_seen_at: null, created_at: '2026-10-01T10:00:00Z' }
const P2: Professor = { id: 'p2', email: 'sara@univ.test', display_name: 'Sara Prof', status: 'disabled', last_seen_at: '2026-10-29T10:00:00Z', created_at: '2026-10-02T10:00:00Z' }

function professorsBackend({ bare = false } = {}) {
  const profs = [structuredClone(P1), structuredClone(P2)]
  const calls: string[] = []
  fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/professors': (_init, url) => {
        calls.push(`list ${url.search}`)
        const q = url.searchParams.get('q') ?? ''
        const status = url.searchParams.get('status') ?? 'all'
        return json(200, { professors: profs.filter((p) => p.email.includes(q) && (status === 'all' || p.status === status)), next: '' })
      },
      'GET /app/admin/professors/*': (_init, url) => {
        const p = profs.find((p) => p.id === url.pathname.split('/').pop())!
        return json(200, {
          professor: p,
          orgs: bare ? [] : [{ org_id: 'org-a', org_name: 'UH2', org_archived: false, status: 'active', since: '2026-10-01T10:00:00Z', org_timezone: 'Africa/Casablanca' }],
          invites: bare ? [] : [{ id: 'inv-1', org_id: 'org-b', org_name: 'UM5', expires_at: '2026-11-06T10:00:00Z', expired: false, org_timezone: 'Africa/Casablanca' }],
        })
      },
      'POST /app/admin/professors/*/deactivate': (_init, url) => {
        const p = profs.find((p) => p.id === url.pathname.split('/')[4])!
        p.status = 'disabled'
        calls.push('deactivate')
        return json(200, { professor: p })
      },
      'POST /app/admin/professors/*/reactivate': (_init, url) => {
        const p = profs.find((p) => p.id === url.pathname.split('/')[4])!
        p.status = 'active'
        calls.push('reactivate')
        return json(200, { professor: p })
      },
      'POST /app/admin/professors/*/password-reset': () => {
        calls.push('reset')
        return new Response(null, { status: 202 })
      },
      'POST /app/admin/orgs/*/invites/*/resend': (_init, url) => {
        calls.push(`resend ${url.pathname}`)
        return json(200, { invite: { id: 'inv-2' } })
      },
    },
  })
  return calls
}

test('the directory searches and filters through the URL', async () => {
  const calls = professorsBackend()
  const { app, container } = renderApp('/admin/professors')
  expect(await screen.findByTestId('professors-email-p1')).toHaveTextContent('ali@univ.test')
  expect(screen.getByTestId('professors-badge-p2')).toHaveTextContent('Désactivé')
  expect(screen.getByTestId('professor-alt-name-p1').tagName).toBe('BDI')
  expect(screen.getByTestId('professor-alt-name-p1')).toHaveTextContent('علي أستاذ')
  expect(screen.queryByTestId('professor-alt-name-p2')).toBeNull()
  expect(screen.getByTestId('admin-shell-rail-item-professors')).toHaveAttribute('aria-current', 'page')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.change(screen.getByTestId('professors-search'), { target: { value: ' sara ' } })
  fireEvent.click(screen.getByTestId('professors-search-submit'))
  await waitFor(() => expect(screen.queryByTestId('professors-email-p1')).not.toBeInTheDocument())
  expect(app.router.state.location.search).toEqual({ q: 'sara' })

  fireEvent.change(screen.getByTestId('professors-status'), { target: { value: 'active' } })
  expect(await screen.findByTestId('professors-empty')).toBeInTheDocument()
  expect(calls.at(-1)).toBe('list ?q=sara&status=active')
})

test('the professor page deactivates (after confirming) and stays; reactivates; sends a reset; resends an invite', async () => {
  const calls = professorsBackend()
  const { app, container } = renderApp('/admin/professors/p1')

  expect(await screen.findByTestId('professor-header-title')).toHaveTextContent('Ali Prof')
  expect(screen.getByTestId('professor-alt-name')).toHaveTextContent('علي أستاذ')
  expect(screen.getByTestId('professor-org-org-a')).toHaveTextContent('UH2')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('professor-deactivate'))
  const dialog = screen.getByTestId('professor-deactivate-confirm')
  expect(calls).not.toContain('deactivate')
  fireEvent.click(within(dialog).getByTestId('professor-deactivate-confirm-submit'))
  expect(await screen.findByTestId('professor-reactivate')).toBeInTheDocument()
  expect(screen.getByTestId('professor-status')).toHaveTextContent('Désactivé')
  expect(screen.getByTestId('professor-reset')).toBeDisabled()
  expect(app.router.state.location.pathname).toBe('/admin/professors/p1')

  fireEvent.click(screen.getByTestId('professor-reactivate'))
  expect(await screen.findByTestId('professor-deactivate')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('professor-reset'))
  expect(await screen.findByText('Lien de réinitialisation envoyé.')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('professor-invite-resend-inv-1'))
  await waitFor(() => expect(calls).toContain('resend /app/admin/orgs/org-b/invites/inv-1/resend'))
  expect(calls.filter((c) => !c.startsWith('list'))).toEqual(['deactivate', 'reactivate', 'reset', 'resend /app/admin/orgs/org-b/invites/inv-1/resend'])
})

test('a professor with no orgs and no invites: empty states, unique testids', async () => {
  professorsBackend({ bare: true })
  const { container } = renderApp('/admin/professors/p1')
  expect(await screen.findByTestId('professor-orgs-none')).toBeInTheDocument()
  expect(screen.getByTestId('professor-invites-none')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('back/forward resets the search box to the URL', async () => {
  professorsBackend()
  const { app } = renderApp('/admin/professors?q=sara')
  expect(await screen.findByTestId('professors-search')).toHaveValue('sara')
  await app.router.navigate({ to: '/admin/professors', search: {} })
  await waitFor(() => expect(screen.getByTestId('professors-search')).toHaveValue(''))
})

describe('audit log', () => {
  const entry = (id: string, action: string): AuditEntry => ({
    id, at: '2026-10-30T10:00:00Z', action, org_id: 'org-a', org_name: 'UH2', actor_id: 'a1', actor_email: 'admin@x.test',
    actor_name: 'Admin', impersonator_id: null, target_type: 'org', target_id: 'abcdef12-0000', meta: { fields: ['name'], reason: 'bad_password', by: '0b6f9a2e-1c3d-4e5f-8a9b-0c1d2e3f4a5b' }, org_timezone: 'Africa/Casablanca',
  })

  function auditBackend() {
    const queries: URLSearchParams[] = []
    fakeApi({
      account: ADMIN,
      routes: {
        'GET /app/admin/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Pacific/Honolulu' }], next: '' }),
        'GET /app/admin/audit': (_init, url) => {
          queries.push(url.searchParams)
          return url.searchParams.get('cursor')
            ? json(200, { entries: [{ ...entry('e2', 'org.created'), org_timezone: 'Pacific/Honolulu' }], next: '' })
            : json(200, { entries: [entry('e1', 'org.updated')], next: 'c1' })
        },
      },
    })
    return queries
  }

  test('filters become the query; more pages load', async () => {
    const queries = auditBackend()
    const { container } = renderApp('/admin/audit')
    expect(await screen.findByTestId('audit-row-action-e1')).toHaveTextContent('org.updated')
    expect(screen.getByTestId('audit-row-meta-e1')).toHaveTextContent('org:abcdef12 fields=["name"] reason=bad_password by=0b6f9a2e')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)

    fireEvent.click(screen.getByTestId('audit-load-more'))
    expect(await screen.findByTestId('audit-row-action-e2')).toHaveTextContent('org.created')
    // Each row in its org's zone (M7-T09): 10:00 UTC is 10:00 in Casablanca, midnight in Honolulu.
    expect(screen.getByTestId('audit-row-at-e1')).toHaveTextContent('30 oct. 2026, 10:00')
    expect(screen.getByTestId('audit-row-at-e2')).toHaveTextContent('30 oct. 2026, 00:00')

    await screen.findByRole('option', { name: 'UH2' })
    fireEvent.change(screen.getByTestId('audit-org'), { target: { value: 'org-a' } })
    fireEvent.change(screen.getByTestId('audit-actor'), { target: { value: ' admin@x.test ' } })
    fireEvent.change(screen.getByTestId('audit-action'), { target: { value: 'invite.' } })
    fireEvent.change(screen.getByTestId('audit-from'), { target: { value: '2026-10-01' } })
    fireEvent.change(screen.getByTestId('audit-to'), { target: { value: '2026-10-31' } })
    fireEvent.click(screen.getByTestId('audit-apply'))
    await waitFor(() => expect(queries.at(-1)!.get('org')).toBe('org-a'))
    const q = queries.at(-1)!
    expect(q.get('actor')).toBe('admin@x.test')
    expect(q.get('action')).toBe('invite.')
    // Days of the chosen org's zone (M7-T09: its rows are shown in it); the "to" day is included (the next day's start).
    expect(q.get('from')).toBe(zonedDayStart('2026-10-01', 'Pacific/Honolulu')!.toISOString())
    expect(q.get('to')).toBe(zonedDayStart('2026-11-01', 'Pacific/Honolulu')!.toISOString())

    fireEvent.click(screen.getByTestId('audit-clear'))
    await waitFor(() => expect(queries.at(-1)!.get('org')).toBeNull())
  })
})
