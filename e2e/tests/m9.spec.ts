import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M9's journey (M9-T08b, the demo checklist in short; docs/releases/v1.6.md),
// against the local fake provider (cmd/aifake), never a real one.
// 1. A professor saves an OpenAI, an Anthropic and a Gemini key (only
//    `•••• last4` afterwards) and tests each; five questions are generated
//    from a page, one invalid draft is dropped, two are accepted into the
//    bank with tag IA, the rest discarded; in the speed grader "Suggérer"
//    gives one level per criterion and a comment, "Appliquer" fills the
//    form and only the professor's save publishes the grade; the class's
//    students see the AI notice until it is turned off; the usage card
//    counts the month; a key pointing to a private address is refused.
// 2. The admin sets an org key and its budget and turns it on for one class;
//    a professor without a key of their own can use AI in that class only,
//    and not at all while the org budget is 0.
// 3. The monthly cap: the request after the limit is refused 429
//    ai_cap_reached (make e2e-local lowers the limit to 20 and the
//    per-minute limit to 100 for this).
// Each item's details are the ai-*.spec files' and the backend's tests.
// Needs AI_KEYRING, the fake (E2E_AI_FAKE_URL) and the mail catcher: skipped
// before any sign-in against production (no mail catcher, no fake).

const aiFake = process.env.E2E_AI_FAKE_URL
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

interface World {
  admin: Page
  orgId: string
  /** A new professor of the org (through the invite), with a course. */
  professor: (name: string) => Promise<{ prof: Page; course: string; post: <T>(url: string, data: unknown) => Promise<T> }>
  semester: string
}

/** `slug`: the org; the org-key test has its own, since the budget is the org's and its test sets it to 0. */
async function world(page: Page, browser: Browser, slug = 'e2e-m9'): Promise<World> {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.skip(!aiFake, 'needs E2E_AI_FAKE_URL (the fake AI provider, make e2e-local)')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, slug, `E2E ${slug.toUpperCase()}`)
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const professor = async (name: string) => {
    const prof = await (await browser.newContext()).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `m9-prof-${unique()}@e2e.test`)}`)
    await prof.getByTestId('invite-name').fill(name)
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const post = async <T,>(url: string, data: unknown): Promise<T> => {
      const res = await prof.request.post(url, { data })
      expect(res.status(), await res.text()).toBeLessThan(300)
      return (await res.json()) as T
    }
    const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Algorithmique', language: 'fr' })).course.id
    return { prof, course, post }
  }
  return { admin: page, orgId, professor, semester: years.years[0]!.semesters[0]!.id }
}

/** Waits for an AI request to settle (the professor's own read of it). */
async function settled(prof: Page, id: string) {
  await expect.poll(async () => ((await (await prof.request.get(`/app/ai/requests/${id}`)).json()) as { status: string }).status, { timeout: 20_000 }).toMatch(/^(done|failed)$/)
}

test('a professor with the three keys generates questions, gets a grading suggestion and sees the usage', async ({ page, browser }) => {
  test.setTimeout(240_000)
  const w = await world(page, browser)
  const { prof, course, post } = await w.professor('E2E M9 Prof')

  // 1. Three keys, each shown by its last four characters only, each tested.
  const secrets = { openai: `sk-e2e-m9-${unique()}-1111`, anthropic: `sk-ant-e2e-m9-${unique()}-2222`, gemini: `AIza-e2e-m9-${unique()}-3333` }
  await prof.goto('/account')
  for (const [provider, secret] of Object.entries(secrets)) {
    await prof.getByTestId(`account-ai-keys-${provider}-add`).click()
    await prof.getByTestId('account-ai-keys-dialog-key').fill(secret)
    if (provider === 'openai') await prof.getByTestId('account-ai-keys-dialog-base-url').fill(aiFake!)
    await prof.getByTestId('account-ai-keys-dialog-submit').click()
    await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
    await expect(prof.getByTestId(`account-ai-keys-${provider}-last4`)).toHaveText(`•••• ${secret.slice(-4)}`)
    await prof.getByTestId(`account-ai-keys-${provider}-test`).click()
    await expect(prof.getByTestId(`account-ai-keys-${provider}-test-result`)).toHaveAttribute('data-state', 'ok')
  }
  await prof.reload()
  for (const secret of Object.values(secrets)) expect(await prof.content()).not.toContain(secret)
  const listed = await (await prof.request.get('/app/ai/keys')).text()
  for (const secret of Object.values(secrets)) expect(listed).not.toContain(secret)

  // 2. Five questions from a page: one invalid draft dropped, two accepted
  // (tag IA first), the rest discarded; nothing in the bank before an accept.
  const section = (await post<{ section: { id: string } }>(`/app/courses/${course}/sections`, { title: 'Tris' })).section.id
  const pageId = (await post<{ item: { id: string } }>(`/app/courses/${course}/sections/${section}/items`, { kind: 'page', title: 'Tri fusion', body_md: 'Le tri fusion découpe le tableau en deux moitiés, les trie, puis les fusionne : O(n log n).' })).item.id
  await prof.goto(`/workspace/${w.orgId}/courses/${course}?tab=questions`)
  await prof.getByTestId('bank-ai-generate').click()
  await prof.getByTestId('bank-ai-dialog-topic').fill('Le tri fusion')
  await prof.getByTestId(`bank-ai-dialog-page-${pageId}`).check()
  for (const k of ['numeric', 'short_text']) await prof.getByTestId(`bank-ai-dialog-count-${k}-increment`).click()
  await prof.getByTestId('bank-ai-dialog-provider').selectOption('openai')
  const [started] = await Promise.all([
    prof.waitForResponse((r) => r.url().endsWith(`/app/courses/${course}/ai/generate`) && r.request().method() === 'POST'),
    prof.getByTestId('bank-ai-dialog-submit').click(),
  ])
  expect(started.status()).toBe(202)
  const { id } = (await started.json()) as { id: string }
  await expect(prof.getByTestId(`bank-ai-generation-${id}-state`)).toHaveText('Brouillons : 5 · écartées automatiquement (réponse invalide) : 1')
  await expect(prof.getByTestId('bank-ai-drafts-count')).toContainText('5 brouillons à revoir')
  const questions = async () => ((await (await prof.request.get(`/app/courses/${course}/questions`)).json()) as { questions: { tags: string[] }[] }).questions
  expect(await questions()).toHaveLength(0)
  await prof.getByTestId('bank-ai-review').click()
  const drafts = prof.getByTestId('drafts-list').locator(':scope > li')
  await expect(drafts).toHaveCount(5)
  const ids = await drafts.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('drafts-item-', '')))
  for (const d of ids.slice(0, 2)) {
    await prof.getByTestId('drafts-detail-accept').click()
    await expect(prof.getByTestId(`drafts-item-${d}`)).toHaveCount(0)
  }
  for (const d of ids.slice(2)) {
    await prof.getByTestId('drafts-detail-discard').click()
    await expect(prof.getByTestId(`drafts-item-${d}`)).toHaveCount(0)
  }
  const bank = await questions()
  expect(bank).toHaveLength(2)
  expect(bank.every((q) => q.tags[0] === 'IA')).toBe(true)

  // 3. A class with a rubric-graded report: "Suggérer", "Appliquer", then the professor's own save.
  const cls = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 M9', course_id: course, semester_id: w.semester, join_auto_approve: true })).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Devoirs', weight: 1 })).categories[0]!.id
  const levels = (points: number[]) => points.map((p, i) => ({ title: ['Insuffisant', 'Passable', 'Bien'][i], description: '', points: p }))
  const rubric = (await post<{ rubric: { id: string } }>('/app/rubrics', { title: 'Rapport', description: '', criteria: [{ title: 'Fond', description: '', levels: levels([0, 4, 10]) }, { title: 'Forme', description: '', levels: levels([0, 3, 6]) }] })).rubric
  const assignment = (await post<{ assignment: { id: string } }>(`${root}/assignments`, { title: 'Rapport de projet', max_points: 20, category_id: category, opens_at: '', closes_at: `${day(7)}T18:00`, body_md: 'Rendez votre rapport.' })).assignment.id
  await post(`${root}/assignments/${assignment}/open`, {})
  expect((await prof.request.put(`${root}/assignments/${assignment}/rubric`, { data: { rubric_id: rubric.id } })).status()).toBe(200)
  const student = await joinAs(browser, cls.join_code, 'Yasmine Tazi', `m9-student-${unique()}@e2e.test`)
  const saved = await student.request.put(`/app/me/classes/${cls.id}/assignments/${assignment}/submission`, { data: { rev: 0, text_md: 'Rapport de Yasmine Tazi : architecture hexagonale, tests et CI.', file_ids: [] } })
  expect(saved.status(), await saved.text()).toBeLessThan(300)

  await prof.goto(`/workspace/${w.orgId}/classes/${cls.id}/assignments/${assignment}/grade`)
  await expect(prof.getByTestId('grader-name')).toHaveText('Yasmine Tazi')
  await prof.getByTestId('grader-ai-provider').selectOption('openai')
  await prof.getByTestId('grader-ai-suggest').click()
  await expect(prof.getByTestId('grader-ai-suggestion')).toHaveAttribute('data-state', 'ok')
  await expect(prof.getByTestId('grader-ai-points')).toHaveText('Note proposée : 16 / 20')
  const grading = async () => ((await (await prof.request.get(`${root}/assignments/${assignment}/grading`)).json()) as { students: { value: number | null }[] }).students[0]!
  expect((await grading()).value).toBeNull()
  await prof.getByTestId('grader-ai-apply').click()
  await expect(prof.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'true')
  await expect(prof.getByTestId('grader-comment')).toHaveValue(/Réponse claire/)
  expect((await grading()).value).toBeNull()
  await prof.getByTestId('grader-comment').focus()
  await prof.getByTestId('grader-comment').blur()
  await expect(prof.getByTestId('grader-status')).toHaveText('Enregistré')
  await expect.poll(async () => (await grading()).value).toBe(16)

  // 4. The class's student sees the AI notice; turned off, it is gone.
  await student.goto(`/home/classes/${cls.id}`)
  await expect(student.getByTestId('student-class-ai-notice')).toBeVisible()
  await prof.goto(`/workspace/${w.orgId}/classes/${cls.id}?tab=settings`)
  await prof.getByTestId('class-ai-language').selectOption('ar')
  await expect.poll(async () => ((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: { ai_language: string } }).class.ai_language).toBe('ar')
  await prof.getByTestId('class-ai-notice').click()
  await expect.poll(async () => ((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: { ai_notice_enabled: boolean } }).class.ai_notice_enabled).toBe(false)
  await student.reload()
  await expect(student.getByTestId('student-class-header-title')).toHaveText('L3 M9')
  await expect(student.getByTestId('student-class-ai-notice')).toHaveCount(0)

  // 5. The usage card: three key tests, one generation, one suggestion.
  await prof.goto('/account')
  await expect(prof.getByTestId('account-ai-usage-requests-value')).toHaveText(/^5 \/ \d/)
  await expect(prof.getByTestId('account-ai-usage-tokens-in-value')).toHaveText(/^1\s?636$/)
  await expect(prof.getByTestId('account-ai-usage-tokens-out-value')).toHaveText('759')

  // 6. A key pointing to a private address (the cloud metadata one) is refused at the call.
  const put = await prof.request.put('/app/ai/keys/openai', { data: { key: `sk-e2e-m9-private-${unique()}`, label: '', model: 'gpt-4.1-mini', base_url: 'https://169.254.169.254/v1' } })
  expect(put.status()).toBe(200)
  await prof.reload()
  await prof.getByTestId('account-ai-keys-openai-test').click()
  const result = prof.getByTestId('account-ai-keys-openai-test-result')
  await expect(result).toHaveAttribute('data-state', 'failed')
  await expect(result).toContainText('cette adresse d’API est refusée')
})

test('the org key serves only the class the admin turned it on for, and only within the budget', async ({ page, browser }) => {
  test.setTimeout(180_000)
  const w = await world(page, browser, `e2e-m9-${Date.now().toString(36)}`)
  const { prof, course, post } = await w.professor('E2E M9 Org')
  const orgKey = `sk-e2e-m9-org-${unique()}`
  const key = await page.request.put(`/app/admin/orgs/${w.orgId}/ai/keys/openai`, { data: { key: orgKey, label: '', model: 'gpt-4.1-mini', base_url: aiFake } })
  expect(key.status(), await key.text()).toBe(200)
  const budget = (tokens: number) => page.request.put(`/app/admin/orgs/${w.orgId}/ai/budget`, { data: { monthly_tokens: tokens } })
  expect((await budget(0)).status()).toBe(200)

  const mk = async (title: string) => (await post<{ class: { id: string } }>('/app/classes', { title, course_id: course, semester_id: w.semester })).class.id
  const [on, off] = [await mk('M9 avec clé'), await mk('M9 sans clé')]
  expect((await page.request.put(`/app/admin/orgs/${w.orgId}/ai/classes/${on}`, { data: { org_key_enabled: true } })).status()).toBe(200)

  const generate = (classId?: string) =>
    prof.request.post(`/app/courses/${course}/ai/generate`, { data: { provider: 'openai', topic: 'Le tri fusion', kinds: ['single'], count: 2, language: 'fr', ...(classId ? { class_id: classId } : {}) } })
  const code = async (r: Awaited<ReturnType<typeof generate>>) => ((await r.json()) as { error: { code: string } }).error.code

  // The key is not the professor's: no class, no key; a class without the switch, none either.
  const noKey = async (r: Awaited<ReturnType<typeof generate>>) => {
    expect(r.status()).toBe(409)
    expect(await code(r)).toBe('ai_no_key')
  }
  await noKey(await generate())
  await noKey(await generate(off))
  // The switch is on but the org's budget is 0: nothing served.
  const refused = await generate(on)
  expect(refused.status()).toBe(429)
  expect(await code(refused)).toBe('ai_budget_reached')
  // A budget: the class is served, the other still is not.
  expect((await budget(1_000_000)).status()).toBe(200)
  const ok = await generate(on)
  expect(ok.status(), await ok.text()).toBe(202)
  const { id } = (await ok.json()) as { id: string }
  await settled(prof, id)
  expect(await (await prof.request.get(`/app/ai/requests/${id}`)).json()).toMatchObject({ kind: 'generate', status: 'done' })
  await noKey(await generate(off))
  // The org's usage counts it, under the professor.
  const usage = (await (await page.request.get(`/app/admin/orgs/${w.orgId}/ai/usage`)).json()) as { requests: number; rows: { professor_name: string }[] }
  expect(usage.requests).toBeGreaterThanOrEqual(1)
  expect(usage.rows.some((r) => r.professor_name === 'E2E M9 Org')).toBe(true)
  expect(await (await page.request.get(`/app/admin/orgs/${w.orgId}/ai/keys`)).text()).not.toContain(orgKey)
})

test('the monthly cap refuses the request after the limit', async ({ page, browser }) => {
  test.setTimeout(180_000)
  const w = await world(page, browser)
  const { prof } = await w.professor('E2E M9 Cap')
  expect((await prof.request.put('/app/ai/keys/openai', { data: { key: `sk-e2e-m9-cap-${unique()}`, label: '', model: 'gpt-4.1-mini', base_url: aiFake } })).status()).toBe(200)
  const limit = ((await (await prof.request.get('/app/ai/usage')).json()) as { monthly_requests_limit: number }).monthly_requests_limit
  test.skip(limit > 50, 'the monthly limit is the default (300): make e2e-local sets AI_MONTHLY_REQUESTS=20')

  for (let i = 0; i < limit; i++) {
    const res = await prof.request.post('/app/ai/keys/openai/test')
    expect(res.status(), `request ${i + 1}: ${await res.text()}`).toBe(202)
    await settled(prof, ((await res.json()) as { id: string }).id)
  }
  const over = await prof.request.post('/app/ai/keys/openai/test')
  expect(over.status()).toBe(429)
  expect(((await over.json()) as { error: { code: string } }).error.code).toBe('ai_cap_reached')

  await prof.goto('/account')
  await expect(prof.getByTestId('account-ai-usage-requests-value')).toHaveText(new RegExp(`^${limit} / ${limit}$`))
  await expect(prof.getByTestId('account-ai-usage-cap')).toBeVisible()
  await prof.getByTestId('account-ai-keys-openai-test').click()
  await expect(prof.getByTestId('account-ai-keys-openai-test-result')).toContainText('La limite mensuelle de demandes')
})
