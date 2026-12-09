import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The header search (UX1-T02): ⌘K / Ctrl+K, a popover grouped by kind, the
// keyboard, recent searches kept in the browser, and the phone's search page.
// The data goes through the API (the screens have their own tests): a class
// with an accented student, an assignment and a page of the course.

const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const T = 'prof-shell-topbar-search'

test('a professor finds a student, an assignment and a page from the header (⌘K), then from the phone', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-search', 'E2E Search')
  await ensureSemester(page, orgId)
  const profCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } })
  const prof = await profCtx.newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `search-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Search')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  if ((await prof.locator('html').getAttribute('dir')) === 'rtl') await prof.getByTestId('prof-shell-topbar-language').click()

  const post = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.post(url, { data })
    expect(res.status(), await res.text()).toBeLessThan(300)
    return (await res.json()) as T
  }
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Algorithmique avancée', language: 'fr' })).course
  const section = (await post<{ section: { id: string } }>(`/app/courses/${course.id}/sections`, { title: 'Graphes' })).section
  const item = (await post<{ item: { id: string } }>(`/app/courses/${course.id}/sections/${section.id}/items`, { kind: 'page', title: 'Parcours en largeur', body_md: 'BFS.' })).item
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (
    await post<{ class: { id: string; join_code: string } }>('/app/classes', {
      title: 'L3 Recherche',
      course_id: course.id,
      semester_id: years.years[0]!.semesters[0]!.id,
      join_auto_approve: true,
    })
  ).class
  const category = (await post<{ categories: { id: string }[] }>(`/app/classes/${cls.id}/grade-categories`, { name: 'Devoirs', weight: 1 })).categories[0]!.id
  const assignment = (
    await post<{ assignment: { id: string } }>(`/app/classes/${cls.id}/assignments`, {
      title: 'Théorie des graphes',
      max_points: 20,
      category_id: category,
      opens_at: '',
      closes_at: `${new Date(Date.now() + 7 * 86_400_000).toISOString().slice(0, 10)}T18:00`,
      body_md: 'Rendez un rapport.',
    })
  ).assignment
  const student = await joinAs(browser, cls.join_code, 'Zoé Lefèvre', `search-${unique()}@e2e.test`)
  await student.context().close()

  // ⌘K / Ctrl+K from the page: the field takes the focus; two letters only say what to do.
  await prof.goto(`/workspace/${orgId}`)
  const input = prof.getByTestId(`${T}-input`)
  await expect(input).toBeVisible()
  await expect(input).toHaveAttribute('role', 'combobox')
  // A lazy page draws its own header when it arrives, so wait for the page's title first (a field filled before would be replaced).
  const landed = (title: string) => expect(prof.getByTestId('prof-shell-page').getByRole('heading', { level: 1, name: title })).toBeVisible()
  const focusSearch = async () => {
    await expect(async () => {
      await prof.keyboard.press('Control+k')
      await expect(input).toBeFocused({ timeout: 1000 })
    }).toPass({ timeout: 15_000 })
  }
  await focusSearch()
  await expect(prof.getByTestId(`${T}-popover`)).toBeVisible()
  await input.pressSequentially('th')
  await expect(prof.getByTestId(`${T}-hint`)).toContainText('au moins 3')

  // By prefix, in lower case and without the accent; by keyboard.
  await input.pressSequentially('eor')
  await expect(prof.getByTestId(`${T}-group-assignments`)).toBeVisible()
  const hit = prof.getByTestId(`${T}-hit-assignments-${assignment.id}`)
  await expect(hit).toContainText('Théorie des graphes')
  await expect(hit).toContainText('L3 Recherche')
  await expect(input).toHaveAttribute('aria-activedescendant', (await hit.getAttribute('id'))!)
  await prof.keyboard.press('Enter')
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/classes/${cls.id}/assignments/${assignment.id}$`))
  await expect(prof.getByTestId(`${T}-popover`)).toHaveCount(0)
  await landed('Théorie des graphes')

  // An accented student found without the accent, in capitals; opened by a click.
  await focusSearch()
  await input.fill('ZOE LEF')
  const studentHit = prof.locator(`[role="option"][data-testid^="${T}-hit-students-"]`)
  await expect(studentHit).toHaveCount(1)
  await expect(studentHit).toContainText('Zoé Lefèvre')
  await studentHit.click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/classes/${cls.id}/students/[0-9a-f-]+$`))
  await landed('Zoé Lefèvre')

  // A page of the course, and the class, in the same answer groups.
  await focusSearch()
  await input.fill('parcours')
  const material = prof.getByTestId(`${T}-hit-materials-${item.id}`)
  await expect(material).toContainText('Algorithmique avancée')
  await material.click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/courses/${course.id}/items/${item.id}$`))
  await landed('Parcours en largeur')

  // Nothing found: the text is said back. Escape closes, a second one clears.
  await focusSearch()
  await input.fill('zzzqqq')
  await expect(prof.getByTestId(`${T}-empty-title`)).toContainText('zzzqqq')
  await prof.keyboard.press('Escape')
  await expect(prof.getByTestId(`${T}-popover`)).toHaveCount(0)
  await expect(input).toHaveValue('zzzqqq')
  await prof.keyboard.press('Escape')
  await expect(input).toHaveValue('')

  // The recent searches stay in this browser across a reload, newest first, and each is removable.
  await prof.reload()
  await expect(input).toBeVisible()
  await input.focus()
  await expect(prof.getByTestId(`${T}-recent`)).toBeVisible()
  await expect(prof.getByTestId(`${T}-recent-0-text`)).toHaveText('parcours')
  await expect(prof.getByTestId(`${T}-recent-1-text`)).toHaveText('ZOE LEF')
  await expect(prof.getByTestId(`${T}-recent-2-text`)).toHaveText('theor')
  await expect(prof.getByTestId(`${T}-recent-3`)).toHaveCount(0)
  await prof.getByTestId(`${T}-recent-1-remove`).click()
  await expect(prof.getByTestId(`${T}-recent-1-text`)).toHaveText('theor')
  await prof.getByTestId(`${T}-recent-1`).click()
  await expect(input).toHaveValue('theor')
  await expect(prof.getByTestId(`${T}-group-assignments`)).toBeVisible()

  // The phone: an icon in the bar opens the search page.
  const phoneCtx = await browser.newContext({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, storageState: await profCtx.storageState() })
  const phone = await phoneCtx.newPage()
  await phone.goto(`/workspace/${orgId}`)
  await expect(phone.getByTestId(`${T}-input`)).toHaveCount(0)
  await expect(phone.getByTestId('prof-shell-topbar-search-open')).toBeVisible()
  expect(await phone.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await phone.getByTestId('prof-shell-topbar-search-open').tap()
  await expect(phone).toHaveURL(new RegExp(`/workspace/${orgId}/search$`))
  const field = phone.getByTestId('search-page-input')
  await expect(field).toBeFocused()
  await expect(phone.getByTestId('search-page-input-shortcut')).toHaveCount(0)
  await expect(phone.getByTestId('search-page-recent')).toBeVisible()
  await field.pressSequentially('lefevre')
  const row = phone.locator('[role="option"][data-testid^="search-page-hit-students-"]')
  await expect(row).toContainText('Zoé Lefèvre')
  expect(await phone.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await row.tap()
  await expect(phone).toHaveURL(new RegExp(`/workspace/${orgId}/classes/${cls.id}/students/[0-9a-f-]+$`))
  await phoneCtx.close()
  await profCtx.close()
})
