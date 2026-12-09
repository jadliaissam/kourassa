import { expect, test, type Browser, type Page, type WebSocketRoute } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Unread, typing, presence (M8-T05b): a student's messages raise the
// professor's badges (the Discussion tab and the navigation) in two tabs;
// a reload and a socket reconnect keep the counts right; opening the
// channel marks it read and clears the badges, also in the second tab
// (chat.read); a DM's row has its own badge; typing shows to the other party
// and never to a classmate in a DM; the student sees the professor online,
// the professor sees the students online, a classmate never sees another
// student's presence. Debounce, forward-only, impersonation and the 99+ cap
// are covered by the component tests (web/src/pages/ChatUnread.test.tsx) and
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

async function send(p: Page, side: string, text: string) {
  const input = p.getByTestId(`${side}-conversation-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

const navBadge = (p: Page) => p.getByTestId('prof-shell-rail-item-classes-badge')
const tabBadge = (p: Page) => p.getByTestId('class-tabs-tab-discussion-badge')

test('unread badges, read marks across tabs, reconnect, typing and presence', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat-unread', 'E2E Non lus')
  await ensureSemester(page, orgId)
  const profCtx = await browser.newContext()
  const prof = await profCtx.newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `unread-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Unread')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Compilation', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (
    await prof.request.post('/app/classes', { data: { title: 'L3 Compilation', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  ).json()) as { class: { id: string; join_code: string } }).class
  expect((await prof.request.put(`/app/classes/${cls.id}/chat-settings`, { data: { class_enabled: true, dm_enabled: true } })).status()).toBe(200)

  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `unread-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `unread-y-${stamp}@e2e.test`)
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const aminaId = members.find((m) => m.display_name === 'Amina Benali')!.id
  const youssefId = members.find((m) => m.display_name === 'Youssef Alami')!.id

  // Two tabs of the professor on the class's overview; the second one's socket can be cut.
  const classUrl = `/workspace/${orgId}/classes/${cls.id}`
  await prof.goto(classUrl)
  await expect(prof.getByTestId('class-tabs-tab-discussion')).toBeVisible()
  const prof2 = await profCtx.newPage()
  let refuse = false
  const live: { ws: WebSocketRoute; subscribed: boolean }[] = []
  await prof2.routeWebSocket(/\/app\/ws\?v=1$/, (ws) => {
    if (refuse) {
      void ws.close({ code: 1011, reason: 'test: server away' })
      return
    }
    const conn = { ws, subscribed: false }
    live.push(conn)
    ws.connectToServer().onMessage((msg) => {
      if (typeof msg === 'string' && msg.includes('"type":"subscribed"')) conn.subscribed = true
      ws.send(msg)
    })
  })
  await prof2.goto(classUrl)
  await expect.poll(() => live.length === 1 && live[0]!.subscribed).toBe(true)

  // Presence: the students see the professor online; a classmate learns nothing of another student.
  await expect
    .poll(async () => ((await (await amina.request.get(`/app/classes/${cls.id}/chat/presence`)).json()) as { professor_online: boolean }).professor_online)
    .toBe(true)
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()
    await expect(s.getByTestId('student-chat-presence')).toHaveAttribute('data-online', 'true')
    await expect(s.getByTestId('student-chat-presence-text')).toHaveText('Enseignant en ligne')
    await expect(s.getByTestId('class-chat-online')).toHaveCount(0)
  }
  const classmateView = (await (await youssef.request.get(`/app/classes/${cls.id}/chat/presence`)).json()) as Record<string, unknown>
  // A classmate learns the professor's state and the people count (UX3-T02s), never another student's id.
  expect(Object.keys(classmateView).sort()).toEqual(['online_count', 'professor_online'])

  // Amina writes twice: both professor tabs show 2 on the Discussion tab and in the navigation.
  await send(amina, 'student-chat', 'Bonjour, une question sur le TP.')
  await send(amina, 'student-chat', 'Le lexer doit-il gérer les commentaires ?')
  for (const p of [prof, prof2]) {
    await expect(tabBadge(p)).toHaveText('2')
    await expect(navBadge(p)).toHaveText('2')
    await expect(p.getByTestId('class-tabs-tab-discussion')).toHaveAccessibleName('Discussion 2 messages non lus')
  }

  // A reload keeps the count.
  await prof.reload()
  await expect(tabBadge(prof)).toHaveText('2')
  await expect(navBadge(prof)).toHaveText('2')

  // The second tab's socket is cut; a message meanwhile; after the reconnect its counts are right.
  refuse = true
  await live[0]!.ws.close({ code: 1001, reason: 'test: cut' })
  await expect(prof2.getByTestId('offline-banner')).toBeVisible()
  await send(amina, 'student-chat', 'Et les chaînes multilignes ?')
  await expect(tabBadge(prof)).toHaveText('3')
  refuse = false
  await expect.poll(() => live.length >= 2 && live.at(-1)!.subscribed, { timeout: 20_000 }).toBe(true)
  await expect(tabBadge(prof2)).toHaveText('3')
  await expect(navBadge(prof2)).toHaveText('3')

  // The professor opens the Discussion in the first tab: read within a second, the badges clear, also in the second tab.
  await prof.getByTestId('class-tabs-tab-discussion').click()
  await expect(prof.locator('[data-testid^="class-chat-conversation-m-"][data-testid$="-body"]')).toHaveCount(3)
  await expect(tabBadge(prof)).toHaveCount(0)
  await expect(navBadge(prof)).toHaveCount(0)
  await expect(prof.getByTestId('class-chat-unread')).toHaveCount(0)
  await expect(tabBadge(prof2)).toHaveCount(0)
  await expect(navBadge(prof2)).toHaveCount(0)

  // The professor sees both students online, by name.
  await expect(prof.getByTestId('class-chat-online-count')).toHaveText('2 étudiants en ligne')
  await expect(prof.getByTestId(`class-chat-online-member-${aminaId}-name`)).toHaveText('Amina Benali')
  await expect(prof.getByTestId(`class-chat-online-member-${youssefId}-name`)).toHaveText('Youssef Alami')

  // A DM: its row carries its own badge (and the online dot) until the professor opens it.
  await amina.getByTestId('student-dm-open').click()
  await expect(amina.getByTestId('student-dm-conversation-empty')).toBeVisible()
  await send(amina, 'student-dm', 'Madame, une question privée.')
  await expect(prof.getByTestId(`class-dm-row-${aminaId}-unread-count`)).toHaveText('1')
  await expect(prof.getByTestId(`class-dm-row-${aminaId}-online`)).toBeVisible()
  await expect(tabBadge(prof2)).toHaveText('1')
  await prof.getByTestId(`class-dm-row-${aminaId}-open`).click()
  await expect(prof.locator('[data-testid^="class-dm-conversation-m-"][data-testid$="-body"]')).toHaveText(['Madame, une question privée.'])
  await expect(prof.getByTestId(`class-dm-row-${aminaId}-unread`)).toHaveCount(0)
  await expect(tabBadge(prof2)).toHaveCount(0)

  // Typing in the DM: the other party sees it, both ways.
  await youssef.getByTestId('student-dm-open').click()
  await expect(youssef.getByTestId('student-dm-conversation-empty')).toBeVisible()
  await amina.getByTestId('student-dm-conversation-composer-input').fill('Je voulais aussi')
  await expect(prof.getByTestId('class-dm-conversation-typing')).toHaveText(new RegExp('^\u2068?Amina Benali\u2069? est en train d’écrire…$'))
  await prof.getByTestId('class-dm-conversation-composer-input').fill('Oui ?')
  await expect(amina.getByTestId('student-dm-conversation-typing')).toHaveText(new RegExp('^\u2068?Test Unread Prof\u2069? est en train d’écrire…$'))

  // Then the professor types in the class channel: once that frame has reached the classmate,
  // neither DM frame did (his DM line is empty, his class line names only the professor).
  // One conversation shows in the thread column (UX3-T05): back to the class channel first.
  await prof.getByTestId('class-chat-row-open').click()
  await prof.getByTestId('class-chat-conversation-composer-input').fill('Je réponds à tous')
  await expect(youssef.getByTestId('student-chat-conversation-typing')).toHaveText(new RegExp('^\u2068?Test Unread Prof\u2069? est en train d’écrire…$'))
  await expect(youssef.getByTestId('student-dm-conversation-typing')).toHaveText('')

  // Typing in the class channel shows to the class (accepted: activity, not presence), never to the typer herself.
  await youssef.getByTestId('student-chat-conversation-composer-input').fill('Moi aussi')
  await expect(prof.getByTestId('class-chat-conversation-typing')).toHaveText(new RegExp('^\u2068?Youssef Alami\u2069? est en train d’écrire…$'))
  await expect(amina.getByTestId('student-chat-conversation-typing')).toContainText('Youssef Alami')
  await expect(youssef.getByTestId('student-chat-conversation-typing')).not.toContainText('Youssef Alami')
  // The DM line goes 5 s after the last frame: back in the DM, its line is empty.
  await prof.locator('[data-testid^="class-dm-row-"][data-testid$="-open"]').first().click()
  await expect(prof.getByTestId('class-dm-conversation-typing')).toHaveText('', { timeout: 10_000 })
})
