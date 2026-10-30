import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Org } from '../admin/orgs-api'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

function org(over: Partial<Org> & Pick<Org, 'id' | 'name' | 'slug'>): Org {
  return {
    timezone: 'Africa/Casablanca',
    locale_default: 'fr',
    upload_max_bytes: null,
    upload_types: null,
    grade_email_enabled: true,
    archived_at: null,
    created_at: '2026-10-30T08:00:00Z',
    ...over,
  }
}

/** An in-memory /app/admin/orgs backend; `calls` records request bodies by route. */
function orgsBackend(initial: Org[], account = ADMIN) {
  const orgs = [...initial]
  const bodies: Record<string, unknown[]> = {}
  const record = (key: string, init: RequestInit | undefined) => {
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    ;(bodies[key] ??= []).push(body)
    return body
  }
  const find = (url: URL) => orgs.find((o) => url.pathname.split('/')[4] === o.id)
  const api = fakeApi({
    account,
    routes: {
      'GET /app/admin/orgs': (_init, url) => {
        const status = url.searchParams.get('status') ?? 'active'
        const rows = orgs.filter((o) => status === 'all' || (status === 'archived') === (o.archived_at !== null))
        return json(200, { orgs: rows, next: '' })
      },
      'POST /app/admin/orgs': (init) => {
        const body = record('create', init) as Pick<Org, 'name' | 'slug' | 'timezone' | 'locale_default'>
        if (orgs.some((o) => o.slug === body.slug)) return apiError(409, 'slug_taken')
        const created = org({ id: `org-${orgs.length + 1}`, ...body })
        orgs.push(created)
        return json(201, { org: created })
      },
      'GET /app/admin/orgs/*': (_init, url) => {
        const o = find(url)
        return o ? json(200, { org: o }) : apiError(404, 'not_found')
      },
      'PUT /app/admin/orgs/*': (init, url) => {
        const o = find(url)!
        Object.assign(o, record('update', init))
        return json(200, { org: o })
      },
      'POST /app/admin/orgs/*/archive': (_init, url) => {
        const o = find(url)!
        o.archived_at = '2026-10-30T09:00:00Z'
        record('archive', undefined)
        return json(200, { org: o })
      },
      'POST /app/admin/orgs/*/unarchive': (_init, url) => {
        const o = find(url)!
        o.archived_at = null
        return json(200, { org: o })
      },
    },
  })
  return { ...api, orgs, bodies }
}

const UH2 = org({ id: 'org-a', name: 'Université Hassan II', slug: 'uh2' })
const OLD = org({ id: 'org-b', name: 'Ancienne école', slug: 'old', archived_at: '2026-01-01T00:00:00Z' })

test('lists the active orgs by default and filters by status', async () => {
  orgsBackend([UH2, OLD])
  const { app, container } = renderApp('/admin/orgs')

  expect(await screen.findByTestId('orgs-link-uh2')).toHaveTextContent('Université Hassan II')
  expect(screen.getByTestId('orgs-badge-uh2')).toHaveTextContent('Actif')
  expect(screen.queryByTestId('orgs-link-old')).not.toBeInTheDocument()
  expect(screen.getByTestId('admin-shell-sidebar-nav-item-orgs')).toHaveAttribute('aria-current', 'page')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.change(screen.getByTestId('orgs-status'), { target: { value: 'archived' } })
  expect(await screen.findByTestId('orgs-link-old')).toBeInTheDocument()
  expect(screen.getByTestId('orgs-badge-old')).toHaveTextContent('Archivé')
  expect(screen.queryByTestId('orgs-link-uh2')).not.toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ status: 'archived' })
})

test('an empty list says so', async () => {
  orgsBackend([])
  renderApp('/admin/orgs')
  expect(await screen.findByTestId('orgs-empty-title')).toHaveTextContent('Aucun établissement')
})

test('creating an org suggests a slug, posts it and goes back to the unfiltered list', async () => {
  const { bodies } = orgsBackend([UH2, OLD])
  const { app } = renderApp('/admin/orgs?status=archived')

  fireEvent.click(await screen.findByTestId('orgs-new'))
  fireEvent.change(screen.getByTestId('org-create-name'), { target: { value: 'Université Mohammed V – Rabat' } })
  expect(screen.getByTestId('org-create-slug')).toHaveValue('universite-mohammed-v-rabat')
  fireEvent.change(screen.getByTestId('org-create-locale'), { target: { value: 'ar' } })
  fireEvent.click(screen.getByTestId('org-create-submit'))

  // Owner rule: after a create, the list without filters.
  expect(await screen.findByTestId('orgs-link-universite-mohammed-v-rabat')).toHaveTextContent('Université Mohammed V – Rabat')
  expect(app.router.state.location.pathname).toBe('/admin/orgs')
  expect(app.router.state.location.search).toEqual({})
  expect(screen.getByTestId('orgs-status')).toHaveValue('active')
  expect(bodies.create).toEqual([
    { name: 'Université Mohammed V – Rabat', slug: 'universite-mohammed-v-rabat', timezone: 'Africa/Casablanca', locale_default: 'ar' },
  ])
  expect(screen.getByText('Établissement créé.')).toBeInTheDocument()
})

test('a taken slug is shown under the slug field and the dialog stays open', async () => {
  orgsBackend([UH2])
  renderApp('/admin/orgs')

  fireEvent.click(await screen.findByTestId('orgs-new'))
  fireEvent.change(screen.getByTestId('org-create-name'), { target: { value: 'Autre' } })
  fireEvent.change(screen.getByTestId('org-create-slug'), { target: { value: 'UH2' } })
  // Once edited by hand, the slug no longer follows the name.
  fireEvent.change(screen.getByTestId('org-create-name'), { target: { value: 'Autre nom' } })
  fireEvent.click(screen.getByTestId('org-create-submit'))

  expect(await screen.findByTestId('org-create-slug-error')).toHaveTextContent('déjà utilisé')
  expect(screen.getByTestId('org-create-slug')).toHaveValue('uh2')
})

test('editing settings saves the whole object, with megabytes and extensions converted', async () => {
  const { bodies } = orgsBackend([UH2])
  const { container } = renderApp('/admin/orgs/org-a')

  await screen.findByTestId('org-form')
  expect(screen.getByTestId('org-save')).toBeDisabled()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.change(screen.getByTestId('org-name'), { target: { value: 'UH2 Casablanca' } })
  fireEvent.change(screen.getByTestId('org-timezone'), { target: { value: 'Europe/Paris' } })
  fireEvent.change(screen.getByTestId('org-upload-max'), { target: { value: '25' } })
  fireEvent.change(screen.getByTestId('org-upload-types'), { target: { value: 'pdf, docx;png' } })
  fireEvent.click(screen.getByTestId('org-grade-email'))
  expect(screen.getByTestId('org-save')).toBeEnabled()
  fireEvent.click(screen.getByTestId('org-save'))

  expect(await screen.findByText('Modifications enregistrées.')).toBeInTheDocument()
  expect(bodies.update).toEqual([
    {
      name: 'UH2 Casablanca',
      slug: 'uh2',
      timezone: 'Europe/Paris',
      locale_default: 'fr',
      upload_max_bytes: 25 * 1024 * 1024,
      upload_types: ['pdf', 'docx', 'png'],
      grade_email_enabled: false,
    },
  ])
  // The form restarts from the saved values: nothing left to save.
  await waitFor(() => expect(screen.getByTestId('org-header-title')).toHaveTextContent('UH2 Casablanca'))
  expect(screen.getByTestId('org-save')).toBeDisabled()
  expect(screen.getByTestId('org-upload-max')).toHaveValue(25)
})

test('archiving asks for confirmation, then the org can be restored', async () => {
  const { bodies } = orgsBackend([UH2])
  renderApp('/admin/orgs/org-a')

  fireEvent.click(await screen.findByTestId('org-archive'))
  const dialog = screen.getByTestId('org-archive-confirm')
  expect(bodies.archive).toBeUndefined()
  fireEvent.click(within(dialog).getByTestId('org-archive-confirm-submit'))

  expect(await screen.findByTestId('org-badge-archived')).toHaveTextContent('Archivé')
  expect(bodies.archive).toHaveLength(1)
  expect(screen.getByTestId('org-header-description')).toHaveTextContent('Archivé le')

  fireEvent.click(screen.getByTestId('org-unarchive'))
  expect(await screen.findByTestId('org-archive')).toBeInTheDocument()
  expect(screen.queryByTestId('org-badge-archived')).not.toBeInTheDocument()
})

test('an untouched size keeps its exact bytes, and archiving waits for unsaved edits', async () => {
  const odd = org({ id: 'org-c', name: 'Odd', slug: 'odd', upload_max_bytes: 1_572_864 + 7 }) // 1.5 MB and 7 bytes
  const { bodies, orgs } = orgsBackend([odd])
  const { app } = renderApp('/admin/orgs/org-c')

  expect(await screen.findByTestId('org-upload-max')).toHaveValue(1.5)
  fireEvent.change(screen.getByTestId('org-name'), { target: { value: 'Odd renamed' } })
  expect(screen.getByTestId('org-archive')).toBeDisabled()

  // A refetch (another admin's change) does not throw the draft away.
  orgs[0]!.timezone = 'Europe/Paris'
  await act(() => app.queryClient.invalidateQueries())
  await waitFor(() => expect(screen.getByTestId('org-timezone')).toHaveValue('Africa/Casablanca'))
  expect(screen.getByTestId('org-name')).toHaveValue('Odd renamed')

  fireEvent.click(screen.getByTestId('org-save'))
  await screen.findByText('Modifications enregistrées.')
  expect((bodies.update![0] as { upload_max_bytes: number }).upload_max_bytes).toBe(1_572_864 + 7)
  await waitFor(() => expect(screen.getByTestId('org-archive')).toBeEnabled())
})

test('an unknown org shows an error, not a crash', async () => {
  orgsBackend([UH2])
  renderApp('/admin/orgs/nope')
  expect(await screen.findByTestId('org-error')).toBeInTheDocument()
})

test('a professor never reaches the orgs pages', async () => {
  const { calls } = orgsBackend([UH2], PROFESSOR)
  const { app } = renderApp('/admin/orgs/org-a')

  await screen.findByTestId('workspace-no-org')
  expect(app.router.state.location.pathname).toBe('/workspace')
  await act(async () => {})
  expect(calls('GET /app/admin/orgs/org-a')).toHaveLength(0)
})
