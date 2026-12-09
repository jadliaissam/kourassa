import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// AI grading suggestions in the assignment's speed grader (M9-T05b;
// docs/specs/ai.md "Suggestion screens"), against the local fake provider
// (cmd/aifake): with a rubric it answers each criterion's highest level plus
// one repeat (dropped) and a comment. "Appliquer" fills the form; nothing is
// stored until the grader's usual save (moving on). The student's name never
// reaches the provider (checked server side, M9-T05a). Needs AI_KEYRING, the
// fake (E2E_AI_FAKE_URL) and the mail catcher.

const aiFake = process.env.E2E_AI_FAKE_URL
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

test('a professor asks for a suggestion, applies it, and the usual save stores the grade', async ({ page, browser }) => {
  test.setTimeout(120_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor and the student')
  test.skip(!aiFake, 'needs E2E_AI_FAKE_URL (the fake AI provider, make e2e-local)')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-sug-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Correction')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const post = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.post(url, { data })
    expect(res.status(), await res.text()).toBeLessThan(300)
    return (await res.json()) as T
  }
  const key = `sk-e2e-sug-${unique()}`
  expect((await prof.request.put('/app/ai/keys/openai', { data: { key, label: '', model: 'gpt-4.1-mini', base_url: aiFake } })).status()).toBe(200)
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Génie logiciel', language: 'fr' })).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 GL IA', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true })).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Devoirs', weight: 1 })).categories[0]!.id
  const levels = (points: number[]) => points.map((p, i) => ({ title: ['Insuffisant', 'Passable', 'Bien'][i], description: '', points: p }))
  const rubric = (
    await post<{ rubric: { id: string } }>('/app/rubrics', {
      title: 'Rapport',
      description: '',
      criteria: [
        { title: 'Fond', description: '', levels: levels([0, 4, 10]) },
        { title: 'Forme', description: '', levels: levels([0, 3, 6]) },
      ],
    })
  ).rubric
  const assignment = (await post<{ assignment: { id: string } }>(`${root}/assignments`, { title: 'Rapport de projet', max_points: 20, category_id: category, opens_at: '', closes_at: `${day(7)}T18:00`, body_md: 'Rendez votre rapport.' })).assignment.id
  await post(`${root}/assignments/${assignment}/open`, {})
  expect((await prof.request.put(`${root}/assignments/${assignment}/rubric`, { data: { rubric_id: rubric.id } })).status()).toBe(200)

  // The student submits a text naming themself.
  const email = `ai-sug-${unique()}@e2e.test`
  const s = await joinAs(browser, cls.join_code, 'Yasmine Tazi', email)
  const saved = await s.request.put(`/app/me/classes/${cls.id}/assignments/${assignment}/submission`, { data: { rev: 0, text_md: 'Rapport de Yasmine Tazi : architecture hexagonale, tests et CI.', file_ids: [] } })
  expect(saved.status(), await saved.text()).toBeLessThan(300)

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/assignments/${assignment}/grade`)
  await expect(prof.getByTestId('grader-name')).toHaveText('Yasmine Tazi')
  await expect(prof.getByTestId('grader-ai-provider')).toHaveValue('openai')
  const [started] = await Promise.all([
    prof.waitForResponse((r) => r.url().endsWith('/ai/suggest') && r.request().method() === 'POST'),
    prof.getByTestId('grader-ai-suggest').click(),
  ])
  expect(started.status()).toBe(202)

  // Live: the suggestion settles without a reload.
  await expect(prof.getByTestId('grader-ai-suggestion')).toHaveAttribute('data-state', 'ok')
  await expect(prof.getByTestId('grader-ai-points')).toHaveText('Note proposée : 16 / 20')
  await expect(prof.getByTestId('grader-ai-c0-level')).toContainText('Fond : Bien')
  await expect(prof.getByTestId('grader-ai-dropped')).toHaveText('1 proposition écartée (niveau inconnu)')
  // Nothing graded by the AI.
  const grading = async () => ((await (await prof.request.get(`${root}/assignments/${assignment}/grading`)).json()) as { students: { value: number | null; comment: string }[] }).students[0]!
  expect((await grading()).value).toBeNull()

  await prof.getByTestId('grader-ai-apply').click()
  await expect(prof.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'true')
  await expect(prof.getByTestId('grader-c1-l2')).toHaveAttribute('aria-pressed', 'true')
  await expect(prof.getByTestId('grader-comment')).toHaveValue(/Réponse claire/)
  expect((await grading()).value).toBeNull()

  // The professor's usual save: leaving the comment field saves the grade.
  await prof.getByTestId('grader-comment').focus()
  await prof.getByTestId('grader-comment').blur()
  await expect(prof.getByTestId('grader-status')).toHaveText('Enregistré')
  await expect.poll(async () => (await grading()).value).toBe(16)
  expect((await grading()).comment).toContain('Réponse claire')
  expect(await prof.content()).not.toContain(key)

  // In Arabic, the panel follows the language.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('grader-ai-title')).toHaveText('المساعد الذكي')
})
