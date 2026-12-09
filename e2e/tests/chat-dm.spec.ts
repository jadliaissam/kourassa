import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Private messages (M8-T02b): the professor turns them on; a student writes
// to the teacher; the professor sees it live in "Messages privés" and
// answers; the student sees the answer live; a classmate sees no trace of
// it (no entry, 404 on its id), nor does another class's student (404);
// "Écrire" on a student's page; off hides the students' entry and refuses
// sends from both sides. The list's paging, live refetch and read-only modes are
// covered by the component tests and the backend's (docs/specs/chat.md).

async function joinAs(browser: Browser, code: string, name: string, email: string): Promise<Page> {
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  await s.goto(`/join?code=${code}`)
  await s.getByTestId('join-signup').click()
  await s.getByTestId('signup-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await s.getByTestId('signup-name-last').fill(name.split(' ').slice(-1)[0]!)
  await s.getByTestId('signup-email').fill(email)
  await s.getByTestId('signup-password').fill('e2e-student-password')
  await s.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await s.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await s.getByTestId('verify-submit').click()
  await s.getByTestId('join-submit').click()
  await expect(s.getByTestId('join-status')).toBeVisible()
  return s
}

const bodies = (p: Page, side: string) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-body"]`)

async function send(p: Page, side: string, text: string) {
  const input = p.getByTestId(`${side}-conversation-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

test('private messages: on, a student writes, the professor answers live, a classmate sees nothing, "Écrire", off', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat-dm', 'E2E Messages privés')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `dm-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test DM')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const newClass = async (title: string) =>
    ((await (await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
      class: { id: string; join_code: string }
    }).class
  const cls = await newClass('L3 Réseaux')
  const other = await newClass('M1 Réseaux')

  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `dm-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `dm-y-${stamp}@e2e.test`)
  const karim = await joinAs(browser, other.join_code, 'Karim Idrissi', `dm-k-${stamp}@e2e.test`)

  // Off by default: no entry for the students.
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-announcements')).toBeVisible()
    await expect(s.getByTestId('student-dm')).toHaveCount(0)
  }

  // The professor turns the private messages on (the class channel stays off): the entry shows live.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await expect(prof.getByTestId('class-dm-empty')).toBeVisible()
  await prof.getByTestId('class-dm-switch').check()
  await expect(prof.getByTestId('class-dm-off')).toHaveCount(0)
  await expect(prof.getByTestId('class-chat-switch')).not.toBeChecked()
  for (const s of [amina, youssef]) await expect(s.getByTestId('student-dm-open')).toBeVisible()

  // Amina writes to the teacher; the professor's list shows her live.
  await amina.getByTestId('student-dm-open').click()
  await expect(amina.getByTestId('student-dm-conversation-empty')).toBeVisible()
  await send(amina, 'student-dm', 'Madame, je serai absente vendredi.')
  const rows = prof.locator('[data-testid^="class-dm-row-"][data-testid$="-name"]')
  await expect(rows).toHaveText(['Amina Benali'])
  await prof.locator('[data-testid^="class-dm-row-"][data-testid$="-open"]').first().click()
  await expect(bodies(prof, 'class-dm')).toHaveText(['Madame, je serai absente vendredi.'])
  await send(prof, 'class-dm', 'Merci de prévenir, envoyez le justificatif.')
  await expect(bodies(amina, 'student-dm')).toHaveText(['Madame, je serai absente vendredi.', 'Merci de prévenir, envoyez le justificatif.'])
  await expect(amina.locator('[data-testid^="student-dm-conversation-m-"][data-testid$="-professor"]')).toHaveText(['Enseignant'])

  // The classmate: no trace on the page or through the API.
  const aminaChat = ((await (await amina.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { id: string; kind: string }[] } }).chat
  const dmId = aminaChat.channels.find((c) => c.kind === 'dm')!.id
  await youssef.reload()
  await expect(youssef.getByTestId('student-dm-open')).toBeVisible()
  await expect(youssef.getByTestId('student-dm-conversation')).toHaveCount(0)
  await expect(youssef.getByText('Madame, je serai absente vendredi.')).toHaveCount(0)
  const youssefChat = ((await (await youssef.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { id: string }[] } }).chat
  expect(youssefChat.channels.map((c) => c.id)).not.toContain(dmId)
  expect((await youssef.request.get(`/app/chat/channels/${dmId}/messages`)).status()).toBe(404)
  expect((await youssef.request.get(`/app/classes/${cls.id}/chat/dms`)).status()).toBe(403)
  // Another class's student: 404.
  expect((await karim.request.get(`/app/chat/channels/${dmId}/messages`)).status()).toBe(404)

  // "Écrire" on Youssef's page: the professor writes first; Youssef reads it in his entry.
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const youssefId = members.find((m) => m.display_name === 'Youssef Alami')!.id
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${youssefId}`)
  await prof.getByTestId('student-details-write').click()
  await expect(prof.getByTestId('student-details-dm-conversation-empty')).toBeVisible()
  await send(prof, 'student-details-dm', 'Youssef, passez me voir après le cours.')
  await expect(bodies(prof, 'student-details-dm')).toHaveText(['Youssef, passez me voir après le cours.'])
  await youssef.getByTestId('student-dm-open').click()
  await expect(bodies(youssef, 'student-dm')).toHaveText(['Youssef, passez me voir après le cours.'])
  await expect(amina.getByText('Youssef, passez me voir après le cours.')).toHaveCount(0)

  // Off: the students' entry goes live; the professor keeps the list, without a composer.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await expect(rows).toHaveText(['Youssef Alami', 'Amina Benali'])
  await prof.getByTestId('class-dm-switch').uncheck()
  await expect(prof.getByTestId('class-dm-off')).toBeVisible()
  for (const s of [amina, youssef]) await expect(s.getByTestId('student-dm')).toHaveCount(0)
  await prof.locator('[data-testid^="class-dm-row-"][data-testid$="-open"]').last().click()
  await expect(bodies(prof, 'class-dm')).toHaveText(['Madame, je serai absente vendredi.', 'Merci de prévenir, envoyez le justificatif.'])
  await expect(prof.getByTestId('class-dm-conversation-composer')).toHaveCount(0)
  await expect(prof.getByTestId('class-dm-conversation-notice')).toBeVisible()
  expect((await amina.request.get(`/app/chat/channels/${dmId}/messages`)).status()).toBe(403)
  // Sends refused for both sides while off.
  for (const [who, p] of [['a', amina], ['p', prof]] as const) {
    const res = await p.request.post(`/app/chat/channels/${dmId}/messages`, { data: { client_id: `e2e-off-${who}-${stamp}`, body: 'Encore là ?' } })
    expect(res.status()).toBe(403)
    expect(((await res.json()) as { error: { code: string } }).error.code).toBe('chat_disabled')
  }
})
