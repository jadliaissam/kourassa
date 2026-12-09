import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Class chat (M8-T01b): the professor turns the class's discussion on; two
// students of the class and the professor exchange messages live; a student
// of another class cannot see it; an own delete shows a tombstone to the
// others; off hides it from the students. Optimistic states, retries, links,
// day separators and read-only modes are covered by the component tests and
// the backend's (docs/specs/chat.md).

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

const bodies = (p: Page, side: 'student-chat' | 'class-chat') => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-body"]`)

async function send(p: Page, side: 'student-chat' | 'class-chat', text: string) {
  const input = p.getByTestId(`${side}-conversation-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

test('the class discussion: on, live between two students and the professor, private to the class, own delete, off', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat', 'E2E Discussion')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `chat-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Discussion')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Systèmes', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const newClass = async (title: string) =>
    ((await (await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
      class: { id: string; join_code: string }
    }).class
  const cls = await newClass('L3 Systèmes')
  const other = await newClass('M1 Systèmes')

  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `chat-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `chat-y-${stamp}@e2e.test`)
  const karim = await joinAs(browser, other.join_code, 'Karim Idrissi', `chat-k-${stamp}@e2e.test`)

  // Off by default: the students' pages have no discussion.
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-announcements')).toBeVisible()
    await expect(s.getByTestId('student-chat')).toHaveCount(0)
  }

  // The professor turns it on: the students' pages show it live.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await expect(prof.getByTestId('class-chat-never')).toBeVisible()
  await prof.getByTestId('class-chat-switch').check()
  await expect(prof.getByTestId('class-chat-conversation-empty')).toBeVisible()
  for (const s of [amina, youssef]) await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()

  // Live both ways.
  await send(amina, 'student-chat', 'Bonjour, le TP est à rendre quand ?')
  await expect(bodies(youssef, 'student-chat')).toHaveText(['Bonjour, le TP est à rendre quand ?'])
  await expect(bodies(prof, 'class-chat')).toHaveText(['Bonjour, le TP est à rendre quand ?'])
  await send(prof, 'class-chat', 'Vendredi, voir https://example.org/tp')
  for (const s of [amina, youssef]) {
    await expect(bodies(s, 'student-chat')).toHaveText(['Bonjour, le TP est à rendre quand ?', 'Vendredi, voir https://example.org/tp'])
    await expect(s.locator('[data-testid^="student-chat-conversation-m-"][data-testid$="-professor"]')).toHaveText(['Enseignant'])
    await expect(s.locator('[data-testid^="student-chat-conversation-m-"][data-testid$="-body-link-1"]')).toHaveAttribute('href', 'https://example.org/tp')
  }
  await send(youssef, 'student-chat', 'Merci !')
  await expect(bodies(amina, 'student-chat')).toHaveText(['Bonjour, le TP est à rendre quand ?', 'Vendredi, voir https://example.org/tp', 'Merci !'])

  // Another class's student sees none of it, on the page or through the API.
  const chat = ((await (await prof.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { id: string }[] } }).chat
  const channelId = chat.channels[0]!.id
  await karim.goto(`/home/classes/${other.id}?tab=discussion`)
  await expect(karim.getByTestId('student-announcements')).toBeVisible()
  await expect(karim.getByTestId('student-chat')).toHaveCount(0)
  expect((await karim.request.get(`/app/chat/channels/${channelId}/messages`)).status()).toBe(404)
  expect((await karim.request.get(`/app/classes/${cls.id}/chat`)).status()).toBe(404)

  // Amina deletes her own message (a dialog): the others see a tombstone.
  const own = amina.locator('[data-testid^="student-chat-conversation-m-"][data-testid$="-delete"]')
  await expect(own).toHaveCount(1)
  await own.click()
  await amina.getByTestId('student-chat-conversation-delete-confirm').click()
  const tombstones = (p: Page, side: 'student-chat' | 'class-chat') => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-tombstone"]`)
  await expect(tombstones(amina, 'student-chat')).toHaveText(['Message supprimé par l’auteur'])
  await expect(tombstones(youssef, 'student-chat')).toHaveText(['Message supprimé par l’auteur'])
  await expect(tombstones(prof, 'class-chat')).toHaveText(['Message supprimé par l’auteur'])
  await expect(bodies(youssef, 'student-chat')).toHaveText(['Vendredi, voir https://example.org/tp', 'Merci !'])

  // Off: hidden from the students live; the professor keeps the history, without a composer.
  await prof.getByTestId('class-chat-switch').uncheck()
  await expect(prof.getByTestId('class-chat-conversation-notice')).toBeVisible()
  await expect(prof.getByTestId('class-chat-conversation-composer')).toHaveCount(0)
  await expect(bodies(prof, 'class-chat')).toHaveText(['Vendredi, voir https://example.org/tp', 'Merci !'])
  for (const s of [amina, youssef]) await expect(s.getByTestId('student-chat')).toHaveCount(0)
  expect((await amina.request.get(`/app/chat/channels/${channelId}/messages`)).status()).toBe(403)
})
