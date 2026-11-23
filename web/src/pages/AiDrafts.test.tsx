import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AiKey } from '../app/ai-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { AiDraft, Generation } from '../workspace/ai-drafts-api'
import type { QuestionInput } from '../workspace/questions-api'

// AI question generation in the bank (M9-T04b): the generate dialog, the
// course's recent generations, the drafts (accept, edit then accept,
// discard), live on ai.request_done; hidden when AI is off or impersonating.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = {
  id: 'c1',
  title: 'Algo',
  description: '',
  language: 'fr',
  created_at: '',
  updated_at: '',
  syllabus_md: '',
}
const KEY: AiKey = {
  provider: 'anthropic',
  label: '',
  model: 'claude-sonnet-5-5',
  base_url: null,
  last4: 'abcd',
  updated_at: '',
  price_in_per_mtok: null,
  price_out_per_mtok: null,
}

const draft = (id: string, over: Partial<AiDraft> = {}): AiDraft => ({
  id,
  request_id: 'r0',
  kind: 'single',
  prompt_md: `Question **${id}** ?`,
  choices: [
    { id: `${id}-a`, text: 'O(n)', correct: false },
    { id: `${id}-b`, text: 'O(n log n)', correct: true },
  ],
  value: null,
  number: null,
  tolerance: 0,
  accepted: [],
  blanks: [],
  partial_credit: false,
  max_words: 0,
  language: '',
  guidance: '',
  points: 1,
  tags: [],
  source_quote: null,
  created_at: '2026-11-19T10:00:00Z',
  expires_at: '2026-11-26T10:00:00Z',
  status: 'ready',
  checks: [],
  source_item_id: null,
  source_item_title: null,
  source_section_title: null,
  source_chapter_title: null,
  regenerating: false,
  ...over,
})

const gen = (id: string, over: Partial<Generation> = {}): Generation => ({
  id,
  topic: 'Les tris',
  kinds: ['single'],
  count: 5,
  counts: null,
  language: 'fr',
  level: 'mixed',
  tags: [],
  has_text: false,
  source_words: 0,
  example_ids: [],
  cite_source: false,
  avoid_duplicates: false,
  provider: 'anthropic',
  status: 'done',
  stage: 'done',
  error_code: null,
  provider_code: null,
  drafts: 2,
  dropped: 1,
  dropped_invalid: 1,
  dropped_duplicate: 0,
  created_at: '2026-11-19T10:00:00Z',
  ...over,
})

function backend({
  account = PROF,
  aiOff = false,
  keys = [KEY],
  drafts = [draft('d1'), draft('d2', { kind: 'true_false', choices: [], value: true })],
  generations = [gen('r0')],
  startError = '',
} = {}) {
  const state = {
    drafts: [...drafts],
    generations: [...generations],
    bank: [] as { id: string; tags: string[] }[],
  }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () =>
        json(200, {
          orgs: [
            {
              id: 'org-a',
              name: 'UH2',
              slug: 'uh2',
              timezone: 'Africa/Casablanca',
            },
          ],
        }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () =>
        json(200, {
          sections: [
            {
              id: 's1',
              parent_id: null,
              title: 'Tris',
              position: 1,
              updated_at: '',
              items: 2,
              chapters: [],
            },
          ],
        }),
      'GET /app/courses/c1/sections/s1/items': () =>
        json(200, {
          items: [
            {
              id: 'p1',
              section_id: 's1',
              kind: 'page',
              title: 'Tri fusion',
              url: null,
              position: 1,
              updated_at: '',
            },
            {
              id: 'l1',
              section_id: 's1',
              kind: 'link',
              title: 'Un lien',
              url: 'https://example.org',
              position: 2,
              updated_at: '',
            },
          ],
        }),
      'GET /app/classes': () =>
        json(200, {
          classes: [
            { id: 'k1', title: 'L3 Info', course_id: 'c1', archived_at: null },
            {
              id: 'k2',
              title: 'Ancienne',
              course_id: 'c1',
              archived_at: '2026-01-01T00:00:00Z',
            },
            {
              id: 'k3',
              title: 'Autre cours',
              course_id: 'c2',
              archived_at: null,
            },
          ],
          next: '',
        }),
      'GET /app/courses/c1/questions': () =>
        json(200, {
          questions: state.bank.map((q) => ({
            id: q.id,
            kind: 'single',
            excerpt: 'Q',
            points: 1,
            tags: q.tags,
            updated_at: '',
            retired_at: null,
          })),
          tags: [],
        }),
      'GET /app/ai/keys': () => (aiOff ? apiError(503, 'ai_unavailable') : json(200, { keys })),
      'GET /app/courses/c1/ai/generations': () => json(200, { generations: state.generations }),
      'GET /app/courses/c1/ai/drafts': () => json(200, { drafts: state.drafts }),
      'POST /app/courses/c1/ai/generate': () => {
        if (startError) return apiError(startError === 'ai_no_key' ? 409 : 429, startError)
        state.generations = [
          gen('r1', {
            status: 'queued',
            stage: 'queued',
            drafts: 0,
            dropped: 0,
            dropped_invalid: 0,
            topic: 'Graphes',
          }),
          ...state.generations,
        ]
        return json(202, { id: 'r1', status: 'queued' })
      },
      'POST /app/courses/c1/ai/drafts/*/accept': (init, url) => {
        const id = url.pathname.split('/')[6]!
        if (!state.drafts.some((d) => d.id === id)) return apiError(404, 'not_found')
        const body = init?.body ? (JSON.parse(String(init.body)) as QuestionInput) : null
        if (body && body.tags.length > 9) return apiError(400, 'invalid_tags')
        state.drafts = state.drafts.filter((d) => d.id !== id)
        const q = { id: `q-${id}`, tags: ['IA', ...(body?.tags ?? [])] }
        state.bank.push(q)
        return json(201, {
          question: {
            ...q,
            kind: 'single',
            prompt_md: body?.prompt_md ?? '',
            choices: [],
            points: 1,
          },
        })
      },
      'POST /app/courses/c1/ai/generations/*/cancel': (_init, url) => {
        const id = url.pathname.split('/')[6]!
        state.generations = state.generations.map((g) => (g.id === id ? { ...g, status: 'canceled', stage: 'done' } : g))
        return new Response(null, { status: 204 })
      },
      'DELETE /app/courses/c1/ai/drafts/*': (_init, url) => {
        state.drafts = state.drafts.filter((d) => d.id !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
    },
  })
  return { api, state }
}

const bodyOf = (api: ReturnType<typeof fakeApi>, key: string, i = 0) => {
  const init = api.calls(key)[i]?.[1]
  return init?.body ? JSON.parse(String(init.body)) : undefined
}

test('the bank shows the drafts and the recent generations; a draft is accepted as is or discarded', async () => {
  const { api } = backend({
    generations: [
      gen('r0'),
      gen('rf', {
        status: 'failed',
        error_code: 'ai_key_rejected',
        provider_code: 'authentication_error',
        drafts: 0,
        dropped: 0,
        dropped_invalid: 0,
      }),
      gen('rr', { status: 'running', stage: 'calling' }),
      gen('rc', { status: 'canceled', stage: 'done', drafts: 0, dropped: 0, dropped_invalid: 0 }),
    ],
  })
  const { container } = renderApp('/workspace/org-a/courses/c1?tab=questions')
  const card = await screen.findByTestId('bank-ai-draft-d1')
  expect(screen.getByTestId('bank-ai-title')).toHaveTextContent('Assistant IA : brouillons de questions')
  expect(within(card).getByTestId('bank-ai-draft-d1-kind')).toHaveTextContent('Choix unique')
  expect(await within(card).findByTestId('bank-ai-draft-d1-prompt')).toContainHTML('<strong>d1</strong>')
  expect(within(card).getByTestId('bank-ai-draft-d1-choice-1')).toHaveAttribute('data-correct', 'true')
  expect(screen.getByTestId('bank-ai-draft-d2-answer')).toHaveTextContent('Réponse : Vrai')
  expect(screen.getByTestId('bank-ai-generation-r0')).toHaveAttribute('data-state', 'ok')
  expect(screen.getByTestId('bank-ai-generation-r0-state')).toHaveTextContent('Brouillons : 2 · écartées automatiquement (réponse invalide) : 1')
  expect(screen.getByTestId('bank-ai-generation-rf')).toHaveAttribute('data-state', 'failed')
  expect(screen.getByTestId('bank-ai-generation-rf-state')).toHaveTextContent('Échec : le fournisseur refuse la clé')
  expect(screen.getByTestId('bank-ai-generation-rf-provider-code-value')).toHaveTextContent('authentication_error')
  expect(screen.getByTestId('bank-ai-generation-rr')).toHaveAttribute('data-state', 'running')
  expect(screen.getByTestId('bank-ai-generation-rc')).toHaveAttribute('data-state', 'canceled')
  expect(screen.getByTestId('bank-ai-generation-rc-state')).toHaveTextContent('Annulée')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('bank-ai-draft-d1-accept'))
  await waitFor(() => expect(screen.queryByTestId('bank-ai-draft-d1')).toBeNull())
  expect(api.calls('POST /app/courses/c1/ai/drafts/d1/accept')[0]?.[1]?.body).toBeUndefined()
  expect(await screen.findByText('Question ajoutée à la banque.')).toBeInTheDocument()
  // The bank's list is read again: the new question is there.
  expect(await screen.findByTestId('bank-q-q-d1')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('bank-ai-draft-d2-discard'))
  await waitFor(() => expect(screen.queryByTestId('bank-ai-draft-d2')).toBeNull())
  expect(api.calls('DELETE /app/courses/c1/ai/drafts/d2')).toHaveLength(1)
  expect(await screen.findByTestId('bank-ai-drafts-empty')).toHaveTextContent('Aucun brouillon en attente.')
})

test('a draft taken elsewhere says so on accept', async () => {
  const { state } = backend()
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  await screen.findByTestId('bank-ai-draft-d1')
  state.drafts = state.drafts.filter((d) => d.id !== 'd1')
  fireEvent.click(screen.getByTestId('bank-ai-draft-d1-accept'))
  expect(await screen.findByTestId('bank-ai-draft-d1-error')).toHaveTextContent('Ce brouillon n’existe plus')
})

test('the generate dialog: checked before sending, then the request with the source, counts, level, language, tags, switches, provider and class', async () => {
  const { api, state } = backend()
  const app = renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-ai-generate'))
  const dialog = await screen.findByTestId('bank-ai-dialog')
  // Only the course's pages are offered; only this course's live classes.
  expect(await within(dialog).findByTestId('bank-ai-dialog-page-p1')).toBeInTheDocument()
  expect(within(dialog).queryByTestId('bank-ai-dialog-page-l1')).toBeNull()
  const classes = within(screen.getByTestId('bank-ai-dialog-class'))
    .getAllByRole('option')
    .map((o) => o.textContent)
  expect(classes).toEqual(['Aucune : votre propre clé', 'L3 Info'])
  // The own key's provider first, named.
  expect(screen.getByTestId('bank-ai-dialog-provider')).toHaveValue('anthropic')
  expect(
    within(screen.getByTestId('bank-ai-dialog-provider')).getByRole('option', {
      name: 'Anthropic (Claude) (votre clé)',
    }),
  ).toBeInTheDocument()
  expect(screen.getByTestId('bank-ai-dialog-language')).toHaveValue('fr')
  // Eight kinds with their counts, the default total of five, and no "explain" switch.
  expect(within(dialog).getAllByTestId(/^bank-ai-dialog-kind-[a-z_]+$/)).toHaveLength(8)
  for (const k of ['cloze', 'essay', 'code']) expect(screen.getByTestId(`bank-ai-dialog-count-${k}-value`)).toHaveTextContent('0')
  expect(screen.getByTestId('bank-ai-dialog-total')).toHaveTextContent('Total : 5 sur 10')
  expect(screen.getByTestId('bank-ai-dialog-submit')).toHaveTextContent('Générer 5 brouillons')
  expect(screen.queryByText(/Expliquer/)).toBeNull()
  expectEveryElementHasTestId(app.container)
  expectNoDuplicateTestIds(app.container)

  // Nothing to build on: said, nothing sent.
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  expect(await screen.findByTestId('bank-ai-dialog-error')).toHaveTextContent('Choisissez des pages, indiquez un sujet ou collez un texte')
  // No question at all: said.
  fireEvent.click(screen.getByTestId('bank-ai-dialog-page-p1'))
  for (let i = 0; i < 3; i++) fireEvent.click(screen.getByTestId('bank-ai-dialog-count-single-decrement'))
  for (const k of ['multiple', 'true_false']) fireEvent.click(screen.getByTestId(`bank-ai-dialog-count-${k}-decrement`))
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  expect(await screen.findByTestId('bank-ai-dialog-error')).toHaveTextContent('au moins un type')
  expect(api.calls('POST /app/courses/c1/ai/generate')).toHaveLength(0)

  // Counts per kind, in the server's order; the new kinds are offered.
  for (let i = 0; i < 2; i++) fireEvent.click(screen.getByTestId('bank-ai-dialog-count-single-increment'))
  fireEvent.click(screen.getByTestId('bank-ai-dialog-count-cloze-increment'))
  fireEvent.click(screen.getByTestId('bank-ai-dialog-count-code-increment'))
  expect(screen.getByTestId('bank-ai-dialog-submit')).toHaveTextContent('Générer 4 brouillons')
  fireEvent.change(screen.getByTestId('bank-ai-dialog-topic'), { target: { value: '  Graphes  ' } })
  fireEvent.change(screen.getByTestId('bank-ai-dialog-level'), { target: { value: 'advanced' } })
  fireEvent.change(screen.getByTestId('bank-ai-dialog-language'), { target: { value: 'ar' } })
  fireEvent.change(screen.getByTestId('bank-ai-dialog-tags'), { target: { value: 'Tris, ia, Graphes, tris' } })
  fireEvent.click(screen.getByTestId('bank-ai-dialog-cite'))
  fireEvent.click(screen.getByTestId('bank-ai-dialog-avoid'))
  // A style example from the bank.
  state.bank.push({ id: 'q9', tags: [] })
  fireEvent.click(screen.getByTestId('bank-ai-dialog-examples-toggle'))
  fireEvent.click(await screen.findByTestId('bank-ai-dialog-example-q9'))
  expect(screen.getByTestId('bank-ai-dialog-examples-count')).toHaveTextContent('1 sur 3')
  fireEvent.change(screen.getByTestId('bank-ai-dialog-provider'), { target: { value: 'openai' } })
  fireEvent.change(screen.getByTestId('bank-ai-dialog-class'), { target: { value: 'k1' } })
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  await waitFor(() => expect(screen.queryByTestId('bank-ai-dialog')).toBeNull())
  // The topic trimmed, IA left to the server, no `explain`.
  expect(bodyOf(api, 'POST /app/courses/c1/ai/generate')).toEqual({
    provider: 'openai',
    topic: 'Graphes',
    item_ids: ['p1'],
    example_ids: ['q9'],
    counts: { single: 2, cloze: 1, code: 1 },
    level: 'advanced',
    language: 'ar',
    tags: ['Tris', 'Graphes'],
    cite_source: true,
    avoid_duplicates: true,
    class_id: 'k1',
  })
  expect(await screen.findByText('Génération lancée : les brouillons apparaîtront dans la banque.')).toBeInTheDocument()
  expect(await screen.findByTestId('bank-ai-generation-r1')).toHaveAttribute('data-state', 'running')

  // The request settles: the event refetches the generations and the drafts.
  state.generations = state.generations.map((g) => (g.id === 'r1' ? { ...g, status: 'done', stage: 'done', drafts: 1, dropped: 0, dropped_invalid: 0 } : g))
  state.drafts = [
    draft('d3', {
      request_id: 'r1',
      kind: 'numeric',
      choices: [],
      number: 3.5,
      tolerance: 0.1,
    }),
    ...state.drafts,
  ]
  act(() =>
    events.apply(
      {
        type: 'ai.request_done',
        topic: 'user:p1',
        seq: 1,
        ts: '',
        data: { id: 'r1' },
      },
      app.app.queryClient,
    ),
  )
  await waitFor(() => expect(screen.getByTestId('bank-ai-generation-r1')).toHaveAttribute('data-state', 'ok'))
  expect(await screen.findByTestId('bank-ai-draft-d3-answer')).toHaveTextContent('Réponse : 3,5 (± 0,1)')
})

test.each([
  ['ai_budget_reached', 'Le budget du mois est atteint'],
  ['ai_cap_reached', 'La limite mensuelle'],
  ['ai_rate_limited', 'Trop de demandes'],
  ['ai_no_key', 'Aucune clé pour ce fournisseur'],
])('a refused start (%s) is named in the dialog', async (code, text) => {
  backend({ startError: code })
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-ai-generate'))
  fireEvent.change(await screen.findByTestId('bank-ai-dialog-topic'), {
    target: { value: 'Graphes' },
  })
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  expect(await screen.findByTestId('bank-ai-dialog-error')).toHaveTextContent(text)
  expect(screen.getByTestId('bank-ai-dialog')).toBeInTheDocument()
})

test('without a key of their own, the provider is not marked and the class hint says the org key needs a class', async () => {
  backend({ keys: [] })
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-ai-generate'))
  expect(await screen.findByTestId('bank-ai-dialog-provider')).toHaveValue('openai')
  expect(screen.getByText(/choisissez une classe de ce cours où l’administrateur a activé/)).toBeInTheDocument()
})

test('no AI part when AI is off on the server, or for an impersonating admin', async () => {
  backend({ aiOff: true })
  const off = renderApp('/workspace/org-a/courses/c1?tab=questions')
  expect(await screen.findByTestId('bank')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('bank-list') ?? screen.queryByTestId('bank-empty')).not.toBeNull())
  expect(screen.queryByTestId('bank-ai')).toBeNull()
  off.unmount()

  const { api } = backend({ account: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  await waitFor(() => expect(screen.queryByTestId('bank-list') ?? screen.queryByTestId('bank-empty')).not.toBeNull())
  expect(screen.queryByTestId('bank-ai')).toBeNull()
  expect(api.calls('GET /app/courses/c1/ai/drafts')).toHaveLength(0)
})

test('a draft edited, then accepted: its kind fixed, its choice ids kept, the tag IA left to the server', async () => {
  const { api } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/ai-drafts/d1')
  expect(await screen.findByTestId('question-header')).toHaveTextContent('Brouillon de question (IA)')
  expect(screen.queryByTestId('question-kind')).toBeNull()
  expect(await screen.findByTestId('question-choice-1-text')).toHaveValue('O(n log n)')
  expect(screen.getByTestId('question-save')).toHaveTextContent('Ajouter à la banque')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Ten tags with IA added are too many: said before sending.
  fireEvent.change(screen.getByTestId('question-tags'), {
    target: { value: 'a, b, c, d, e, f, g, h, i, j' },
  })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByTestId('question-save-error')).toHaveTextContent('9 étiquettes au plus')
  expect(api.calls('POST /app/courses/c1/ai/drafts/d1/accept')).toHaveLength(0)

  fireEvent.change(screen.getByTestId('question-tags'), {
    target: { value: 'ia, Tris' },
  })
  fireEvent.change(screen.getByTestId('question-choice-0-text'), {
    target: { value: 'O(n²)' },
  })
  fireEvent.click(screen.getByTestId('question-save'))
  expect(await screen.findByTestId('bank')).toBeInTheDocument()
  const body = bodyOf(api, 'POST /app/courses/c1/ai/drafts/d1/accept') as QuestionInput
  expect(body.kind).toBeUndefined()
  expect(body.tags).toEqual(['Tris'])
  expect(body.choices).toEqual([
    { id: 'd1-a', text: 'O(n²)', correct: false },
    { id: 'd1-b', text: 'O(n log n)', correct: true },
  ])
  expect(await screen.findByText('Question ajoutée à la banque.')).toBeInTheDocument()
})

test('a draft that is gone opens on a note', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/ai-drafts/nope')
  expect(await screen.findByTestId('question-draft-missing')).toHaveTextContent('Ce brouillon n’existe plus')
})

test('a pasted text with a topic as the instruction: sent as text, no pages', async () => {
  const { api } = backend()
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-ai-generate'))
  fireEvent.click(await screen.findByTestId('bank-ai-dialog-source-text'))
  expect(screen.queryByTestId('bank-ai-dialog-page-p1')).toBeNull()
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  expect(await screen.findByTestId('bank-ai-dialog-error')).toHaveTextContent('Choisissez des pages')
  fireEvent.change(screen.getByTestId('bank-ai-dialog-text'), { target: { value: '  Le tri fusion divise.  ' } })
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  await waitFor(() => expect(screen.queryByTestId('bank-ai-dialog')).toBeNull())
  expect(bodyOf(api, 'POST /app/courses/c1/ai/generate')).toEqual({
    provider: 'anthropic',
    text: 'Le tri fusion divise.',
    counts: { single: 3, multiple: 1, true_false: 1 },
    level: 'mixed',
    language: 'fr',
    cite_source: false,
    avoid_duplicates: false,
  })
})

test('the topic source needs a topic', async () => {
  const { api } = backend()
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  fireEvent.click(await screen.findByTestId('bank-ai-generate'))
  fireEvent.click(await screen.findByTestId('bank-ai-dialog-source-topic'))
  fireEvent.click(screen.getByTestId('bank-ai-dialog-submit'))
  expect(await screen.findByTestId('bank-ai-dialog-error')).toHaveTextContent('Indiquez un sujet')
  expect(api.calls('POST /app/courses/c1/ai/generate')).toHaveLength(0)
})

test('a running generation shows its stage and stops on the button; a done one says what was discarded automatically', async () => {
  const { api } = backend({
    generations: [gen('rr', { status: 'running', stage: 'calling', drafts: 0, dropped: 0, dropped_invalid: 0 }), gen('rd', { drafts: 6, dropped: 3, dropped_invalid: 1, dropped_duplicate: 2 })],
  })
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  expect(await screen.findByTestId('bank-ai-generation-rr-state')).toHaveTextContent('L’assistant rédige les questions')
  expect(screen.getByTestId('bank-ai-generation-rr-progress')).toHaveAttribute('role', 'progressbar')
  expect(screen.getByTestId('bank-ai-generation-rd-state')).toHaveTextContent(
    'Brouillons : 6 · écartées automatiquement (réponse invalide) : 1 · écartées automatiquement (doublons) : 2',
  )
  fireEvent.click(screen.getByTestId('bank-ai-generation-rr-cancel'))
  await waitFor(() => expect(screen.getByTestId('bank-ai-generation-rr')).toHaveAttribute('data-state', 'canceled'))
  expect(api.calls('POST /app/courses/c1/ai/generations/rr/cancel')).toHaveLength(1)
  expect(screen.queryByTestId('bank-ai-generation-rr-cancel')).toBeNull()
})

test('the drafts of the new kinds show their blanks, limit, language and notes', async () => {
  backend({
    drafts: [
      draft('c1x', { kind: 'cloze', choices: [], blanks: [{ kind: 'text', accepted: ['fusion', 'merge'] }, { kind: 'list', options: [{ text: 'n', correct: false }, { text: 'n log n', correct: true }] }] }),
      draft('e1', { kind: 'essay', choices: [], max_words: 300, guidance: 'Stabilité' }),
      draft('k1x', { kind: 'code', choices: [], language: 'python', guidance: 'Boucle' }),
    ],
    generations: [],
  })
  renderApp('/workspace/org-a/courses/c1?tab=questions')
  expect(await screen.findByTestId('bank-ai-draft-c1x-blank-0')).toHaveTextContent('Trou 1 : fusion · merge')
  expect(screen.getByTestId('bank-ai-draft-c1x-blank-1')).toHaveTextContent('Trou 2 : n log n')
  expect(screen.getByTestId('bank-ai-draft-e1-max-words')).toHaveTextContent('300 mots au maximum')
  expect(screen.getByTestId('bank-ai-draft-e1-guidance')).toHaveTextContent('Notes pour la correction : Stabilité')
  expect(screen.getByTestId('bank-ai-draft-k1x-language')).toHaveTextContent('Langage : python')
})
