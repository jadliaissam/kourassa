import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Survey } from '../workspace/surveys-api'
import type { AvailableColumn, ExportConfig, ExportPreview, Recipe } from '../workspace/surveys-export-api'

// The export studio (SV-T06): the columns, the pipeline, the dialogs, the
// recipes, the preview, the download and the server's error codes.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = {
  id: 'k',
  title: 'GI2',
  course_id: 'c1',
  semester_id: 's1',
  course_title: 'BD',
  semester_label: 'S1',
  join_code: 'ABCD2345',
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: 'manual',
  archived_at: null,
  purge_at: null,
  created_at: '',
  updated_at: '',
}
const survey = (patch: Partial<Survey> = {}): Survey => ({
  id: 's1',
  class_id: 'k',
  title: 'Évaluation',
  description: '',
  thanks_message: '',
  status: 'open',
  state: 'open',
  opens_at: null,
  closes_at: null,
  timezone: 'Africa/Casablanca',
  anonymous: false,
  max_responses: 1,
  allow_edit: false,
  allow_draft: true,
  group_ids: [],
  reminder_hours: null,
  access: 'signin',
  public_link: null,
  public_allowed: true,
  locked: true,
  template: null,
  counts: { class: 3, public: 0, drafts: 0, questions: 1 },
  form: { pages: [] },
  opened_at: null,
  closed_at: null,
  created_at: '2026-12-01T10:00:00Z',
  updated_at: '2026-12-01T10:00:00Z',
  ...patch,
})
const col = (id: string, label: string, over: Partial<AvailableColumn> = {}): AvailableColumn => ({ id, label, kind: 'text', default: true, ...over })
const IDENTIFIED = [col('_response_id', 'Réponse'), col('_student_name', 'Nom', { identity: true, default: false }), col('satisfied', 'Satisfait ?')]
const ANONYMOUS = [col('_response_id', 'Réponse'), col('satisfied', 'Satisfait ?')]
const RECIPE: Recipe = {
  id: 'r1',
  name: 'Pour R',
  config: { layout: 'wide', format: { type: 'xlsx', dictionary: true }, columns: [{ source: 'satisfied', name: 'sat' }] },
  created_at: '',
  updated_at: '',
}

function backend(opts: { available?: AvailableColumn[]; recipes?: Recipe[]; previewError?: string; downloadError?: string } = {}) {
  const previews: { config: ExportConfig | undefined; search: string }[] = []
  const calls: { key: string; body: unknown }[] = []
  let recipes = opts.recipes ?? []
  const body = (init: RequestInit | undefined) => JSON.parse(String(init?.body ?? 'null')) as Record<string, unknown>
  const base = '/app/classes/k/surveys/s1/export'
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/surveys': () => json(200, { surveys: [{ ...survey(), form: undefined }], public_allowed: true }),
      'GET /app/classes/k/surveys/s1': () => json(200, { survey: survey({ anonymous: opts.available === ANONYMOUS }) }),
      [`POST ${base}/preview`]: (init, url) => {
        const config = (body(init).config ?? undefined) as ExportConfig | undefined
        previews.push({ config, search: url.search })
        if (opts.previewError && config?.columns?.some((c) => c.name === 'dup')) return apiError(400, opts.previewError)
        const available = opts.available ?? IDENTIFIED
        const p: ExportPreview = {
          columns: (config?.columns ?? []).filter((c) => c.include !== false).map((c) => ({ name: c.name ?? c.source, source: c.source, type: c.type ?? 'text' })),
          rows: [['r1', 'Oui']],
          total_rows: 3,
          dictionary: [{ name: 'satisfied', source: 'satisfied', label: 'Satisfait ?', type: 'text', steps: ['trim'] }],
          log: [{ column: 'satisfied', step: 'trim', count: 2 }],
          counts: { responses: 3, class: 3, public: 0, anonymous: 0, withheld: 0 },
          min_anonymous: 5,
          available,
          config: config ?? { format: {} },
        }
        return json(200, { preview: p })
      },
      [`POST ${base}`]: (init, url) => {
        calls.push({ key: 'download', body: body(init) })
        void url
        if (opts.downloadError) return apiError(409, opts.downloadError)
        return new Response('a,b', { status: 200, headers: { 'Content-Disposition': 'attachment; filename="GI2_S1_enquete.csv"' } })
      },
      [`GET ${base}/recipes`]: () => json(200, { recipes }),
      [`POST ${base}/recipes`]: (init) => {
        const b = body(init)
        calls.push({ key: 'recipe-create', body: b })
        const r: Recipe = { id: 'r2', name: String(b.name), config: (b.config as ExportConfig) ?? RECIPE.config, created_at: '', updated_at: '' }
        recipes = [...recipes, r]
        return json(201, { recipe: r })
      },
      [`PUT ${base}/recipes/r1`]: (init) => {
        calls.push({ key: 'recipe-update', body: body(init) })
        return json(200, { recipe: RECIPE })
      },
      [`DELETE ${base}/recipes/r1`]: () => {
        calls.push({ key: 'recipe-delete', body: null })
        recipes = recipes.filter((r) => r.id !== 'r1')
        return new Response(null, { status: 204 })
      },
      'GET /app/surveys/export-recipes': () =>
        json(200, {
          recipes: [
            { id: 'x1', name: 'Autre', survey_id: 's9', survey_title: 'Mi-parcours', class_id: 'k9', class_title: 'GI3', updated_at: '' },
            { id: 'x2', name: 'Même', survey_id: 's1', survey_title: 'Évaluation', class_id: 'k', class_title: 'GI2', updated_at: '' },
          ],
        }),
    },
  })
  return { api, previews, calls }
}

const last = (b: ReturnType<typeof backend>) => b.previews.at(-1)!.config!

async function openStudio() {
  const r = renderApp('/workspace/org-a/classes/k?tab=surveys')
  fireEvent.click(await screen.findByTestId('surveys-s-s1-open'))
  fireEvent.click(await screen.findByTestId('survey-export'))
  await screen.findByTestId('export-column-list')
  await screen.findByTestId('export-preview-table')
  return r
}

describe('the export studio', () => {
  stubDesktopViewport()
  afterEach(() => vi.unstubAllGlobals())

  test('narrows the export to a range of days', async () => {
    const b = backend()
    await openStudio()
    fireEvent.change(screen.getByTestId('export-filters-from'), { target: { value: '2026-12-01' } })
    await waitFor(() => expect(b.previews.at(-1)!.search).toBe('?from=2026-12-01'))
  })

  test('lists the columns of an identified survey, with the identity ones left out by default', async () => {
    const b = backend()
    await openStudio()
    expect(screen.getByTestId('export-column-_student_name-include')).not.toBeChecked()
    expect(screen.getByTestId('export-column-satisfied-include')).toBeChecked()
    expect(screen.getByTestId('export-columns-count')).toHaveTextContent('2 sur 3')
    await waitFor(() => expect(last(b).columns?.map((c) => c.source)).toEqual(['_response_id', '_student_name', 'satisfied']))
    expect(screen.getByTestId('export-preview-counts')).toHaveTextContent('3 ligne(s)')
    expect(screen.getByTestId('export-dictionary-0')).toHaveTextContent('satisfied')
  })

  test('an anonymous survey shows no identity column', async () => {
    backend({ available: ANONYMOUS })
    await openStudio()
    expect(screen.queryByTestId('export-column-_student_name')).not.toBeInTheDocument()
    expect(screen.getByTestId('export-anonymous')).toBeInTheDocument()
  })

  test('rename, type, order and exclusion reach the preview', async () => {
    const b = backend()
    await openStudio()
    fireEvent.change(screen.getByTestId('export-column-satisfied-name'), { target: { value: 'sat' } })
    fireEvent.change(screen.getByTestId('export-column-satisfied-type'), { target: { value: 'integer' } })
    fireEvent.click(screen.getByTestId('export-column-satisfied-up'))
    fireEvent.click(screen.getByTestId('export-column-_response_id-include'))
    await waitFor(() => {
      const c = last(b).columns!
      expect(c.map((x) => x.source)).toEqual(['_response_id', 'satisfied', '_student_name'])
      expect(c.find((x) => x.source === 'satisfied')).toMatchObject({ name: 'sat', type: 'integer', include: true })
      expect(c.find((x) => x.source === '_response_id')).toMatchObject({ include: false })
    })
  })

  test('the column dialog: missing rule, pipeline steps, replacement rules and one-hot', async () => {
    const b = backend()
    await openStudio()
    fireEvent.click(screen.getByTestId('export-column-satisfied-edit'))
    const dlg = await screen.findByTestId('export-column-dialog')
    fireEvent.change(within(dlg).getByTestId('export-column-dialog-missing-action'), { target: { value: 'placeholder' } })
    fireEvent.change(within(dlg).getByTestId('export-column-dialog-missing-value'), { target: { value: 'NA' } })
    fireEvent.change(within(dlg).getByTestId('export-column-dialog-pipeline-new'), { target: { value: 'replace' } })
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-pipeline-add'))
    fireEvent.change(within(dlg).getByTestId('export-column-dialog-pipeline-new'), { target: { value: 'trim' } })
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-pipeline-add'))
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-pipeline-step-1-up'))
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-pipeline-step-1-rules-edit'))
    const rep = await screen.findByTestId('export-column-dialog-pipeline-replace')
    fireEvent.change(within(rep).getByTestId('export-column-dialog-pipeline-replace-rule-0-from'), { target: { value: 'oui' } })
    fireEvent.change(within(rep).getByTestId('export-column-dialog-pipeline-replace-rule-0-to'), { target: { value: '1' } })
    fireEvent.click(within(rep).getByTestId('export-column-dialog-pipeline-replace-rule-0-case'))
    fireEvent.click(within(rep).getByTestId('export-column-dialog-pipeline-replace-save'))
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-onehot-edit'))
    const oh = await screen.findByTestId('export-onehot')
    fireEvent.change(within(oh).getByTestId('export-onehot-prefix'), { target: { value: 'sat' } })
    fireEvent.click(within(oh).getByTestId('export-onehot-drop-first'))
    fireEvent.click(within(oh).getByTestId('export-onehot-save'))
    fireEvent.click(within(dlg).getByTestId('export-column-dialog-save'))
    await waitFor(() =>
      expect(last(b).columns!.find((c) => c.source === 'satisfied')).toMatchObject({
        missing: { action: 'placeholder', value: 'NA' },
        pipeline: [{ op: 'trim' }, { op: 'replace', rules: [{ from: 'oui', to: '1', ignore_case: true }] }],
        onehot: { prefix: 'sat', drop_first: true },
      }),
    )
    expect(screen.getByTestId('export-column-satisfied-steps')).toBeInTheDocument()
  })

  test('row steps and the format options', async () => {
    const b = backend()
    await openStudio()
    fireEvent.change(screen.getByTestId('export-row-ops-new'), { target: { value: 'sort' } })
    fireEvent.click(screen.getByTestId('export-row-ops-add'))
    fireEvent.click(screen.getByTestId('export-row-ops-0-by-0-desc'))
    fireEvent.click(screen.getByTestId('export-format-type-xlsx'))
    fireEvent.click(await screen.findByTestId('export-format-dictionary'))
    await waitFor(() => expect(last(b)).toMatchObject({ rows: [{ op: 'sort', by: [{ column: '_response_id', desc: true }] }], format: { type: 'xlsx', dictionary: true } }))
    fireEvent.click(screen.getByTestId('export-format-type-csv'))
    fireEvent.change(await screen.findByTestId('export-format-delimiter'), { target: { value: ';' } })
    await waitFor(() => expect(last(b).format).toMatchObject({ type: 'csv', delimiter: ';' }))
  })

  test('recipes: save, load, update, copy and delete', async () => {
    const b = backend({ recipes: [RECIPE] })
    const { api } = b
    await openStudio()
    expect(await screen.findByTestId('export-recipe-r1-name')).toHaveTextContent('Pour R')
    fireEvent.click(screen.getByTestId('export-recipe-r1-load'))
    await waitFor(() => expect(screen.getByTestId('export-column-satisfied-name')).toHaveValue('sat'))
    expect(screen.getByTestId('export-format-type-xlsx')).toBeChecked()
    fireEvent.click(screen.getByTestId('export-recipe-update'))
    await waitFor(() => expect(b.calls.find((c) => c.key === 'recipe-update')).toBeTruthy())
    fireEvent.change(screen.getByTestId('export-recipe-name'), { target: { value: 'Autre nom' } })
    fireEvent.click(screen.getByTestId('export-recipe-save'))
    await waitFor(() => expect(b.calls.find((c) => c.key === 'recipe-create')?.body).toMatchObject({ name: 'Autre nom', config: { format: { type: 'xlsx' } } }))
    fireEvent.click(screen.getByTestId('export-recipe-copy'))
    const dlg = await screen.findByTestId('export-copy')
    await within(dlg).findByTestId('export-copy-pick-option-x1')
    expect(within(dlg).queryByTestId('export-copy-pick-option-x2')).not.toBeInTheDocument()
    fireEvent.change(within(dlg).getByTestId('export-copy-pick'), { target: { value: 'x1' } })
    fireEvent.click(within(dlg).getByTestId('export-copy-submit'))
    await waitFor(() => expect(b.calls.filter((c) => c.key === 'recipe-create').at(-1)?.body).toEqual({ name: 'Autre', from: 'x1' }))
    fireEvent.click(await screen.findByTestId('export-recipe-r1-delete'))
    fireEvent.click(await screen.findByTestId('export-recipe-delete-confirm-submit'))
    await waitFor(() => expect(b.calls.find((c) => c.key === 'recipe-delete')).toBeTruthy())
    void api
  })

  test('the download posts the configuration and saves the file', async () => {
    const b = backend()
    const url = vi.fn(() => 'blob:x')
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: url, revokeObjectURL: vi.fn() }))
    await openStudio()
    await waitFor(() => expect(screen.getByTestId('export-download')).toBeEnabled())
    fireEvent.click(screen.getByTestId('export-download'))
    await waitFor(() => expect(b.calls.find((c) => c.key === 'download')).toBeTruthy())
    expect(b.calls.find((c) => c.key === 'download')?.body).toMatchObject({ config: { layout: 'wide', format: { type: 'csv' } } })
    await waitFor(() => expect(url).toHaveBeenCalled())
  })

  test.each([
    ['too_many_responses', 'Trop de réponses'],
    ['export_too_large', 'trop grand'],
    ['export_timeout', 'trop de temps'],
    ['too_many_columns', 'Trop de colonnes'],
  ])('the download error %s is explained', async (code, text) => {
    backend({ downloadError: code })
    await openStudio()
    await waitFor(() => expect(screen.getByTestId('export-download')).toBeEnabled())
    fireEvent.click(screen.getByTestId('export-download'))
    expect(await screen.findByTestId('export-download-error')).toHaveTextContent(text)
  })

  test('a preview error (duplicate names) is shown and blocks the download', async () => {
    backend({ previewError: 'duplicate_column_name' })
    await openStudio()
    fireEvent.change(screen.getByTestId('export-column-satisfied-name'), { target: { value: 'dup' } })
    expect(await screen.findByTestId('export-preview-error')).toHaveTextContent('même en-tête')
    expect(screen.getByTestId('export-download')).toBeDisabled()
  })

  test('every element has a test id, none twice', async () => {
    backend({ recipes: [RECIPE] })
    const { container } = await openStudio()
    await screen.findByTestId('export-recipe-r1')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })
})
