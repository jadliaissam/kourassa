import { expect, test, type APIResponse, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Global surveys (SG-T06; docs/plans/SURVEYS-GLOBAL.md): a professor-level
// "Sondages" page, a public link with a validity date, anonymous answers with
// no account, the anonymity floor, a CSV export with no identity column,
// isolation (another professor 404, a student 403), the class feature called
// "Polls" with the student banner, and the org switch.
//
// The rate limits are not exercised here: scripts/e2e-local.sh raises every
// one of them (SURVEY_PUBLIC_*, PUBLIC_*, LOGIN_*) so the suite's many
// requests from one IP do not hit them; they are covered by the server tests.

const json = async <T>(res: APIResponse, status: number): Promise<T> => {
  expect(res.status(), await res.text()).toBe(status)
  return (await res.json()) as T
}

/** A professor of the org, created from an invite and signed in on a fresh context. */
async function newProfessor(browser: Browser, admin: Page, orgId: string, first: string): Promise<Page> {
  const p = await (await browser.newContext()).newPage()
  await p.goto(`/invite#${await invite(admin, orgId, `gs-${first.toLowerCase()}-${Date.now()}@e2e.test`)}`)
  await p.getByTestId('invite-name-first').fill(`Test ${first}`)
  await p.getByTestId('invite-name-last').fill('Prof')
  await p.getByTestId('invite-password').fill('e2e-prof-password')
  await p.getByTestId('invite-submit').click()
  await expect(p.getByTestId('classes-to-courses')).toBeVisible()
  return p
}

/** A datetime-local value `days` from now. */
function localIn(days: number): string {
  const d = new Date(Date.now() + days * 86_400_000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

test('global surveys: build, public answers, floor, export, isolation, polls, org switch', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(240_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-gsurveys', 'E2E Sondages')
  await ensureSemester(page, orgId)
  const prof = await newProfessor(browser, page, orgId, 'Alpha')
  const other = await newProfessor(browser, page, orgId, 'Beta')

  // The org switch is off: the professor sees the notice and cannot create (API 409).
  expect((await page.request.put(`/app/admin/orgs/${orgId}/public-surveys`, { data: { enabled: false } })).status()).toBe(200)
  await prof.goto(`/workspace/${orgId}/surveys`)
  await expect(prof.getByTestId('global-surveys-off')).toBeVisible()
  await expect(prof.getByTestId('global-surveys-new')).toHaveCount(0)
  const refused = await json<{ error: { code: string } }>(await prof.request.post('/app/global-surveys', { data: { title: 'Non', anonymous: true } }), 409)
  expect(refused.error.code).toBe('public_surveys_off')
  // The platform admin turns it on.
  expect((await page.request.put(`/app/admin/orgs/${orgId}/public-surveys`, { data: { enabled: true } })).status()).toBe(200)

  // The professor opens "Sondages" from the nav, outside any class, and creates a blank survey.
  await prof.goto(`/workspace/${orgId}`)
  await prof.getByTestId('prof-shell-rail-item-surveys').click()
  await expect(prof.getByTestId('global-surveys-title')).toHaveText('Sondages')
  await prof.getByTestId('global-surveys-new').or(prof.getByTestId('global-surveys-empty-new')).first().click()
  await prof.getByTestId('global-surveys-form-name').fill('Habitudes de lecture')
  await prof.getByTestId('global-surveys-form-submit').click()
  await expect(prof.getByTestId('survey-title')).toHaveText('Habitudes de lecture')
  const label = prof.getByTestId(/^survey-q-u\d+-label$/)
  await prof.getByTestId('survey-palette-short_text').click()
  await label.fill('Avis')
  await prof.getByTestId(/^survey-q-u\d+-required$/).check()
  await prof.getByTestId('survey-palette-number').click()
  await label.fill('Note')
  await prof.getByTestId('survey-builder-save').click()
  await expect(prof.getByTestId('survey-builder-dirty')).toHaveCount(0)

  const base = '/app/global-surveys'
  const list = await json<{ surveys: { id: string }[]; public_allowed: boolean }>(await prof.request.get(base), 200)
  expect(list.public_allowed).toBe(true)
  expect(list.surveys).toHaveLength(1)
  const sid = list.surveys[0]!.id

  // The validity date is prefilled (30 days) on the access tab; the professor sets another one and saves it, then opens.
  await prof.getByTestId('survey-tab-access').click()
  await expect(prof.getByTestId('survey-validity-input')).not.toHaveValue('')
  await prof.getByTestId('survey-validity-input').fill(localIn(20))
  await prof.getByTestId('survey-validity-save').click()
  await expect(prof.getByTestId('survey-validity-save')).toHaveCount(0)
  await expect(prof.getByTestId('survey-open')).toBeEnabled()
  await prof.getByTestId('survey-open').click()
  await expect(prof.getByTestId('survey-close')).toBeVisible()

  const detail = async () => (await json<{ survey: { state: string; public_link: { path: string } } }>(await prof.request.get(`${base}/${sid}`), 200)).survey
  const link1 = (await detail()).public_link.path
  expect(link1).toMatch(/^\/s\/[\w-]{32,64}$/)

  const gone = async (path: string) => {
    const ctx = await browser.newContext()
    const p = await ctx.newPage()
    await p.goto(path)
    await expect(p.getByTestId('public-survey-gone')).toBeVisible()
    await ctx.close()
  }
  const answerPublic = async (path: string, text: string) => {
    const ctx = await browser.newContext()
    const p = await ctx.newPage()
    await p.goto(path)
    await expect(p.getByTestId('public-survey-password-note')).toContainText('mot de passe')
    await p.getByTestId('public-survey-form-q-avis-input').fill(text)
    await p.getByTestId('public-survey-form-submit').click()
    await expect(p.getByTestId('public-survey-thanks')).toBeVisible()
    expect((await p.request.get('/app/me')).status()).toBe(401)
    return { ctx, p }
  }

  // The first respondent (proof of work on, solved by the page) answers; the same device cannot answer twice.
  const first = await answerPublic(link1, 'Je lis le soir')
  await first.p.goto(link1)
  await first.p.getByTestId('public-survey-form-q-avis-input').fill('Encore moi')
  await first.p.getByTestId('public-survey-form-submit').click()
  await expect(first.p.getByTestId('public-survey-already')).toBeVisible()
  await first.ctx.close()

  // A sondage has no floor: the first answer shows at once.
  await prof.getByTestId('survey-results').click()
  await expect(prof.getByTestId('results-counts')).toBeVisible()
  await expect(prof.getByTestId('results-withheld')).toHaveCount(0)
  const early = await json<{ results: { counts: { responses: number; withheld: number } } }>(await prof.request.get(`${base}/${sid}/results`), 200)
  expect(early.results.counts.responses).toBe(1)
  expect(early.results.counts.withheld).toBe(0)

  // Paused: refuses; resumed: answers. A regenerated link stops the old one at once.
  await json(await prof.request.put(`${base}/${sid}/public-link`, { data: { paused: true } }), 200)
  await gone(link1)
  await json(await prof.request.put(`${base}/${sid}/public-link`, { data: { paused: false } }), 200)
  const regen = await json<{ survey: { public_link: { path: string } } }>(await prof.request.post(`${base}/${sid}/public-link/token`), 200)
  const link2 = regen.survey.public_link.path
  expect(link2).not.toBe(link1)
  await gone(link1)

  // Four more answers, each from a fresh browser context (proof of work off to keep the run short).
  await json(await prof.request.put(`${base}/${sid}/access`, { data: { access: 'public', public_cap: 5, proof_of_work: false } }), 200)
  for (const text of ['Un roman par mois', 'Surtout des essais', 'Peu', 'Beaucoup']) await (await answerPublic(link2, text)).ctx.close()
  // The cap of five is reached: the link refuses a sixth respondent.
  await gone(link2)
  expect((await prof.request.get(`/public/surveys/${link2.slice(3)}`)).status()).toBe(404)

  // Five answers: the counts show (UI and API).
  const res = await json<{ results: { counts: { responses: number; withheld: number } } }>(await prof.request.get(`${base}/${sid}/results`), 200)
  expect(res.results.counts.responses).toBe(5)
  expect(res.results.counts.withheld).toBe(0)
  await prof.goto(`/workspace/${orgId}/surveys/${sid}`)
  await prof.getByTestId('survey-results').click()
  await expect(prof.getByTestId('results-count-responses')).toContainText('5')
  await expect(prof.getByTestId('results-withheld')).toHaveCount(0)

  // Export (CSV): the renamed column, the answers, and no identity column.
  const csvRes = await prof.request.post(`${base}/${sid}/export`, { data: { config: { columns: [{ source: 'avis', name: 'avis_lecteur' }], format: { type: 'csv' } } } })
  expect(csvRes.status(), await csvRes.text()).toBe(200)
  expect(csvRes.headers()['content-type']).toContain('text/csv')
  const lines = (await csvRes.text()).replace(/^﻿/, '').trim().split(/\r?\n/)
  expect(lines[0]).toBe('avis_lecteur')
  expect(lines.slice(1).sort()).toEqual(['Beaucoup', 'Je lis le soir', 'Peu', 'Surtout des essais', 'Un roman par mois'].sort())
  const full = (await (await prof.request.post(`${base}/${sid}/export`, { data: {} })).text()).split(/\r?\n/)[0]!.toLowerCase()
  for (const id of ['student', 'member', 'email', 'name', 'nom', 'account']) expect(full).not.toContain(id)
  const identity = await prof.request.post(`${base}/${sid}/export`, { data: { config: { columns: [{ source: '_student_name' }], format: { type: 'csv' } } } })
  expect(identity.status()).toBe(400)
  // No respondents route exists for a global survey.
  expect((await prof.request.get(`${base}/${sid}/respondents`)).status()).toBe(404)

  // Isolation: another professor of the org gets 404 on the survey, and does not list it.
  expect((await other.request.get(`${base}/${sid}`)).status()).toBe(404)
  expect((await other.request.get(`${base}/${sid}/results`)).status()).toBe(404)
  expect((await other.request.post(`${base}/${sid}/export`, { data: {} })).status()).toBe(404)
  expect((await json<{ surveys: unknown[] }>(await other.request.get(base), 200)).surveys).toHaveLength(0)

  // A class with a student: the student gets 403 and has no "Sondages" nav.
  const course = (await json<{ course: { id: string } }>(await prof.request.post('/app/courses', { data: { title: 'Lecture', language: 'fr' } }), 201)).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (await json<{ class: { id: string; join_code: string } }>(
    await prof.request.post('/app/classes', { data: { title: 'L3 Lecture', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } }),
    201,
  )).class
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `gs-a-${Date.now()}@e2e.test`)
  await amina.setViewportSize({ width: 1280, height: 900 })
  expect((await amina.request.get(base)).status()).toBe(403)
  expect((await amina.request.get(`${base}/${sid}`)).status()).toBe(403)
  await expect(amina.getByTestId('prof-shell-rail-item-surveys')).toHaveCount(0)
  await expect(amina.getByText('Sondages', { exact: true })).toHaveCount(0)

  // The class feature is "Polls": the professor's tab, then an open poll shows the student banner and the "Polls" tab.
  const root = `/app/classes/${cls.id}/surveys`
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=surveys`)
  await expect(prof.getByRole('tab', { name: 'Polls' }).or(prof.getByText('Polls', { exact: true }).first()).first()).toBeVisible()
  const poll = (await json<{ survey: { id: string } }>(await prof.request.post(root, { data: { title: 'Avis sur le cours' } }), 201)).survey.id
  await json(await prof.request.put(`${root}/${poll}/form`, { data: { pages: [{ title: '', questions: [{ id: null, key: 'avis', type: 'short_text', label: 'Avis', required: true, settings: {} }] }] } }), 200)
  await json(await prof.request.post(`${root}/${poll}/open`), 200)
  await amina.getByTestId('join-home').click()
  await amina.getByTestId(`home-class-link-${cls.id}`).click()
  await expect(amina.getByTestId('student-polls-banner')).toBeVisible()
  await expect(amina.getByTestId('student-polls-banner-count')).toContainText('1 poll ouvert')
  await expect(amina.getByTestId('student-class-tabs-tab-surveys')).toHaveText(/Polls/)
  await amina.getByTestId('student-polls-banner-open').click()
  await expect(amina.getByTestId(`student-survey-${poll}-open`)).toBeVisible()
  await amina.getByTestId(`student-survey-${poll}-open`).click()
  await amina.getByTestId('student-survey-form-q-avis-input').fill('Très bien')
  await amina.getByTestId('student-survey-form-submit').click()
  await expect(amina.getByTestId('student-survey-thanks')).toBeVisible()
  // Answered: the banner is gone on the class page.
  await amina.getByTestId('student-class-tabs-tab-overview').click()
  await expect(amina.getByTestId('student-polls-banner')).toHaveCount(0)

  // The org switch off: the link answers 404 (API and page), writes are refused.
  expect((await page.request.put(`/app/admin/orgs/${orgId}/public-surveys`, { data: { enabled: false } })).status()).toBe(200)
  await json<{ surveys: unknown[]; public_allowed: boolean }>(await prof.request.get(base), 200).then((b) => expect(b.public_allowed).toBe(false))
  await expect.poll(async () => (await prof.request.get(`/public/surveys/${link2.slice(3)}`)).status()).toBe(404)
  await gone(link2)
})
