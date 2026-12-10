import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import type { Org } from '../admin/orgs-api'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { fakeCanvas } from '../test/fakeCanvas'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

beforeEach(() => {
  fakeCanvas()
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function org(over: Partial<Org> & Pick<Org, 'id' | 'name' | 'slug'>): Org {
  return {
    timezone: 'Africa/Casablanca',
    locale_default: 'fr',
    upload_max_bytes: null,
    upload_types: null,
    grade_email_enabled: true,
    public_surveys_enabled: true,
    logo_file_id: null,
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
      'PUT /app/admin/orgs/*/public-surveys': (init, url) => {
        const o = find(url)!
        const body = record('publicSurveys', init) as { enabled: boolean }
        if (o.slug === 'fail') return apiError(500, 'internal')
        o.public_surveys_enabled = body.enabled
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
  expect(screen.getByTestId('admin-shell-rail-item-orgs')).toHaveAttribute('aria-current', 'page')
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

test('turning public surveys off asks for confirmation, turning them on does not', async () => {
  const { bodies } = orgsBackend([UH2])
  const { container } = renderApp('/admin/orgs/org-a')

  const sw = await screen.findByTestId('org-public-surveys-switch')
  expect(sw).toBeChecked()
  fireEvent.click(sw)
  const dialog = screen.getByTestId('org-public-surveys-confirm')
  expect(bodies.publicSurveys).toBeUndefined()
  fireEvent.click(within(dialog).getByTestId('org-public-surveys-cancel'))
  expect(bodies.publicSurveys).toBeUndefined()

  fireEvent.click(screen.getByTestId('org-public-surveys-switch'))
  fireEvent.click(within(screen.getByTestId('org-public-surveys-confirm')).getByTestId('org-public-surveys-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('org-public-surveys-switch')).not.toBeChecked())
  expect(bodies.publicSurveys).toEqual([{ enabled: false }])

  fireEvent.click(screen.getByTestId('org-public-surveys-switch'))
  await waitFor(() => expect(screen.getByTestId('org-public-surveys-switch')).toBeChecked())
  expect(bodies.publicSurveys).toEqual([{ enabled: false }, { enabled: true }])
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('a failed public surveys change shows an error and keeps the switch', async () => {
  orgsBackend([org({ id: 'org-f', name: 'Fail', slug: 'fail' })])
  renderApp('/admin/orgs/org-f')

  fireEvent.click(await screen.findByTestId('org-public-surveys-switch'))
  fireEvent.click(screen.getByTestId('org-public-surveys-confirm-submit'))
  expect(await screen.findByText(/inattendue|Une erreur/i)).toBeInTheDocument()
  expect(screen.getByTestId('org-public-surveys-switch')).toBeChecked()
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

const signedLogo = {
  file: { id: 'file-1', purpose: 'org_logo', name: 'logo.png', mime: 'image/png', size: 4, url: '/app/files/file-1', created_at: '' },
  upload: {
    method: 'PUT',
    url: 'https://bucket.example/kourassa-files/orgs/org-a/file-1?X-Amz-Signature=x',
    headers: { 'Content-Type': 'image/png' },
    expires_at: '',
  },
}

/** One org (UH2) plus the files routes: sign, the bucket PUT, set/remove the logo, usage. */
function logoBackend(opts: { sign?: () => Response; bucket?: () => Response; set?: () => Response | undefined } = {}) {
  const orgs = [{ ...UH2 }]
  const signed: unknown[] = []
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/*': () => json(200, { org: orgs[0] }),
      'GET /app/admin/files/usage': () => json(200, { orgs: [{ org_id: 'org-a', files: 1, bytes: 1_572_864 }], professors: [] }),
      'POST /app/files': (init) => {
        signed.push(JSON.parse(String(init?.body)))
        return opts.sign?.() ?? json(201, signedLogo)
      },
      'PUT /kourassa-files/orgs/org-a/file-1': () => opts.bucket?.() ?? new Response(null, { status: 200 }),
      'PUT /app/admin/orgs/org-a/logo': (init) => {
        const refused = opts.set?.()
        if (refused) return refused
        orgs[0]!.logo_file_id = (JSON.parse(String(init?.body)) as { file_id: string }).file_id
        orgs[0]!.logo_url = 'https://bucket.example/logo'
        return json(200, { org: orgs[0] })
      },
      'DELETE /app/admin/orgs/org-a/logo': () => {
        orgs[0]!.logo_file_id = null
        orgs[0]!.logo_url = null
        return json(200, { org: orgs[0] })
      },
    },
  })
  return { ...api, signed, orgs }
}

const png = (size = 4, name = 'logo.png') => new File([new Uint8Array(size)], name, { type: 'image/png' })

test('a picked logo is signed, sent to the bucket with the signed headers, then set', async () => {
  const { signed, fetchMock, orgs } = logoBackend()
  const { container } = renderApp('/admin/orgs/org-a')

  expect(await screen.findByTestId('org-logo-placeholder')).toBeInTheDocument()
  expect(await screen.findByTestId('org-media-usage')).toHaveTextContent('1,5')
  fireEvent.change(screen.getByTestId('org-logo-input'), { target: { files: [png()] } })

  expect(await screen.findByTestId('org-logo-image')).toHaveAttribute('src', 'https://bucket.example/logo')
  expect(await screen.findByText('Logo enregistré.')).toBeInTheDocument()
  expect(signed).toEqual([{ purpose: 'org_logo', org_id: 'org-a', name: 'logo.webp', size: 4 }])
  const put = fetchMock.mock.calls.find(([u]) => String(u).startsWith('https://bucket.example/'))!
  expect(put[1]).toMatchObject({ method: 'PUT', headers: { 'Content-Type': 'image/png' }, credentials: 'omit' })
  expect(orgs[0]!.logo_file_id).toBe('file-1')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('org-logo-remove'))
  expect(await screen.findByTestId('org-logo-placeholder')).toBeInTheDocument()
  expect(orgs[0]!.logo_file_id).toBeNull()
})

test('a logo of the wrong type or an empty file is refused before any upload', async () => {
  const { signed } = logoBackend()
  renderApp('/admin/orgs/org-a')

  fireEvent.change(await screen.findByTestId('org-logo-input'), { target: { files: [new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' })] } })
  expect(await screen.findByTestId('org-logo-error')).toHaveTextContent('Type de fichier non autorisé.')
  expect(screen.getByTestId('org-logo-hint')).toHaveTextContent("au moins 64 px de côté")
  expect(screen.getByTestId('org-banner-hint')).toHaveTextContent('900 × 300 px')
  fireEvent.change(screen.getByTestId('org-logo-input'), { target: { files: [png(0)] } })
  expect(await screen.findByText('Le fichier est vide.')).toBeInTheDocument()
  expect(signed).toHaveLength(0)
})

test('upload failures are explained: storage not configured, refused by the bucket, archived org', async () => {
  let configured = false
  let archived = false
  logoBackend({
    sign: () => (archived ? apiError(409, 'org_archived') : configured ? json(201, signedLogo) : apiError(503, 'files_not_configured')),
    bucket: () => new Response('<Error><Code>SignatureDoesNotMatch</Code></Error>', { status: 403 }),
  })
  renderApp('/admin/orgs/org-a')

  fireEvent.change(await screen.findByTestId('org-logo-input'), { target: { files: [png()] } })
  expect(await screen.findByTestId('org-logo-error')).toHaveTextContent("Le stockage des fichiers n'est pas encore configuré.")

  configured = true
  fireEvent.change(screen.getByTestId('org-logo-input'), { target: { files: [png()] } })
  expect(await screen.findByText('Le stockage a refusé le fichier. Réessayez.')).toBeInTheDocument()

  archived = true
  fireEvent.change(screen.getByTestId('org-logo-input'), { target: { files: [png()] } })
  expect(await screen.findByText("Restaurez l'établissement avant de changer ses images.")).toBeInTheDocument()
  expect(screen.queryByTestId('org-logo-image')).not.toBeInTheDocument()
})

test('a logo refused at set is explained: not a readable image, sides out of bounds', async () => {
  let code = 'invalid_image'
  const { signed, orgs } = logoBackend({ set: () => apiError(400, code) })
  renderApp('/admin/orgs/org-a')

  fireEvent.change(await screen.findByTestId('org-logo-input'), { target: { files: [png()] } })
  expect(await screen.findByTestId('org-logo-error')).toHaveTextContent("Ce fichier n'est pas une image PNG, JPEG ou WebP lisible.")
  code = 'image_dimensions'
  fireEvent.change(screen.getByTestId('org-logo-input'), { target: { files: [png()] } })
  expect(await screen.findByText('Dimensions refusées : chaque côté du logo doit mesurer entre 32 et 512 px.')).toBeInTheDocument()
  expect(signed).toHaveLength(2)
  expect(orgs[0]!.logo_file_id).toBeNull()
  expect(screen.queryByTestId('org-logo-image')).not.toBeInTheDocument()
})
