import { expect, test, type APIRequestContext } from '@playwright/test'
import { ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

type Id = { id: string }
async function post<T>(req: APIRequestContext, url: string, data: unknown): Promise<T> {
  const res = await req.post(url, { data })
  expect(res.status(), `${url}: ${await res.text()}`).toBe(201)
  return (await res.json()) as T
}

// The course content editor (UX6-T03): outline, chapter editor with autosave
// and live preview, add tiles, and reordering by drag and drop and by keyboard,
// at a desktop width and at 390 px.
for (const [name, viewport] of [['desktop', { width: 1280, height: 900 }], ['phone 390', { width: 390, height: 844 }]] as const) {
  test(`course content: write a page with autosave, add a link, reorder (${name})`, async ({ page, browser }) => {
    test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
    test.setTimeout(90_000)
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    const orgId = await ensureOrg(page, `e2e-content-${viewport.width}`, `E2E Content ${viewport.width}`)
    const prof = await (await browser.newContext({ viewport })).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `content-prof-${Date.now()}@e2e.test`)}`)
    await prof.getByTestId('invite-name').fill('E2E Content Prof')
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const api = prof.request
    const course = (await post<{ course: Id }>(api, '/app/courses', { title: 'Algo', language: 'fr' })).course.id
    const section = async (title: string, parent_id?: string) => (await post<{ section: Id }>(api, `/app/courses/${course}/sections`, { title, parent_id })).section.id
    const intro = await section('Introduction')
    const tris = await section('Tris')
    const fusion = await section('Tri fusion', tris)

    // On a phone the outline is a sheet opened from the bar of the current chapter (UX6-T04).
    const phone = viewport.width < 768
    const pick = async (id: string) => {
      if (phone) await prof.getByTestId('course-outline-open').click()
      await prof.getByTestId(`outline-item-${id}-select`).click()
    }
    await prof.goto(`/workspace/${orgId}/courses/${course}`)
    if (phone) await prof.getByTestId('course-outline-open').click()
    await expect(prof.getByTestId('outline-counts')).toContainText('2 sections · 1 chapitre')
    if (phone) await prof.getByTestId('course-outline-sheet-close').click()
    // Select the chapter and add a page: its editor opens in the card.
    await pick(fusion)
    await expect(prof.getByTestId('chapter-where')).toHaveText('Section 2 · Tris')
    await expect(prof.getByTestId('chapter-title')).toHaveValue('Tri fusion')
    await prof.getByTestId(`items-${fusion}-add-page`).click()
    await prof.getByTestId(`items-${fusion}-add-title-input`).fill('Principe du tri fusion')
    await prof.getByTestId(`items-${fusion}-add-submit`).click()
    const body = prof.locator('textarea[data-testid$="-body"]')
    await body.fill('## Principe\n\nLe tri fusion applique **diviser pour régner**.')
    // The preview follows the text; the page saves by itself.
    // On a phone one pane shows at a time: the editor's toggle brings the preview.
    if (viewport.width < 1024) await prof.locator('[data-testid$="-body-toggle"]').click()
    await expect(prof.locator('[data-testid$="-body-preview"]')).toBeVisible()
    await expect(prof.locator('[data-testid$="-body-preview"] strong')).toHaveText('diviser pour régner')
    const status = prof.locator('[data-testid$="-autosave"]')
    await expect(status).toHaveAttribute('data-status', 'saved', { timeout: 10_000 })
    await expect(status).toContainText('Enregistré automatiquement')
    await prof.reload()
    await pick(fusion)
    await expect(prof.locator('textarea[data-testid$="-body"]')).toHaveValue(/diviser pour régner/)

    // A link added from its tile.
    await prof.getByTestId(`items-${fusion}-add-link`).click()
    await prof.getByTestId(`items-${fusion}-add-title-input`).fill('Visualgo')
    await prof.getByTestId(`items-${fusion}-add-url`).fill('https://visualgo.net')
    await prof.getByTestId(`items-${fusion}-add-submit`).click()
    const cards = prof.locator(`[data-testid="items-${fusion}-list"] > li`)
    await expect(cards).toHaveCount(2)
    await expect(cards.nth(1)).toHaveAttribute('data-kind', 'link')

    // Reordered with the keyboard on the grip: the link goes first, and it stays.
    const itemIds = async () => ((await (await api.get(`/app/courses/${course}/sections/${fusion}/items`)).json()) as { items: (Id & { kind: string })[] }).items.map((i) => i.kind)
    if (phone) {
      // No dragging on a phone: the up button of the row.
      await cards.nth(1).locator('[data-testid$="-grip-up"]').click()
    } else {
      await cards.nth(1).locator('[data-testid$="-grip"]').focus()
      await prof.keyboard.press('ArrowUp')
    }
    await expect(cards.nth(0)).toHaveAttribute('data-kind', 'link')
    await expect.poll(itemIds).toEqual(['link', 'page'])

    if (viewport.width >= 1024) {
      // Sections reordered by drag and drop in the outline.
      await prof.getByTestId(`outline-item-${tris}-grip`).dragTo(prof.getByTestId(`outline-item-${intro}`), { targetPosition: { x: 60, y: 2 } })
      await expect.poll(async () => ((await (await api.get(`/app/courses/${course}/sections`)).json()) as { sections: Id[] }).sections.map((s) => s.id)).toEqual([tris, intro])
    }
    expect(await prof.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  })
}
