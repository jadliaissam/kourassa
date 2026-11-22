import { expect, test, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn, unzip } from './helpers'

test.beforeAll(requireAdminEnv)

// M11's journey (M11-T04b, the demo checklist in short; docs/releases/v1.8.md).
// One professor, three students on a 360 px phone (Amina, Karim, Sara) and a
// second class with everything off:
// 1. The professor turns points and the leaderboard on in the Overview card
//    with the proposed rules; the gradebook's export holds no points.
// 2. Two sessions: Amina present at both, Karim at the first, Sara at none.
//    The points reach each student live (4, 2 and 0), the professor's Students
//    tab shows them.
// 3. Amina and Karim opt in to the leaderboard and see each other (ranks 1
//    and 2); Sara sees only her own points and a way to join, with no name of
//    a classmate in the page or in the response.
// 4. Sara has two unexcused absences: "À suivre" lists her alone, with the
//    dates; the professor snoozes the flag, then lifts the snooze; Karim has
//    one absence and is not flagged; students have no route to the flags.
// 5. A class with everything off shows its student nothing.
// 6. A badge: the sweeper (every 5 minutes, no hook runs it, as in
//    badges.spec) awards Amina's first_checkin: live on her shelf. This step
//    comes after the others and waits for the sweep (up to 6 minutes, so the
//    journey takes about 1 to 6 minutes).
// 7. Data rights, through the API where the screen is not the point: Amina's
//    export holds badges.csv and her opt-in; the professor removes the badge
//    (live on her shelf), then deletes her from the class (name and password
//    re-authentication): she leaves the class and the leaderboard.
// A rule saved at 0, the badge in the bell, the removal dialog and the
// individual edges are in engagement.spec, badges.spec and risk.spec; the
// 14-day return of a snooze is covered by the backend (no clock here).
// Needs the mail catcher: skipped before any sign-in against production.

const stamp = () => Date.now()
const fr = (iso: string) => new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'Africa/Casablanca' }).format(new Date(iso)).replace(/\.$/, '')
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)

test('M11 journey: points, leaderboard, flags, badge, data rights', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(720_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m11', 'E2E M11')
  await ensureSemester(page, orgId)
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const semester = years.years[0]!.semesters[0]!.id

  const profPassword = 'e2e-prof-password'
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `m11-prof-${stamp()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E M11 Prof')
  await prof.getByTestId('invite-password').fill(profPassword)
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const newClass = async (title: string) => {
    const created = await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: semester, join_auto_approve: true } })
    expect(created.status()).toBe(201)
    return ((await created.json()) as { class: { id: string; join_code: string } }).class
  }
  const cls = await newClass('L3 Réseaux M11')
  const off = await newClass('L3 Réseaux M11 (sans points)')
  const base = `/app/classes/${cls.id}`
  const classUrl = `/workspace/${orgId}/classes/${cls.id}`

  // 1. Points and the leaderboard on, with the preset (present 2, plus 1), through the card.
  await prof.goto(`${classUrl}?tab=settings`)
  await expect(prof.getByTestId('class-engagement-enabled')).not.toBeChecked()
  await prof.getByTestId('class-engagement-enabled').check()
  await expect(prof.getByTestId('class-engagement-rule-attendance-present')).toHaveValue('2')
  await prof.getByTestId('class-engagement-leaderboard').check()
  await prof.getByTestId('class-engagement-save').click()
  await expect(prof.getByText('Points enregistrés.')).toBeVisible()

  const t = stamp()
  const students: Record<'Amina' | 'Karim' | 'Sara', Page> = {
    Amina: await joinAs(browser, cls.join_code, 'Amina Benali', `m11-a-${t}@e2e.test`),
    Karim: await joinAs(browser, cls.join_code, 'Karim Alaoui', `m11-k-${t}@e2e.test`),
    Sara: await joinAs(browser, cls.join_code, 'Sara Idrissi', `m11-s-${t}@e2e.test`),
  }
  const { Amina: amina, Karim: karim, Sara: sara } = students
  for (const s of [amina, karim, sara]) {
    await s.setViewportSize({ width: 360, height: 740 })
    await s.goto(`/home/classes/${cls.id}`)
    await expect(s.getByTestId('student-points-total-value')).toHaveText('0 point')
  }
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const id = (name: string) => members.find((m) => m.display_name === name)!.id
  const [aminaId, karimId, saraId] = [id('Amina Benali'), id('Karim Alaoui'), id('Sara Idrissi')]

  // The Students tab is open before the points arrive.
  await prof.setViewportSize({ width: 360, height: 740 })
  await prof.goto(`${classUrl}?tab=students`)
  await expect(prof.getByTestId(`students-points-${aminaId}`)).toHaveText('0')

  // 2. Two sessions: Amina at both, Karim at the first, Sara at none (closed with no mark = absent).
  const session = async (present: string[]) => {
    const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
    expect(started.status()).toBe(201)
    const sid = ((await started.json()) as { session: { id: string } }).session.id
    for (const m of present) expect((await prof.request.post(`${base}/attendance/sessions/${sid}/mark`, { data: { member_id: m } })).status()).toBe(200)
    expect((await prof.request.post(`${base}/attendance/sessions/${sid}/close`)).status()).toBe(200)
  }
  await session([aminaId, karimId])
  await session([aminaId])
  // Live, with no reload: 2 + 2, 2 and 0.
  await expect(amina.getByTestId('student-points-total-value')).toHaveText('4 points')
  await expect(amina.getByTestId('student-points-lines-attendance-present-count')).toHaveText('2 × 2')
  await expect(karim.getByTestId('student-points-total-value')).toHaveText('2 points')
  await expect(sara.getByTestId('student-points-total-value')).toHaveText('0 point')
  expect(await noOverflow(amina)).toBe(true)
  await expect(prof.getByTestId(`students-points-${aminaId}`)).toHaveText('4')
  await expect(prof.getByTestId(`students-points-${karimId}`)).toHaveText('2')
  await expect(prof.getByTestId(`students-points-${saraId}`)).toHaveText('0')

  // Points never reach the gradebook: its export has no points column.
  const exported = await prof.request.get(`${base}/gradebook/export?format=csv`)
  expect(exported.status()).toBe(200)
  // The CSV (the default is xlsx): a header row of the gradebook's columns, semicolon-separated.
  const exportHeader = (await exported.text()).replace(/^\uFEFF/, '').split(/\r?\n/)[0]!
  expect(exportHeader.split(';').length).toBeGreaterThan(1)
  expect(exportHeader).not.toMatch(/point/i)

  // 3. The leaderboard: Amina and Karim opt in and see each other; Sara sees only her own points and a join control.
  for (const s of [amina, karim, sara]) {
    await s.reload()
    await expect(s.getByTestId('student-leaderboard-join')).toBeVisible()
    await expect(s.getByTestId('student-leaderboard-top')).toHaveCount(0)
  }
  await amina.getByTestId('student-leaderboard-join').click()
  await expect(amina.getByTestId('student-leaderboard-row-1')).toHaveAttribute('data-me', 'true')
  await karim.getByTestId('student-leaderboard-join').click()
  await expect(karim.getByTestId('student-leaderboard-rank-value')).toHaveText('2')
  await expect(karim.getByTestId('student-leaderboard-top')).toContainText('Amina Benali')
  await expect(karim.getByTestId('student-leaderboard-top')).toContainText('Karim Alaoui')
  await amina.reload()
  await expect(amina.getByTestId('student-leaderboard-rank-value')).toHaveText('1')
  await expect(amina.getByTestId('student-leaderboard-top')).toContainText('Karim Alaoui')
  expect(await noOverflow(amina)).toBe(true)
  await sara.reload()
  await expect(sara.getByTestId('student-leaderboard-points-value')).toHaveText('0 point')
  await expect(sara.getByTestId('student-leaderboard-top')).toHaveCount(0)
  await expect(sara.getByTestId('student-leaderboard')).not.toContainText('Amina')
  await expect(sara.getByTestId('student-leaderboard')).not.toContainText('Karim')
  await expect(sara.getByTestId('student-leaderboard-join')).toBeVisible()
  const saraBoard = await (await sara.request.get(`/app/me/classes/${cls.id}/leaderboard`)).text()
  expect(saraBoard).not.toContain('Amina')
  expect(saraBoard).not.toContain('Karim')

  // 4. Flags: Sara has two unexcused absences (the two sessions), Karim one.
  await prof.goto(`${classUrl}?tab=students`)
  await expect(prof.getByTestId('students-filter-risk-count')).toHaveText('1')
  const flag = prof.getByTestId(`students-risk-${saraId}-flag-absences`)
  // The flag is an icon named by its sentence; the tooltip opens on focus with the reason and the records.
  await expect(flag.getByTestId(`students-risk-${saraId}-flag-absences-trigger`)).toHaveAccessibleName(/Absences non justifiées : 2 \(seuil : 2\)/)
  await flag.getByTestId(`students-risk-${saraId}-flag-absences-trigger`).focus()
  await expect(flag.getByTestId(`students-risk-${saraId}-flag-absences-reason-0`)).toHaveText('Absences non justifiées : 2 (seuil : 2)')
  const risk = ((await (await prof.request.get(`${base}/risk`)).json()) as { members: { member_id: string; flags: { records: { at: string }[] }[] }[] }).members
  expect(risk.map((m) => m.member_id)).toEqual([saraId])
  expect(risk[0]!.flags[0]!.records).toHaveLength(2)
  for (const i of [0, 1]) {
    await expect(prof.getByTestId(`students-risk-${saraId}-flag-absences-record-${i}-date`)).toContainText(fr(risk[0]!.flags[0]!.records[i]!.at))
  }
  await expect(prof.getByTestId(`students-risk-${karimId}`)).toHaveCount(0)
  expect(await noOverflow(prof)).toBe(true)
  await prof.getByTestId('students-filter-risk').click()
  await expect(prof.getByTestId(`students-phone-item-${saraId}`)).toBeVisible()
  await expect(prof.getByTestId(`students-phone-item-${aminaId}`)).toHaveCount(0)

  // Snooze from her page, with a note; she leaves "À suivre"; lifting brings the flag back.
  await prof.goto(`${classUrl}/students/${saraId}`)
  await prof.getByTestId('student-details-risk-flag-absences-snooze').click()
  await prof.getByTestId('student-details-risk-flag-absences-snooze-dialog-note').fill('Justificatif attendu')
  await prof.getByTestId('student-details-risk-flag-absences-snooze-dialog-confirm').click()
  await expect(prof.getByTestId('student-details-risk-flag-absences')).toHaveCount(0)
  await expect(prof.getByTestId('student-details-risk-snoozed-absences-note')).toHaveText('Justificatif attendu')
  await prof.goto(`${classUrl}?tab=students`)
  await expect(prof.getByTestId('students-filter-risk-count')).toHaveText('0')
  await prof.goto(`${classUrl}/students/${saraId}`)
  await prof.getByTestId('student-details-risk-snoozed-absences-lift').click()
  await expect(prof.getByTestId('student-details-risk-flag-absences')).toBeVisible()
  // Professor-only: a student has no route to the flags or the rules.
  expect((await sara.request.get(`${base}/risk`)).status()).toBe(403)
  expect((await sara.request.get(`${base}/risk-rules`)).status()).toBe(403)

  // 5. A class with everything off shows its student nothing.
  const nora = await joinAs(browser, off.join_code, 'Nora Tazi', `m11-n-${t}@e2e.test`)
  await nora.setViewportSize({ width: 360, height: 740 })
  await nora.goto(`/home/classes/${off.id}`)
  await expect(nora.getByTestId('student-class-shell-topbar-bell')).toBeVisible()
  await expect(nora.getByTestId('student-points')).toHaveCount(0)
  await expect(nora.getByTestId('student-leaderboard')).toHaveCount(0)
  await expect(nora.getByTestId('student-badges-count')).toHaveCount(0)

  // 6. The badge: the sweeper awards first_checkin to Amina (the sweep runs every 5 minutes; nothing triggers it).
  await amina.goto(`/home/classes/${cls.id}`)
  await expect(amina.getByTestId('student-badge-first_checkin')).toHaveAttribute('data-earned', 'true', { timeout: 380_000 })
  await expect(amina.getByTestId('student-badges-count')).toContainText('1 / 6')

  // 7. Data rights. Her export holds the badge and the opt-in.
  const res = await amina.request.get('/app/me/export')
  expect(res.status()).toBe(200)
  const zip = unzip(await res.body())
  expect([...zip.keys()]).toEqual(expect.arrayContaining(['data.json', 'badges.csv', 'classes.csv']))
  const csv = (name: string) => zip.get(name)!.replace(/^﻿/, '').trim().split(/\r?\n/)
  const badges = csv('badges.csv')
  expect(badges[0]).toBe('class,badge,earned_at')
  expect(badges.slice(1).map((l) => l.split(',').slice(0, 2).join(','))).toEqual(['L3 Réseaux M11,first_checkin'])
  const classes = csv('classes.csv')
  const optin = classes[0]!.split(',').indexOf('leaderboard_optin')
  expect(optin).toBeGreaterThanOrEqual(0)
  expect(classes.slice(1).some((l) => l.includes('L3 Réseaux M11,') && l.split(',')[optin] === 'true')).toBe(true)
  // The professor's flags and snooze note are not in a student's export: Sara's (flagged, snoozed with a note) holds none.
  const saraZip = unzip(await (await sara.request.get('/app/me/export')).body())
  for (const [name, text] of saraZip) {
    expect(text, name).not.toContain('Justificatif attendu')
    expect(text, name).not.toMatch(/snooze/i)
    expect(text, name).not.toMatch(/risk|flag/i)
  }

  // The professor removes the badge (live on her shelf), then deletes her from the class.
  expect((await prof.request.delete(`${base}/members/${aminaId}/badges/first_checkin`)).status()).toBeLessThan(300)
  await expect(amina.getByTestId('student-badge-first_checkin')).toHaveAttribute('data-earned', 'false')
  expect((await prof.request.post('/app/auth/reauth', { data: { password: profPassword } })).status()).toBeLessThan(300)
  const deleted = await prof.request.post(`${base}/members/${aminaId}/delete`, { data: { confirm: 'Amina Benali' } })
  expect(deleted.status(), await deleted.text()).toBe(200)
  const after = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string }[] }).members
  expect(after.some((m) => m.id === aminaId)).toBe(false)
  await karim.reload()
  await expect(karim.getByTestId('student-leaderboard-row-1')).toHaveAttribute('data-me', 'true')
  await expect(karim.getByTestId('student-leaderboard-top')).not.toContainText('Amina')
  await amina.reload()
  await amina.goto('/home')
  await expect(amina.getByTestId(`home-class-link-${cls.id}`)).toHaveCount(0)
})
