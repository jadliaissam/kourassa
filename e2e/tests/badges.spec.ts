import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Badges and the leaderboard (M11-T02b; docs/specs/engagement.md). The badge
// sweep runs on the server's sweeper every 5 minutes and no hook runs it, so
// the badge journey waits for it (up to 6 minutes); the leaderboard one is
// immediate. Every edge (the six conditions, the ranks, the leak checks) is
// covered by the backend and component tests.

/** A professor with a class that has points (and the leaderboard) on, and its join code. */
async function setup(page: Page, browser: Browser, slug: string, leaderboard: boolean) {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, slug, `E2E ${slug}`)
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `${slug}-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Badges')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Réseaux', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  // The switches through the card, as the professor does.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await prof.getByTestId('class-engagement-enabled').check()
  if (leaderboard) await prof.getByTestId('class-engagement-leaderboard').check()
  await prof.getByTestId('class-engagement-save').click()
  await expect(prof.getByText('Points enregistrés.')).toBeVisible()
  return { prof, orgId, cls }
}

test('leaderboard: two students who joined see each other; a third sees only their own points and a way to join', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)
  const { prof, orgId, cls } = await setup(page, browser, 'e2e-leaderboard', true)
  const stamp = Date.now()

  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `lb-a-${stamp}@e2e.test`)
  const karim = await joinAs(browser, cls.join_code, 'Karim Alaoui', `lb-k-${stamp}@e2e.test`)
  const sara = await joinAs(browser, cls.join_code, 'Sara Idrissi', `lb-s-${stamp}@e2e.test`)
  for (const s of [amina, karim, sara]) {
    await s.setViewportSize({ width: 360, height: 740 })
    await s.goto(`/home/classes/${cls.id}`)
    await expect(s.getByTestId('student-leaderboard-title')).toHaveText('Classement')
  }

  // Nobody joined yet: each sees only their own points, no names, no rank.
  for (const s of [amina, karim, sara]) {
    await expect(s.getByTestId('student-leaderboard-points-value')).toHaveText('0 point')
    await expect(s.getByTestId('student-leaderboard-top')).toHaveCount(0)
    await expect(s.getByTestId('student-leaderboard-join')).toBeVisible()
  }

  await amina.getByTestId('student-leaderboard-join').click()
  await expect(amina.getByTestId('student-leaderboard-row-1')).toBeVisible()
  await expect(amina.getByTestId('student-leaderboard-row-1')).toHaveAttribute('data-me', 'true')
  await karim.getByTestId('student-leaderboard-join').click()
  await expect(karim.getByTestId('student-leaderboard-rank-value')).toHaveText('1')
  // Both read both names (ties share the rank), the one who joined later highlighted for themselves.
  await expect(karim.getByTestId('student-leaderboard-top')).toContainText('Amina Benali')
  await expect(karim.getByTestId('student-leaderboard-top')).toContainText('Karim Alaoui')
  await amina.reload()
  await expect(amina.getByTestId('student-leaderboard-top')).toContainText('Karim Alaoui')
  // A phone width: nothing runs past the screen.
  expect(await amina.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)

  // The third did not join: still only their own points and the way to join, no names at all.
  await sara.reload()
  await expect(sara.getByTestId('student-leaderboard-points-value')).toHaveText('0 point')
  await expect(sara.getByTestId('student-leaderboard-top')).toHaveCount(0)
  await expect(sara.getByTestId('student-leaderboard')).not.toContainText('Amina')
  await expect(sara.getByTestId('student-leaderboard')).not.toContainText('Karim')
  await expect(sara.getByTestId('student-leaderboard-join')).toBeVisible()

  // Leaving takes a student off the other's list at its next read.
  await karim.getByTestId('student-leaderboard-leave').click()
  await expect(karim.getByTestId('student-leaderboard-join')).toBeVisible()
  await amina.reload()
  await expect(amina.getByTestId('student-leaderboard-top')).not.toContainText('Karim')

  // The professor sees the opt-in on the student's page.
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${members.find((m) => m.display_name === 'Amina Benali')!.id}`)
  await expect(prof.getByTestId('student-details-badges-optin')).toHaveText('Classement : l’étudiant y figure.')
  await expect(prof.getByTestId('student-details-badges-optin')).not.toContainText('n’y figure pas')

  // Off: the card goes for every student.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await prof.getByTestId('class-engagement-leaderboard').uncheck()
  await prof.getByTestId('class-engagement-save').click()
  await expect(prof.getByText('Points enregistrés.')).toBeVisible()
  await sara.reload()
  await expect(sara.getByTestId('student-points')).toBeVisible()
  await expect(sara.getByTestId('student-leaderboard')).toHaveCount(0)
})

test('badges: first_checkin appears live on the shelf and in the bell after the sweep; the professor removes it', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  // Slow: no hook runs the badge sweep (every 5 minutes); a configurable sweep interval for e2e is a follow-up.
  test.slow()
  test.setTimeout(540_000)
  const { prof, orgId, cls } = await setup(page, browser, 'e2e-badges-shelf', false)
  const base = `/app/classes/${cls.id}`
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `bd-a-${Date.now()}@e2e.test`)
  await amina.setViewportSize({ width: 360, height: 740 })
  await amina.goto(`/home/classes/${cls.id}`)
  // The shelf lists the six, none earned; the leaderboard is off, so no card.
  await expect(amina.getByTestId('student-badges-count')).toHaveText('0 / 6')
  await expect(amina.getByTestId('student-badge-first_checkin-status')).toHaveText('À gagner')
  await expect(amina.getByTestId('student-leaderboard')).toHaveCount(0)

  // A present record (the professor marks her in a session, then closes it).
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = members.find((m) => m.display_name === 'Amina Benali')!.id
  const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
  expect(started.status()).toBe(201)
  const session = ((await started.json()) as { session: { id: string } }).session.id
  expect((await prof.request.post(`${base}/attendance/sessions/${session}/mark`, { data: { member_id: member } })).status()).toBe(200)
  expect((await prof.request.post(`${base}/attendance/sessions/${session}/close`)).status()).toBe(200)

  // The sweeper awards it within its 5 minutes: live on the shelf (no reload) and in the bell.
  const bell = 'student-class-shell-topbar-bell'
  await expect(amina.getByTestId('student-badge-first_checkin')).toHaveAttribute('data-earned', 'true', { timeout: 380_000 })
  await expect(amina.getByTestId('student-badges-count')).toHaveText('1 / 6')
  await expect(amina.getByTestId(`${bell}-badge`)).toBeVisible()
  await expect(amina.getByTestId(bell)).toHaveAccessibleName('Notifications, 1 non lue')
  await amina.getByTestId(bell).click()
  const item = amina.locator(`[data-testid^="${bell}-item-"][data-kind="badge.earned"]`)
  await expect(item).toHaveCount(1)
  await expect(item).toContainText(/Badge « Première présence » obtenu en .?L3 Réseaux/)
  await amina.keyboard.press('Escape')

  // The professor sees it on her page and removes it, after the dialog says it can come back.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${member}`)
  await expect(prof.getByTestId('student-details-badge-first_checkin-name')).toHaveText('Première présence')
  await prof.getByTestId('student-details-badge-first_checkin-remove').click()
  await expect(prof.getByTestId('student-details-badge-dialog-text')).toContainText('l’attribuera de nouveau')
  await prof.getByTestId('student-details-badge-confirm').click()
  await expect(prof.getByTestId('student-details-badge-first_checkin')).toHaveCount(0)
  // Live for the student (the next sweep may award it again: the condition still holds).
  await expect(amina.getByTestId('student-badge-first_checkin')).toHaveAttribute('data-earned', 'false')
})
