import { expect, test, type APIRequestContext } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

type Id = { id: string }
async function post<T>(req: APIRequestContext, url: string, data: unknown): Promise<T> {
  const res = await req.post(url, { data })
  expect(res.status(), `${url}: ${await res.text()}`).toBe(201)
  return (await res.json()) as T
}

// The Supports tab (UX6-T02): hide all, show all with their confirmation, the
// release notification switch, at a desktop width and at 390 px.
for (const [name, viewport] of [['desktop', { width: 1280, height: 800 }], ['phone 390', { width: 390, height: 844 }]] as const) {
  test(`supports: show all, hide all and the notification switch (${name})`, async ({ page, browser }) => {
    test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
    test.setTimeout(90_000)
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    const orgId = await ensureOrg(page, `e2e-supports-${viewport.width}`, `E2E Supports ${viewport.width}`)
    await ensureSemester(page, orgId)
    const prof = await (await browser.newContext({ viewport })).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `supports-prof-${Date.now()}@e2e.test`)}`)
    await prof.getByTestId('invite-name-first').fill('Test Supports')
    await prof.getByTestId('invite-name-last').fill('Prof')
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const api = prof.request
    const course = (await post<{ course: Id }>(api, '/app/courses', { title: 'Algo', language: 'fr' })).course.id
    const section = async (title: string, parent_id?: string) => (await post<{ section: Id }>(api, `/app/courses/${course}/sections`, { title, parent_id })).section.id
    const intro = await section('Introduction')
    const tris = await section('Tris')
    const fusion = await section('Tri fusion', tris)
    await post(api, `/app/courses/${course}/sections/${intro}/items`, { kind: 'link', title: 'Doc', url: 'https://docs.python.org/3/' })
    const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: Id[] }[] }
    const cls = (await post<{ class: Id }>(api, '/app/classes', { title: 'L3 Supports', course_id: course, semester_id: years.years[0]!.semesters[0]!.id })).class.id

    await prof.goto(`/workspace/${orgId}/classes/${cls}?tab=materials`)
    await expect(prof.getByTestId(`materials-node-${intro}-status`)).toHaveText('Masqué')
    // Show all: asks first, then every section and chapter is visible.
    await prof.getByTestId('materials-show-all').click()
    await expect(prof.getByTestId('materials-bulk-confirm-message')).toContainText('deviennent visibles')
    await prof.getByTestId('materials-bulk-confirm-submit').click()
    await expect(prof.getByTestId(`materials-node-${intro}-status`)).toHaveText('Visible')
    await expect(prof.getByTestId(`materials-node-${fusion}-status`)).toHaveText('Visible')
    // Again: nothing changes.
    await prof.getByTestId('materials-show-all').click()
    await prof.getByTestId('materials-bulk-confirm-submit').click()
    await expect(prof.getByText('Rien n’a changé')).toBeVisible()
    // Hide all.
    await prof.getByTestId('materials-hide-all').click()
    await prof.getByTestId('materials-bulk-confirm-submit').click()
    await expect(prof.getByTestId(`materials-node-${intro}-status`)).toHaveText('Masqué')
    // The notification switch is on by default and saves.
    const sw = prof.getByTestId('materials-notify')
    await expect(sw).toBeChecked()
    await sw.click()
    await expect(sw).not.toBeChecked()
    // Saved (the switch is disabled while the PUT runs) before the reload.
    await expect(sw).toBeEnabled()
    await prof.reload()
    await expect(prof.getByTestId('materials-notify')).not.toBeChecked()
    expect(await prof.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  })
}
