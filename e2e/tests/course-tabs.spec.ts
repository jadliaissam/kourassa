import { expect, test, type APIRequestContext } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

type Id = { id: string }
async function post<T>(req: APIRequestContext, url: string, data: unknown): Promise<T> {
  const res = await req.post(url, { data })
  expect(res.status(), `${url}: ${await res.text()}`).toBe(201)
  return (await res.json()) as T
}

// The course tabs and linked classes (UX6-T04), at a desktop width and at 390 px:
// the counters of the bank and of the classes, "utilisé par N classes", the
// classes tab and its link, and the phone outline sheet.
for (const [name, viewport] of [['desktop', { width: 1280, height: 900 }], ['phone 390', { width: 390, height: 844 }]] as const) {
  test(`course tabs: counters, linked classes and their link (${name})`, async ({ page, browser }) => {
    test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
    test.setTimeout(90_000)
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    const orgId = await ensureOrg(page, `e2e-tabs-${viewport.width}`, `E2E Tabs ${viewport.width}`)
    await ensureSemester(page, orgId)
    const prof = await (await browser.newContext({ viewport })).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `tabs-prof-${Date.now()}@e2e.test`)}`)
    await prof.getByTestId('invite-name').fill('Test Tabs Prof')
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const api = prof.request
    const course = (await post<{ course: Id }>(api, '/app/courses', { title: 'Algo', language: 'fr' })).course.id
    await post(api, `/app/courses/${course}/sections`, { title: 'Introduction' })
    const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: Id[] }[] }
    const semester_id = years.years[0]!.semesters[0]!.id
    for (const title of ['L3 Info', 'L3 GI']) await post(api, '/app/classes', { title, course_id: course, semester_id })
    for (const prompt of ['Q1', 'Q2', 'Q3']) await post(api, `/app/courses/${course}/questions`, { kind: 'true_false', prompt_md: prompt, value: true, points: 1 })

    await prof.goto(`/workspace/${orgId}/courses/${course}`)
    await expect(prof.getByTestId('course-tabs-tab-questions-badge')).toHaveText('3')
    await expect(prof.getByTestId('course-tabs-tab-classes-badge')).toHaveText('2')
    await expect(prof.getByTestId('course-header')).toContainText('utilisé par 2 classes')
    // The phone's outline: a bar naming the chapter, the outline in a sheet.
    if (viewport.width < 768) {
      await prof.getByTestId('course-outline-open').click()
      await expect(prof.getByTestId('outline-item-' + (await firstSection(api, course)) + '-select')).toBeVisible()
      await prof.getByTestId('course-outline-sheet-close').click()
    }
    await prof.getByTestId('course-tabs-tab-classes').click()
    await expect(prof).toHaveURL(/tab=classes/)
    await expect(prof.getByTestId('course-classes-list').locator('> li')).toHaveCount(2)
    await expect(prof.getByTestId('course-classes-list')).toContainText('L3 Info')
    await expect(prof.getByTestId('course-classes-list')).toContainText('0 étudiant')
    expect(await prof.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await prof.locator('[data-testid^="course-class-"][data-testid$="-link"]').first().click()
    await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/classes/`))
  })
}

async function firstSection(api: APIRequestContext, course: string): Promise<string> {
  return ((await (await api.get(`/app/courses/${course}/sections`)).json()) as { sections: Id[] }).sections[0]!.id
}
