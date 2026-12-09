import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Two names per person (docs/plans/NAMES.md, N-T07): a student enters an
// Arabic name next to the Latin one at signup; the professor sees the Latin
// name with the Arabic one under it in French, the Arabic name first in the
// Arabic interface, and finds the student with an Arabic query in French.
// Runs in CI only (it needs the API with MAILER=dir).

const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const LATIN = 'Nadia Elamrani'
const ARABIC = 'نادية العمراني'

test('a student enters an Arabic name; the professor sees it in Arabic, the Latin name in French, and finds her with an Arabic query', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-names', 'E2E Names')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext({ viewport: { width: 1280, height: 800 } })).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `names-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Names')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const language = prof.getByTestId('prof-shell-topbar-language')
  const rtl = async (on: boolean) => {
    if (((await prof.locator('html').getAttribute('dir')) === 'rtl') !== on) await language.click()
    await expect(prof.locator('html')).toHaveAttribute('dir', on ? 'rtl' : 'ltr')
  }
  await rtl(false)

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Noms', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'Noms A', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class

  // The student signs up with both names from the join link (phone-sized, as joinAs does) and joins.
  const email = `names-${unique()}@e2e.test`
  const student = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  await student.goto(`/join?code=${cls.join_code}`)
  await student.getByTestId('join-signup').click()
  await student.getByTestId('signup-name-first').fill(LATIN.split(' ')[0]!)
  await student.getByTestId('signup-name-last').fill(LATIN.split(' ')[1]!)
  await student.getByTestId('signup-name-ar-first').fill(ARABIC.split(' ')[0]!)
  await student.getByTestId('signup-name-ar-last').fill(ARABIC.split(' ')[1]!)
  await student.getByTestId('signup-email').fill(email)
  await student.getByTestId('signup-password').fill('e2e-student-password')
  await student.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await student.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await student.getByTestId('verify-submit').click()
  await student.getByTestId('join-submit').click()
  await expect(student.getByTestId('join-status')).toBeVisible()
  await student.context().close()

  const members = async () =>
    ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string }[] }).members
  await expect.poll(async () => (await members()).length).toBe(1)
  const memberId = (await members())[0]!.id
  const page_ = `/workspace/${orgId}/classes/${cls.id}/students/${memberId}`

  // French: the Latin name, the Arabic one under it.
  await prof.goto(page_)
  await expect(prof.getByTestId('student-details-header-title')).toHaveText(LATIN)
  await expect(prof.getByTestId('student-details-alt-name')).toHaveText(ARABIC)

  // An Arabic query finds her from the header search, in the French interface.
  const input = prof.getByTestId('prof-shell-topbar-search-input')
  await expect(async () => {
    await prof.keyboard.press('Control+k')
    await expect(input).toBeFocused({ timeout: 1000 })
  }).toPass({ timeout: 15_000 })
  await input.fill('العمراني')
  const hit = prof.locator('[role="option"][data-testid^="prof-shell-topbar-search-hit-students-"]')
  await expect(hit).toHaveCount(1)
  await expect(hit).toContainText(LATIN)
  await expect(hit.locator('[data-testid$="-alt-name"]')).toHaveText(ARABIC)

  // Arabic interface: the Arabic name first, the Latin one as the other version.
  await rtl(true)
  await expect(prof.getByTestId('student-details-header-title')).toHaveText(ARABIC)
  await expect(prof.getByTestId('student-details-alt-name')).toHaveText(LATIN)
})
