import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The weekly timetable (M7-T06b): the professor adds two slots in the
// Présence tab's "Emploi du temps"; the planned sessions of the next two
// weeks appear in the sessions list, marked as generated. A generated
// session deleted by hand stays deleted after a reload, a room change and a
// change of its slot's time (the skip). Generation bounds, clock changes and
// read-only modes are covered by the backend and component tests
// (docs/specs/attendance.md, "Timetable (M7-T06)").

/** The calendar day `plus` days after today in `zone`, as YYYY-MM-DD, with its ISO weekday (1 Monday). */
function zonedDay(zone: string, plus: number): { day: string; weekday: number } {
  const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date()).split('-').map(Number) as [number, number, number]
  const at = new Date(Date.UTC(y, m - 1, d + plus))
  return { day: at.toISOString().slice(0, 10), weekday: ((at.getUTCDay() + 6) % 7) + 1 }
}

test('two slots plan two weeks of sessions; a deleted generated session stays deleted', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-timetable', 'E2E Emploi du temps')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `tt-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Timetable')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Systèmes', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Systèmes', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string } }).class

  // Deterministic whatever the day: from tomorrow (org zone), the window
  // holds days +1 … +13, so tomorrow's and the next day's weekdays each come
  // twice (+1 and +8, +2 and +9): four sessions.
  const zone = ((await (await prof.request.get(`/app/classes/${cls.id}/timetable/slots`)).json()) as { timezone: string }).timezone
  const from = zonedDay(zone, 1)
  const second = zonedDay(zone, 2)

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=attendance`)
  await expect(prof.getByTestId('timetable-zone')).toHaveText(`Heures dans le fuseau ${zone}`)
  await expect(prof.getByTestId('timetable-empty')).toBeVisible()
  await expect(prof.getByTestId('attendance-empty')).toBeVisible()

  const slots = prof.locator('li[data-testid^="timetable-slot-"]')
  for (const [i, [weekday, start, room]] of ([[from.weekday, '08:30', 'B12'], [second.weekday, '14:00', '']] as const).entries()) {
    await prof.getByTestId('timetable-add').click()
    const dialog = prof.getByTestId('timetable-modal')
    await dialog.getByTestId('timetable-weekday').selectOption(String(weekday))
    await dialog.getByTestId('timetable-start').fill(start)
    await dialog.getByTestId('timetable-room').fill(room)
    await dialog.getByTestId('timetable-from').fill(from.day)
    await dialog.getByTestId('timetable-modal-submit').click()
    await expect(dialog).toBeHidden()
    await expect(slots).toHaveCount(i + 1)
    if (i === 0) await expect(prof.getByText('Créneau ajouté. Séances planifiées créées : 2.')).toBeVisible()
  }

  const generated = prof.locator('[data-testid^="attendance-session-"][data-testid$="-generated"]')
  const rooms = prof.locator('[data-testid^="attendance-session-"][data-testid$="-room"]')
  await expect(generated).toHaveCount(4)
  await expect(generated.first()).toHaveText('Emploi du temps')
  await expect(rooms).toHaveText(['Salle B12', 'Salle B12'])

  // Delete the first generated session (the 08:30 slot's, tomorrow's).
  const first = prof.locator('li[data-testid^="attendance-session-"]').first()
  await expect(first.locator('[data-testid$="-room"]')).toHaveText('Salle B12')
  await first.locator('[data-testid$="-menu"]').click()
  await prof.locator('[data-testid^="attendance-session-"][data-testid$="-delete"]').click()
  await expect(prof.locator('[data-testid$="-confirm-message"]')).toContainText('ne sera pas recréée')
  await prof.locator('[data-testid^="attendance-session-"][data-testid$="-confirm-submit"]').click()
  await expect(generated).toHaveCount(3)
  await prof.reload()
  await expect(generated).toHaveCount(3)

  // A room change touches no session; the room shows on the slot's sessions.
  const morning = slots.filter({ hasText: '08:30' })
  await morning.locator('[data-testid$="-select"]').click()
  await prof.locator('[data-testid^="timetable-slot-"][data-testid$="-edit"]').click()
  await prof.getByTestId('timetable-room').fill('Amphi A')
  await prof.getByTestId('timetable-modal-submit').click()
  await expect(prof.getByText('Créneau enregistré. Séances planifiées créées : 0.')).toBeVisible()
  await expect(rooms).toHaveText(['Salle Amphi A'])
  await expect(generated).toHaveCount(3)

  // Moving the slot's time recreates its untouched session, not the deleted one.
  await morning.locator('[data-testid$="-select"]').click()
  await prof.locator('[data-testid^="timetable-slot-"][data-testid$="-edit"]').click()
  await prof.getByTestId('timetable-start').fill('09:00')
  await prof.getByTestId('timetable-modal-submit').click()
  await expect(prof.getByText('Créneau enregistré. Séances planifiées créées : 1, retirées : 1.')).toBeVisible()
  await expect(slots.filter({ hasText: '09:00–11:00' })).toHaveCount(1)
  await prof.reload()
  await expect(generated).toHaveCount(3)
})
