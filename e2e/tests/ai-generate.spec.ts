import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// AI question generation in the bank (M9-T04b; docs/specs/ai.md "Generation
// screens"), against the local fake provider (cmd/aifake): it answers six
// questions, one of them invalid, so a generation of seven (the dialog defaults plus two kinds) keeps
// five drafts and drops one. One draft is accepted as is, one edited then
// accepted (both tagged IA in the bank), one discarded. Needs AI_KEYRING,
// the fake (E2E_AI_FAKE_URL) and the mail catcher.

const aiFake = process.env.E2E_AI_FAKE_URL
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

test('a professor generates questions from a page, accepts, edits and discards drafts', async ({ page, browser }) => {
  test.setTimeout(120_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  test.skip(!aiFake, 'needs E2E_AI_FAKE_URL (the fake AI provider, make e2e-local)')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-gen-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Génération')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // An OpenAI-compatible key on the fake, a course with one page.
  const key = `sk-e2e-gen-${unique()}`
  expect((await prof.request.put('/app/ai/keys/openai', { data: { key, label: '', model: 'gpt-4.1-mini', base_url: aiFake } })).status()).toBe(200)
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algorithmique', language: 'fr' } })).json()) as { course: { id: string } }).course
  const section = ((await (await prof.request.post(`/app/courses/${course.id}/sections`, { data: { title: 'Tris' } })).json()) as { section: { id: string } }).section
  const created = await prof.request.post(`/app/courses/${course.id}/sections/${section.id}/items`, {
    data: { kind: 'page', title: 'Tri fusion', body_md: 'Le tri fusion découpe le tableau en deux moitiés, les trie, puis les fusionne : O(n log n).' },
  })
  expect(created.status()).toBe(201)
  const pageId = ((await created.json()) as { item: { id: string } }).item.id

  await prof.goto(`/workspace/${orgId}/courses/${course.id}?tab=questions`)
  await expect(prof.getByTestId('bank-ai-drafts-empty')).toHaveText('Aucun brouillon en attente.')
  await prof.getByTestId('bank-ai-generate').click()
  await prof.getByTestId('bank-ai-dialog-topic').fill('Le tri fusion')
  await prof.getByTestId(`bank-ai-dialog-page-${pageId}`).check()
  for (const k of ['numeric', 'short_text']) await prof.getByTestId(`bank-ai-dialog-count-${k}-increment`).click()
  await expect(prof.getByTestId('bank-ai-dialog-provider')).toHaveValue('openai')
  const [started] = await Promise.all([
    prof.waitForResponse((r) => r.url().endsWith(`/app/courses/${course.id}/ai/generate`) && r.request().method() === 'POST'),
    prof.getByTestId('bank-ai-dialog-submit').click(),
  ])
  expect(started.status()).toBe(202)
  const { id } = (await started.json()) as { id: string }

  // Live: the generation settles and its drafts appear without a reload.
  const generation = prof.getByTestId(`bank-ai-generation-${id}`)
  await expect(generation).toHaveAttribute('data-state', 'ok')
  await expect(prof.getByTestId(`bank-ai-generation-${id}-state`)).toHaveText('Brouillons : 5 · écartées automatiquement (réponse invalide) : 1')
  await expect(prof.getByTestId('bank-ai-drafts-count')).toContainText('5 brouillons à revoir')
  // Nothing is in the bank yet.
  expect(((await (await prof.request.get(`/app/courses/${course.id}/questions`)).json()) as { questions: unknown[] }).questions).toHaveLength(0)

  // The review screen: the drafts, the first one in view.
  await prof.getByTestId('bank-ai-review').click()
  const drafts = prof.getByTestId('drafts-list').locator(':scope > li')
  await expect(drafts).toHaveCount(5)
  const draftIds = await drafts.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('drafts-item-', '')))
  const [first, second, third] = draftIds as [string, string, string]
  await expect(prof.getByTestId('drafts-detail')).toHaveAttribute('data-draft', first)

  // 1. Accepted as generated: the next draft is in view.
  await prof.getByTestId('drafts-detail-accept').click()
  await expect(prof.getByTestId(`drafts-item-${first}`)).toHaveCount(0)
  await expect(prof.getByTestId('drafts-detail')).toHaveAttribute('data-draft', second)
  expect(((await (await prof.request.get(`/app/courses/${course.id}/questions`)).json()) as { questions: unknown[] }).questions).toHaveLength(1)

  // 2. Edited, then accepted: back on the review with the next draft in view, two questions tagged IA.
  await prof.mouse.move(0, 0)
  await prof.getByTestId('drafts-detail-edit').click()
  await expect(prof.getByTestId('question-header')).toContainText('Brouillon de question (IA)')
  await prof.getByTestId('question-points').fill('2')
  await prof.getByTestId('question-tags').fill('Tris')
  await prof.getByTestId('question-save').click()
  await expect(prof.getByTestId('drafts-list')).toBeVisible()
  await expect(prof.getByTestId(`drafts-item-${second}`)).toHaveCount(0)
  await expect(prof.getByTestId('drafts-detail')).toHaveAttribute('data-draft', third)
  const bank = (await (await prof.request.get(`/app/courses/${course.id}/questions`)).json()) as { questions: { tags: string[]; points: number }[] }
  expect(bank.questions).toHaveLength(2)
  expect(bank.questions.every((q) => q.tags[0] === 'IA')).toBe(true)
  expect(bank.questions.some((q) => q.points === 2 && q.tags.includes('Tris'))).toBe(true)

  // 3. Discarded: gone, never in the bank.
  await prof.getByTestId('drafts-detail-discard').click()
  await expect(prof.getByTestId(`drafts-item-${third}`)).toHaveCount(0)
  await expect(prof.getByTestId('drafts-list').locator(':scope > li')).toHaveCount(2)
  expect((await prof.request.post(`/app/courses/${course.id}/ai/drafts/${third}/accept`)).status()).toBe(404)
  // The key is in no page.
  expect(await prof.content()).not.toContain(key)

  // In Arabic, the panel follows the language.
  await prof.getByTestId('drafts-crumbs-item-bank').click()
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('bank-ai-title')).toHaveText('المساعد الذكي: مسودات الأسئلة')
})
