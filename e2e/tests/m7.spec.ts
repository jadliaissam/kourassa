import { expect, request, test, type Browser, type Page } from '@playwright/test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { inflateRawSync } from 'node:zlib'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M7's journey (M7-T08b, the demo checklist in short; docs/releases/v1.4.md).
// 1. An announcement to one TD group: that group's student sees the bell's
//    count rise live and gets the email (her switch and the class's on);
//    the other group's student gets nothing. Grades published: bell and
//    email; she turns the grades email off: the bell only, next time.
// 2. The calendar: a quiz and an assignment with the student's own
//    extension, the timetable's planned sessions (her group's and the whole
//    class's, never another group's); a deleted generated session stays
//    deleted; the iCal URL answers without a cookie and a regenerated one
//    stops the old.
// 3. Absence limit 4 through the API (warning, limit, the professor told, an
//    excuse re-arms); the screens are absence-alerts.spec's. The student's
//    export holds notifications.csv, notification_prefs.csv and
//    absence_alerts.csv.
// Deletion and purge are the backend's tests (m7_data_test.go,
// deletion_test.go, purge_test.go); the timetable's and the feed's screens
// are timetable.spec's and calendar-feed.spec's.

// Unique across parallel workers (m5.spec: the same millisecond gave the same address).
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

/** The calendar day `plus` days after `now`'s day in `zone`, as YYYY-MM-DD, with its ISO weekday (1 Monday). */
function zonedDay(zone: string, plus: number, now: Date): { day: string; weekday: number } {
  const [y, m, d] = new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now).split('-').map(Number) as [number, number, number]
  const at = new Date(Date.UTC(y, m - 1, d + plus))
  return { day: at.toISOString().slice(0, 10), weekday: ((at.getUTCDay() + 6) % 7) + 1 }
}

/** Fails if an email with `template` to `to` beyond the `expected` ones arrives within `ms` (the worker sends within a second or two). */
async function noMoreMail(to: string, template: string, expected: number, ms = 8_000) {
  const until = Date.now() + ms
  while (Date.now() < until) {
    expect(mailsTo(to, template)).toBe(expected)
    await new Promise((r) => setTimeout(r, 250))
  }
}

/** The emails with `template` to `to` the mail catcher holds so far (read or not). */
function mailsTo(to: string, template: string): number {
  return readdirSync(mailDir!)
    .filter((f) => f.endsWith('.json') && !f.startsWith('.'))
    .map((f) => JSON.parse(readFileSync(join(mailDir!, f), 'utf8')) as { to: string; template: string })
    .filter((m) => m.to === to && m.template === template).length
}

/** The entries of a zip (the export), by name. */
function unzip(buf: Buffer): Map<string, string> {
  let eocd = buf.length - 22
  while (eocd >= 0 && buf.readUInt32LE(eocd) !== 0x06054b50) eocd--
  expect(eocd).toBeGreaterThanOrEqual(0)
  const count = buf.readUInt16LE(eocd + 10)
  let at = buf.readUInt32LE(eocd + 16)
  const out = new Map<string, string>()
  for (let i = 0; i < count; i++) {
    expect(buf.readUInt32LE(at)).toBe(0x02014b50)
    const method = buf.readUInt16LE(at + 10)
    const size = buf.readUInt32LE(at + 20)
    const [n, x, c] = [buf.readUInt16LE(at + 28), buf.readUInt16LE(at + 30), buf.readUInt16LE(at + 32)]
    const local = buf.readUInt32LE(at + 42)
    const name = buf.toString('utf8', at + 46, at + 46 + n)
    const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28)
    const data = buf.subarray(start, start + size)
    out.set(name, (method === 8 ? inflateRawSync(data) : data).toString('utf8'))
    at += 46 + n + x + c
  }
  return out
}

interface Setup {
  admin: Page
  prof: Page
  orgId: string
  cls: { id: string; join_code: string }
  root: string
  zone: string
  courseId: string
  post: <T>(url: string, data: unknown) => Promise<T>
  put: <T>(url: string, data: unknown) => Promise<T>
}

/** A new professor of the org e2e-m7 with a class (join auto-approved), through the invite and the API. */
async function setup(page: Page, browser: Browser, title: string): Promise<Setup> {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m7', 'E2E M7')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `m7-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E M7 Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const post = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.post(url, { data })
    expect(res.status(), `${url}: ${await res.text()}`).toBeLessThan(300)
    return (await res.json()) as T
  }
  const put = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.put(url, { data })
    expect(res.status(), `${url}: ${await res.text()}`).toBe(200)
    return (await res.json()) as T
  }
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Bases de données', language: 'fr' })).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (
    await post<{ class: { id: string; join_code: string } }>('/app/classes', {
      title,
      course_id: course.id,
      semester_id: years.years[0]!.semesters[0]!.id,
      join_auto_approve: true,
    })
  ).class
  const root = `/app/classes/${cls.id}`
  const zone = ((await (await prof.request.get(`${root}/timetable/slots`)).json()) as { timezone: string }).timezone
  return { admin: page, prof, orgId, cls, root, zone, courseId: course.id, post, put }
}

/** A student signs up from the class's join link on a phone and joins; returns their page and address. */
async function joinAs(browser: Browser, code: string, name: string): Promise<{ page: Page; email: string }> {
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })).newPage()
  const email = `m7-${unique()}@e2e.test`
  await s.goto(`/join?code=${code}`)
  await s.getByTestId('join-signup').click()
  await s.getByTestId('signup-name').fill(name)
  await s.getByTestId('signup-email').fill(email)
  await s.getByTestId('signup-password').fill('e2e-student-password')
  await s.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await s.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await s.getByTestId('verify-submit').click()
  await s.getByTestId('join-submit').click()
  await expect(s.getByTestId('join-status')).toBeVisible()
  return { page: s, email }
}

/** Two TD groups, A and B, with one named student in each; returns the groups and the members' ids. */
async function groups(x: Setup, a: string, b: string) {
  const group = async (name: string) => (await x.post<{ group: { id: string } }>(`${x.root}/groups`, { kind: 'td', name })).group.id
  const tdA = await group('A')
  const tdB = await group('B')
  const members = ((await (await x.prof.request.get(`${x.root}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = (name: string) => members.find((m) => m.display_name === name)!.id
  const [ma, mb] = [member(a), member(b)]
  await x.post(`${x.root}/members/move`, { member_ids: [ma], group_id: tdA })
  await x.post(`${x.root}/members/move`, { member_ids: [mb], group_id: tdB })
  return { tdA, tdB, ma, mb }
}

/** Turns an email category on or off on the account page, as a student. */
async function emailPref(s: Page, category: string, on: boolean) {
  await s.goto('/account')
  const toggle = s.getByTestId(`account-email-pref-${category}`)
  await expect(toggle).toBeChecked({ checked: !on })
  const saved = s.waitForResponse((r) => r.url().endsWith('/app/notifications/prefs') && r.request().method() === 'PUT' && r.ok())
  await toggle.click()
  await saved
  await expect(toggle).toBeChecked({ checked: on })
}

test('an announcement to one TD group and grades published: the bell live, the email only when both switches are on', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts and read the emails')
  test.setTimeout(180_000)
  const x = await setup(page, browser, 'L3 BD Annonces')
  const { prof, root } = x
  const amina = await joinAs(browser, x.cls.join_code, 'Amina Benali')
  const youssef = await joinAs(browser, x.cls.join_code, 'Youssef Alami')
  const { tdA, ma, mb } = await groups(x, 'Amina Benali', 'Youssef Alami')

  // Both switches: the class lets its students be emailed about announcements
  // and grades; each student turns their own categories on (all off by default).
  await x.put(`${root}/email-settings`, { announcements: true, grades: true })
  await emailPref(amina.page, 'announcements', true)
  await emailPref(amina.page, 'grades', true)
  await emailPref(youssef.page, 'announcements', true)

  // Both students on their home page: no badge.
  const bell = 'home-shell-topbar-bell'
  for (const s of [amina.page, youssef.page]) {
    await s.goto('/home')
    await expect(s.getByTestId(bell)).toBeVisible()
    await expect(s.getByTestId(`${bell}-badge`)).toHaveCount(0)
  }

  // The professor posts to TD A, now.
  await prof.goto(`/workspace/${x.orgId}/classes/${x.cls.id}?tab=announcements`)
  await prof.getByTestId('announcements-new').click()
  await prof.getByTestId('announcements-form-name').fill('Examen déplacé en amphi A')
  await prof.getByTestId('announcements-form-body').fill('L’examen de **lundi** a lieu en amphi A.')
  await prof.getByTestId('announcements-form-group').selectOption(tdA)
  await prof.getByTestId('announcements-form-submit').click()
  await expect(prof.locator('[data-testid^="announcements-a-"][data-testid$="-state"]')).toHaveText(['Publiée'])

  // TD A's student: the badge rises live (no reload), the bell names it, the email arrives.
  await expect(amina.page.getByTestId(`${bell}-badge`)).toHaveText('1')
  await amina.page.getByTestId(bell).click()
  const item = (p: Page, shell: string, kind: string) => p.locator(`[data-testid^="${shell}-item-"][data-kind="${kind}"]`)
  await expect(item(amina.page, bell, 'announcement.published')).toContainText(/Nouvelle annonce « \u2068?Examen déplacé en amphi A\u2069? »/)
  const mail = await findMail(amina.email, 'notification', 'Examen déplacé en amphi A')
  expect(mail.subject).toContain('L3 BD Annonces')
  // Opening it marks it read and leads to the class's announcements.
  await item(amina.page, bell, 'announcement.published').click()
  await expect(amina.page).toHaveURL(new RegExp(`/home/classes/${x.cls.id}#announcements$`))
  await expect(amina.page.locator('[data-testid^="student-announcement-"][data-testid$="-title"]')).toHaveText(['Examen déplacé en amphi A'])
  await expect(amina.page.getByTestId('student-class-shell-topbar-bell-badge')).toHaveCount(0)

  // TD B's student: nothing in the bell, nothing in the inbox (his switch is on: the group decides).
  await youssef.page.reload()
  await expect(youssef.page.getByTestId(bell)).toBeVisible()
  await expect(youssef.page.getByTestId(`${bell}-badge`)).toHaveCount(0)
  const unread = async (p: Page) => ((await (await p.request.get('/app/notifications/unread-count')).json()) as { unread: number }).unread
  // An email is queued only with a notification, in the same transaction:
  // unread 0 means no email is on its way either.
  expect(await unread(youssef.page)).toBe(0)
  expect(mailsTo(youssef.email, 'notification')).toBe(0)

  // Grades published: the bell and the email (both grades switches on).
  const publishGrades = async (title: string) => {
    const book = await x.post<{ columns: { id: string; title: string }[] }>(`${root}/gradebook/columns`, { title, max_points: 20, category_id: null, closes_at: null })
    const col = book.columns.find((c) => c.title === title)!.id
    for (const m of [ma, mb]) await x.put(`${root}/gradebook/columns/${col}/grades/${m}`, { value: 14 })
    await x.post(`${root}/gradebook/publish`, { assessment_ids: [col] })
  }
  const shell = 'student-class-shell-topbar-bell'
  await publishGrades('Contrôle 1')
  await expect(amina.page.getByTestId(`${shell}-badge`)).toHaveText('1')
  const gradesMail = await findMail(amina.email, 'grades_published', 'L3 BD Annonces')
  expect(gradesMail.text).not.toMatch(/\b14\b/)

  // She turns the grades email off: the next publication reaches the bell only.
  await emailPref(amina.page, 'grades', false)
  await publishGrades('Contrôle 2')
  await expect(amina.page.getByTestId('account-shell-topbar-bell-badge')).toHaveText('2')
  await amina.page.getByTestId('account-shell-topbar-bell').click()
  await expect(item(amina.page, 'account-shell-topbar-bell', 'grades.published')).toHaveCount(2)
  // The first publication's email came within a second or two: watch the
  // mail catcher for 8 s that no second one comes.
  await noMoreMail(amina.email, 'grades_published', 1)
})

test('the calendar: own extensions, the timetable’s planned sessions; the iCal URL answers and a regenerated one stops the old', async ({ page, browser, baseURL }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)
  const x = await setup(page, browser, 'L3 BD Calendrier')
  const { prof, root, zone } = x
  const amina = await joinAs(browser, x.cls.join_code, 'Amina Benali')
  const youssef = await joinAs(browser, x.cls.join_code, 'Youssef Alami')
  const { tdA, tdB, ma } = await groups(x, 'Amina Benali', 'Youssef Alami')
  // "Today" in the org's zone, taken once (a run across midnight stays consistent).
  const now = new Date()
  const day = (plus: number) => zonedDay(zone, plus, now).day

  // A quiz open until the day after tomorrow 10:00, Amina given 120 minutes more.
  const category = (await x.post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Contrôles', weight: 1 })).categories[0]!.id
  const question = (await x.post<{ question: { id: string } }>(`/app/courses/${x.courseId}/questions`, { kind: 'true_false', prompt_md: 'Une clé primaire est unique.', value: true })).question.id
  const quizzes = `${root}/quizzes`
  const quiz = (await x.post<{ quiz: { id: string } }>(quizzes, { title: 'Quiz SQL' })).quiz.id
  await x.put(`${quizzes}/${quiz}/items`, { items: [{ question_id: question, points: 1 }] })
  await x.put(`${quizzes}/${quiz}`, {
    title: 'Quiz SQL', category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(2)}T10:00`, time_limit_minutes: 30, max_attempts: 1,
    scoring_policy: 'best', navigation: 'free', shuffle_questions: false, shuffle_choices: false, score_rounding: 0,
  })
  await x.post(`${quizzes}/${quiz}/publish`, {})
  await x.put(`${quizzes}/${quiz}/extensions/${ma}`, { minutes: 120 })

  // An assignment due in three days, extended for Amina to five.
  const assignments = `${root}/assignments`
  const assignment = (await x.post<{ assignment: { id: string } }>(assignments, { title: 'Rapport de TP', max_points: 20, category_id: category, opens_at: '', closes_at: `${day(3)}T18:00`, body_md: 'Le schéma.' })).assignment.id
  await x.post(`${assignments}/${assignment}/open`, {})
  await x.put(`${assignments}/${assignment}/extensions/${ma}`, { until: `${day(5)}T18:00` })

  // The timetable: TD A at 08:30 tomorrow's weekday, the whole class at 14:00
  // the next day's, TD B at 10:00 the day after's; from tomorrow, each comes
  // twice in the 14 days ahead.
  const slots = `${root}/timetable/slots`
  const slot = async (group: string | null, plus: number, starts: string) => {
    const r = await x.post<{ slot: { id: string }; created: number }>(slots, { group_id: group, weekday: zonedDay(zone, plus, now).weekday, starts_local: starts, minutes: 90, room: 'B12', active_from: day(1) })
    expect(r.created).toBe(2)
    return r.slot.id
  }
  const slotA = await slot(tdA, 1, '08:30')
  await slot(null, 2, '14:00')
  await slot(tdB, 3, '10:00')
  type Session = { id: string; slot_id: string | null; status: string; planned_for: string }
  const sessions = async () => ((await (await prof.request.get(`${root}/attendance/sessions`)).json()) as { sessions: Session[] }).sessions.filter((s) => s.slot_id)
  expect(await sessions()).toHaveLength(6)

  // A generated session deleted by hand stays deleted, even when its slot changes.
  const deleted = (await sessions()).filter((s) => s.slot_id === slotA).sort((a, b) => a.planned_for.localeCompare(b.planned_for))[0]!
  expect((await prof.request.delete(`${root}/attendance/sessions/${deleted.id}`)).status()).toBeLessThan(300)
  const moved = await x.put<{ created: number }>(`${slots}/${slotA}`, { room: 'Amphi A' })
  expect(moved.created).toBe(0)
  const left = await sessions()
  expect(left).toHaveLength(5)
  expect(left.map((s) => s.id)).not.toContain(deleted.id)

  // The students' calendars (the API): their own extension, their own group's sessions and the whole class's.
  type Item = { kind: string; id: string; title: string; end: string | null; extended: boolean; group: { name: string } | null }
  const from = new Date(Date.now() - 2 * 86_400_000).toISOString()
  const to = new Date(Date.now() + 20 * 86_400_000).toISOString()
  const calendar = async (p: Page) => ((await (await p.request.get(`/app/me/calendar?${new URLSearchParams({ from, to })}`)).json()) as { items: Item[] }).items
  const mine = await calendar(amina.page)
  const his = await calendar(youssef.page)
  expect(mine.find((i) => i.kind === 'quiz')).toEqual(expect.objectContaining({ id: quiz, extended: true }))
  expect(mine.find((i) => i.kind === 'assignment')).toEqual(expect.objectContaining({ id: assignment, extended: true }))
  expect(his.find((i) => i.kind === 'quiz')).toEqual(expect.objectContaining({ id: quiz, extended: false }))
  expect(his.find((i) => i.kind === 'assignment')).toEqual(expect.objectContaining({ id: assignment, extended: false }))
  const groupsOf = (items: Item[]) => items.filter((i) => i.kind === 'session').map((i) => i.group?.name ?? 'classe').sort()
  expect(groupsOf(mine)).toEqual(['A', 'classe', 'classe'])
  expect(groupsOf(his)).toEqual(['B', 'B', 'classe', 'classe'])

  // On her phone: the agenda of each item's month, in the org's zone.
  const s = amina.page
  const agenda = async (d: string) => {
    await s.goto(`/home/calendar?month=${d.slice(0, 7)}`)
    await expect(s.getByTestId('calendar-agenda')).toBeVisible()
    return s.getByTestId(`calendar-agenda-${d}`)
  }
  const quizEnd = (await agenda(day(2))).getByTestId(`calendar-agenda-quiz-${quiz}-end-link`)
  await expect(quizEnd.getByTestId(`calendar-agenda-quiz-${quiz}-end-link-title`)).toHaveText('Quiz SQL')
  await expect(quizEnd.getByTestId(`calendar-agenda-quiz-${quiz}-end-link-when`)).toContainText('12:00')
  await expect(quizEnd.getByTestId(`calendar-agenda-quiz-${quiz}-end-link-extended`)).toBeVisible()
  const due = (await agenda(day(5))).getByTestId(`calendar-agenda-assignment-${assignment}-single-link`)
  await expect(due.getByTestId(`calendar-agenda-assignment-${assignment}-single-link-title`)).toHaveText('Rapport de TP')
  await expect(due.getByTestId(`calendar-agenda-assignment-${assignment}-single-link-extended`)).toBeVisible()
  const planned = (await agenda(day(2))).locator('[data-testid^="calendar-agenda-session-"][data-testid$="-single-link-title"]')
  await expect(planned).toHaveText(['Séance'])
  const groupDay = (await agenda(day(8))).locator('[data-testid^="calendar-agenda-session-"][data-testid$="-single-link-title"]')
  await expect(groupDay).toHaveText(['Séance · TD A'])
  // Tomorrow's TD A session was deleted; TD B's day has nothing of hers.
  await expect((await agenda(day(1))).locator('[data-testid^="calendar-agenda-session-"]')).toHaveCount(0)
  await expect((await agenda(day(3))).locator('[data-testid^="calendar-agenda-session-"]')).toHaveCount(0)

  // The iCal feed: the URL answers a calendar app (no cookie) with her
  // dates; a regenerated URL stops the old one.
  await s.goto('/account')
  await s.getByTestId('account-calendar-feed-create').click()
  const first = await s.getByTestId('account-calendar-feed-url').inputValue()
  const app = await request.newContext({ baseURL })
  const feed = (url: string) => app.get(new URL(url).pathname)
  const ics = await feed(first)
  expect(ics.status()).toBe(200)
  const body = await ics.text()
  expect(body).toMatch(/SUMMARY:[^\r\n]*Quiz SQL/)
  expect(body).toContain('Rapport de TP')
  // Her sessions (TD A's, the whole class's), never TD B's.
  expect(body).toMatch(/SUMMARY:Séance · A — /)
  expect(body).not.toMatch(/SUMMARY:Séance · B — /)
  await s.getByTestId('account-calendar-feed-regenerate').click()
  await s.getByTestId('account-calendar-feed-confirm-submit').click()
  // The field shows the new URL once the server has answered.
  await expect(s.getByTestId('account-calendar-feed-url')).not.toHaveValue(first)
  const second = await s.getByTestId('account-calendar-feed-url').inputValue()
  expect(second).toMatch(/\/cal\/[A-Za-z0-9_-]{43}\.ics$/)
  expect((await feed(first)).status()).toBe(404)
  expect((await feed(second)).status()).toBe(200)
  await app.dispose()
})

test('absence limit 4 (warning, limit, re-arm) and the export: notifications and preferences', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)
  const x = await setup(page, browser, 'L3 BD Absences')
  const { prof, root } = x
  const amina = await joinAs(browser, x.cls.join_code, 'Amina Benali')
  const s = amina.page
  const members = ((await (await prof.request.get(`${root}/members`)).json()) as { members: { id: string }[] }).members
  const member = members[0]!.id

  // The screens are absence-alerts.spec's; here the API, then the export.
  await x.put(`${root}/email-settings`, { absence_limit: 4 })
  const absent = async () => {
    const id = (await x.post<{ session: { id: string } }>(`${root}/attendance/sessions`, {})).session.id
    await x.post(`${root}/attendance/sessions/${id}/close`, {})
    return id
  }
  const kinds = async (p: Page) =>
    ((await (await p.request.get('/app/notifications')).json()) as { notifications: { kind: string }[] }).notifications.map((n) => n.kind).filter((k) => k.startsWith('absence.')).sort()
  await absent()
  await absent()
  expect(await kinds(s)).toEqual([])
  await absent()
  expect(await kinds(s)).toEqual(['absence.warning'])
  const fourth = await absent()
  expect(await kinds(s)).toEqual(['absence.limit', 'absence.warning'])
  expect(await kinds(prof)).toEqual(['absence.limit_reached'])
  // An excuse brings her below the limit (re-armed, silently); the next absence tells again, both.
  await x.put(`${root}/attendance/sessions/${fourth}/records/${member}`, { status: 'excused', reason: 'Certificat médical' })
  expect(await kinds(s)).toEqual(['absence.limit', 'absence.warning'])
  await absent()
  expect(await kinds(s)).toEqual(['absence.limit', 'absence.limit', 'absence.warning'])
  expect(await kinds(prof)).toEqual(['absence.limit_reached', 'absence.limit_reached'])

  // Data rights: a preference of hers, then the export.
  await emailPref(s, 'absence', true)
  const res = await s.request.get('/app/me/export')
  expect(res.status()).toBe(200)
  expect(res.headers()['content-type']).toBe('application/zip')
  const zip = unzip(await res.body())
  expect([...zip.keys()]).toEqual(expect.arrayContaining(['data.json', 'notifications.csv', 'notification_prefs.csv', 'absence_alerts.csv']))
  const csv = (name: string) => zip.get(name)!.replace(/^﻿/, '').trim().split(/\r?\n/)
  const notifications = csv('notifications.csv')
  expect(notifications[0]).toBe('class,kind,item,created_at,read_at')
  const alerts = notifications.slice(1).filter((l) => l.split(',')[1]!.startsWith('absence.'))
  expect(alerts.map((l) => l.split(',')[1]).sort()).toEqual(['absence.limit', 'absence.limit', 'absence.warning'])
  expect(alerts.every((l) => l.startsWith('L3 BD Absences,'))).toBe(true)
  const prefs = csv('notification_prefs.csv')
  expect(prefs[0]).toBe('category,email,updated_at')
  expect(prefs.slice(1).map((l) => l.split(',').slice(0, 2).join(','))).toEqual(['absence,true'])
  expect(csv('absence_alerts.csv').slice(1).map((l) => l.split(',')[1]).sort()).toEqual(['limit', 'warning'])
  const data = JSON.parse(zip.get('data.json')!) as { notifications: { kind: string }[]; notification_prefs: { category: string; email: boolean }[] }
  expect(data.notifications.filter((n) => n.kind.startsWith('absence.'))).toHaveLength(3)
  expect(data.notification_prefs).toEqual([expect.objectContaining({ category: 'absence', email: true })])
  // Nothing of the professor's in hers.
  expect(zip.get('notifications.csv')).not.toContain('limit_reached')
})
