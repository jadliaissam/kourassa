import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The student materials reader (M2-T07): the professor releases a section on
// the class's Materials tab; the student, on the class page, sees it appear
// without a reload, reads its page and marks it done. The professor and the
// student's verification code come from the mail catcher. The professor then
// sees the progress (M2-T08).
test('a released section reaches the student live, who reads it and marks it done', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-materials', 'E2E Materials')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `materials-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E Materials Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // A course with a section and a page, and a class that admits at once.
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course.id
  const section = ((await (await prof.request.post(`/app/courses/${course}/sections`, { data: { title: 'Introduction' } })).json()) as { section: { id: string } })
    .section.id
  const itemRes = await prof.request.post(`/app/courses/${course}/sections/${section}/items`, {
    data: { kind: 'page', title: 'Bienvenue', body_md: '# Bienvenue\n\nLe plan du semestre.' },
  })
  expect(itemRes.status()).toBe(201)
  const item = ((await itemRes.json()) as { item: { id: string } }).item.id
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const res = await prof.request.post('/app/classes', { data: { title: 'L3 Supports', course_id: course, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(res.status()).toBe(201)
  const cls = ((await res.json()) as { class: { id: string; join_code: string } }).class

  // The student joins from a phone; the professor approves.
  const student = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  const email = `materials-student-${Date.now()}@e2e.test`
  await student.goto(`/join?code=${cls.join_code}`)
  await student.getByTestId('join-signup').click()
  await student.getByTestId('signup-name').fill('Yassine Alaoui')
  await student.getByTestId('signup-email').fill(email)
  await student.getByTestId('signup-password').fill('e2e-student-password')
  await student.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await student.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await student.getByTestId('verify-submit').click()
  await student.getByTestId('join-submit').click()
  await expect(student.getByTestId('join-status')).toBeVisible()
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}`)
  await prof.getByTestId('join-queue-approve').click()
  await expect(prof.getByTestId('join-queue')).toHaveCount(0)

  // Nothing released yet.
  await student.goto(`/home/classes/${cls.id}`)
  await expect(student.getByTestId('student-materials-empty')).toBeVisible()

  // The professor releases the section: the student's page follows live.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=materials`)
  await prof.getByTestId(`materials-node-${section}-mode`).selectOption('visible')
  await expect(prof.getByTestId(`materials-node-${section}-status`)).toHaveText('Visible')
  await expect(student.getByTestId(`student-materials-section-${section}-title`)).toHaveText('Introduction')
  await expect(student.getByTestId(`student-materials-section-${section}-progress`)).toHaveText('0/1 terminés')

  // Reads the page and marks it done; the class page counts it.
  await student.getByTestId(`student-item-${item}-open`).click()
  await expect(student.getByTestId('student-item-header-title')).toHaveText('Bienvenue')
  await expect(student.getByTestId('student-item-content')).toContainText('Le plan du semestre.')
  await student.getByTestId('student-item-done').click()
  await expect(student.getByTestId('student-item-done')).toHaveAttribute('aria-pressed', 'true')
  await student.getByTestId('student-item-back').click()
  await expect(student.getByTestId(`student-item-${item}-done`)).toHaveAttribute('aria-pressed', 'true')
  await expect(student.getByTestId(`student-materials-section-${section}-progress`)).toHaveText('1/1 terminés')
  await student.reload()
  await expect(student.getByTestId(`student-item-${item}-done`)).toHaveAttribute('aria-pressed', 'true')

  // The professor sees it (M2-T08): the item's count on the Materials tab,
  // and the student's progress on their page.
  await prof.reload()
  await expect(prof.getByTestId(`materials-item-${item}-done`)).toHaveText('1 / 1 terminé')
  const members = (await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string }[] }
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${members.members[0]!.id}`)
  await expect(prof.getByTestId('student-details-progress-count')).toHaveText('1 / 1 contenus publiés terminés')
  await expect(prof.getByTestId(`student-details-progress-${item}-status`)).toContainText('Terminé le')
})
