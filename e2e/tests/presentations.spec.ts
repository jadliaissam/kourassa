import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, openClassTab, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Presentations (PR-T04; docs/specs/presentations.md): the professor creates
// a presentation and assigns it to a student; the student uploads a file and
// sets an excused status with a motif; the professor enters marks and
// publishes them; the student sees them only after publishing. A classmate
// who is not assigned does not see the presentation, and the API refuses
// them (404).
const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n',
)

test('a presentation from assignment to published marks, hidden from an unassigned classmate', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-presentations', 'E2E Exposés')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `pres-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Exposés')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Histoire', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (await prof.request.post('/app/classes', { data: { title: 'L3 Histoire', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
    class: { id: string; join_code: string }
  }).class
  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `pres-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `pres-y-${stamp}@e2e.test`)

  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const aminaId = members.find((m) => m.display_name === 'Amina Benali')!.id

  // The professor creates the presentation, its mark category and its group.
  const root = `/app/classes/${cls.id}/presentations`
  const created = (await (await prof.request.post(root, { data: { title: 'Exposé sur Ibn Khaldoun', description: 'Dix minutes.', scheduled_at: null, duration_minutes: 10, room: 'B12' } })).json()) as { presentation: { id: string } }
  const pid = created.presentation.id
  expect((await prof.request.put(`${root}/${pid}/assignees`, { data: { member_ids: [aminaId] } })).status()).toBe(200)
  const cats = (await (await prof.request.put(`${root}/${pid}/categories`, { data: { categories: [{ id: null, name: 'Contenu', max_points: 20 }] } })).json()) as { presentation: { categories: { id: string }[] } }
  const cat = cats.presentation.categories[0]!.id

  // The assigned student sees the tab, uploads a file and excuses herself with a motif.
  await amina.getByTestId('join-home').click()
  await amina.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(amina, 'presentations')
  await amina.getByTestId(`student-presentation-${pid}-open`).click()
  await expect(amina.getByTestId('student-presentation-title')).toHaveText('Exposé sur Ibn Khaldoun')
  await expect(amina.getByTestId('student-presentation-marks-hidden')).toBeVisible()
  await amina.getByTestId('student-presentation-resources-input').setInputFiles({ name: 'plan.pdf', mimeType: 'application/pdf', buffer: PDF })
  await expect(amina.getByTestId('student-presentation-resources-list')).toContainText('plan.pdf')
  await amina.getByTestId('student-presentation-status-select').selectOption('excused')
  await amina.getByTestId('student-presentation-status-apply').click()
  await amina.getByTestId('presentation-motif-text').fill('Rendez-vous médical')
  await amina.getByTestId('presentation-motif-submit').click()
  await expect(amina.getByTestId('student-presentation-status-badge')).toHaveText('Excusé')
  await expect(amina.getByTestId('student-presentation-status-motif')).toContainText('Rendez-vous médical')

  // The professor sees the file and the status, enters the mark and publishes it.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=presentations`)
  await prof.getByTestId(`presentations-p-${pid}-open`).click()
  await expect(prof.getByTestId('presentation-status-badge')).toHaveText('Excusé')
  await prof.getByTestId(`presentation-mark-${aminaId}-${cat}`).fill('16')
  await prof.getByTestId('presentation-marks-save').click()
  await expect(prof.getByTestId(`presentation-marks-${aminaId}-total`)).toContainText('16')

  // Saved but not published: the student still sees no mark.
  await amina.reload()
  await openClassTab(amina, 'presentations')
  await amina.getByTestId(`student-presentation-${pid}-open`).click()
  await expect(amina.getByTestId('student-presentation-marks-hidden')).toBeVisible()
  await expect(amina.getByTestId(`student-presentation-mark-${cat}-value`)).toHaveCount(0)

  await prof.getByTestId('presentation-marks-publish').click()
  await expect(prof.getByTestId('presentation-marks-state')).toHaveText('Publiées')

  // Published: the student sees the mark after a reload.
  await amina.reload()
  await openClassTab(amina, 'presentations')
  await amina.getByTestId(`student-presentation-${pid}-open`).click()
  await expect(amina.getByTestId(`student-presentation-mark-${cat}-value`)).toContainText('16')
  await expect(amina.getByTestId('student-presentation-marks-total')).toContainText('16')

  // The unassigned classmate does not see it, and the API refuses them.
  await youssef.getByTestId('join-home').click()
  await youssef.getByTestId(`home-class-link-${cls.id}`).click()
  await expect(youssef.getByTestId(`student-class-tabs-tab-presentations`).or(youssef.getByTestId('student-class-section-nav-item-presentations'))).toHaveCount(0)
  const mine = (await (await youssef.request.get(`/app/me/classes/${cls.id}/presentations`)).json()) as { presentations: unknown[] }
  expect(mine.presentations).toHaveLength(0)
  expect((await youssef.request.get(`/app/me/classes/${cls.id}/presentations/${pid}`)).status()).toBe(404)
  expect((await youssef.request.put(`/app/me/classes/${cls.id}/presentations/${pid}/status`, { data: { status: 'done', motif: null } })).status()).toBe(404)
  expect((await youssef.request.get(`${root}/${pid}`)).status()).toBe(403)
})
