import { expect, test, type Browser, type Page, type WebSocketRoute } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn, unzip } from './helpers'

test.beforeAll(requireAdminEnv)

// M8's journey (M8-T06b, the demo checklist in short; docs/releases/v1.5.md).
// 1. The professor turns the class channel and the private messages on; two
//    students and the professor talk live; a student of another class sees
//    nothing. A student writes privately to the professor; a classmate sees
//    no trace of it. A photo (inline) and a PDF; a removed student opens
//    neither.
// 2. Unread badges in the professor's two tabs, cleared in both by reading
//    in one; "en train d'écrire"; the professor deletes a message
//    (tombstone), handles a report from the bell and mutes a student, who
//    still writes privately; chat off hides the channel, on brings the
//    history back. The student's export holds chat_messages.csv.
// Each item's details (refusals, retries, reconnects, read-only modes) are
// the chat specs' (chat, chat-dm, chat-attachments, chat-moderation,
// chat-unread) and the backend's tests. Every test here creates accounts
// through the mail catcher, so production skips them (before any sign-in).

// Unique across parallel workers (m5.spec: the same millisecond gave the same address).
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

// A 4x3 red PNG and a one-page PDF (as chat-attachments.spec).
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAQAAAADCAIAAAA7ljmRAAAAEElEQVR4nGP4z8AARww4OQD1MQv1NXv7ggAAAABJRU5ErkJggg==',
  'base64',
)
const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n',
)

type Side = 'student-chat' | 'class-chat' | 'student-dm' | 'class-dm'
const bodies = (p: Page, side: Side) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-body"]`)
const tombstones = (p: Page, side: Side) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-tombstone"]`)
const row = (p: Page, side: Side, text: string) => p.locator(`[data-testid^="${side}-conversation-m-"][data-message-id]`).filter({ hasText: text })
const images = (p: Page, side: Side) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-file-image-img"]`)
const chips = (p: Page, side: Side) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-file-chip"]`)

async function send(p: Page, side: Side, text: string) {
  const input = p.getByTestId(`${side}-conversation-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

/** Watches the page's sockets; the result tells whether its latest one has been subscribed. */
async function watchSocket(p: Page): Promise<() => boolean> {
  const live: { ws: WebSocketRoute; subscribed: boolean }[] = []
  await p.routeWebSocket(/\/app\/ws\?v=1$/, (ws) => {
    const conn = { ws, subscribed: false }
    live.push(conn)
    ws.connectToServer().onMessage((msg) => {
      if (typeof msg === 'string' && msg.includes('"type":"subscribed"')) conn.subscribed = true
      ws.send(msg)
    })
  })
  return () => live.length > 0 && live.at(-1)!.subscribed
}

/** The rows of a CSV (RFC 4180: quoted fields, doubled quotes, commas and line breaks inside quotes). */
function parseCSV(text: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let quoted = false
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        field += '"'
        i++
      } else if (c === '"') quoted = false
      else field += c
    } else if (c === '"') quoted = true
    else if (c === ',') {
      row.push(field)
      field = ''
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && text[i + 1] === '\n') i++
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else field += c
  }
  if (field !== '' || row.length > 0) rows.push([...row, field])
  return rows
}

interface Setup {
  prof: Page
  orgId: string
  newClass: (title: string) => Promise<{ id: string; join_code: string }>
}

/** A new professor of the org e2e-m8 (through the invite), who makes classes that approve joins at once. */
async function setup(page: Page, browser: Browser): Promise<Setup> {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m8', 'E2E M8')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `m8-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E M8 Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Chimie', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const newClass = async (title: string) => {
    const res = await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
    expect(res.status()).toBe(201)
    return ((await res.json()) as { class: { id: string; join_code: string } }).class
  }
  return { prof, orgId, newClass }
}

async function memberId(prof: Page, classId: string, name: string): Promise<string> {
  const members = ((await (await prof.request.get(`/app/classes/${classId}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  return members.find((m) => m.display_name === name)!.id
}

test('the class channel live, a private conversation, a photo and a PDF; another class and a removed student see nothing', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)
  const { prof, orgId, newClass } = await setup(page, browser)
  const cls = await newClass('L3 Chimie')
  const other = await newClass('M1 Chimie')
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `m8-a-${unique()}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `m8-y-${unique()}@e2e.test`)
  const karim = await joinAs(browser, other.join_code, 'Karim Idrissi', `m8-k-${unique()}@e2e.test`)

  // Karim's own class has its channel on: his page holds a live conversation while the exchange below happens.
  expect((await prof.request.put(`/app/classes/${other.id}/chat-settings`, { data: { class_enabled: true } })).status()).toBe(200)
  await karim.goto(`/home/classes/${other.id}?tab=discussion`)
  await expect(karim.getByTestId('student-chat-conversation-empty')).toBeVisible()

  // Off by default; the professor turns both switches on and the students' pages show them live.
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-announcements')).toBeVisible()
    await expect(s.getByTestId('student-chat')).toHaveCount(0)
  }
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await prof.getByTestId('class-chat-switch').check()
  await expect(prof.getByTestId('class-chat-conversation-empty')).toBeVisible()
  await prof.getByTestId('class-dm-switch').check()
  await expect(prof.getByTestId('class-dm-off')).toHaveCount(0)
  for (const s of [amina, youssef]) {
    await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()
    await expect(s.getByTestId('student-dm-open')).toBeVisible()
  }

  // Two students and the professor, live.
  await send(amina, 'student-chat', 'Bonjour, le TP de chimie est pour quand ?')
  await expect(bodies(youssef, 'student-chat')).toHaveText(['Bonjour, le TP de chimie est pour quand ?'])
  await expect(bodies(prof, 'class-chat')).toHaveText(['Bonjour, le TP de chimie est pour quand ?'])
  await send(prof, 'class-chat', 'Mardi en salle B12.')
  await send(youssef, 'student-chat', 'Merci Madame')
  for (const [p, side] of [[amina, 'student-chat'], [youssef, 'student-chat'], [prof, 'class-chat']] as const) {
    await expect(bodies(p, side)).toHaveText(['Bonjour, le TP de chimie est pour quand ?', 'Mardi en salle B12.', 'Merci Madame'])
  }

  // A student of another class sees nothing, on the page or through the API.
  const channels = async (p: Page) => ((await (await p.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { id: string; kind: string }[] } }).chat.channels
  const classChannel = (await channels(prof)).find((c) => c.kind === 'class')!.id
  // A positive event first: his own message shows in his class's conversation; by then none of L3's has reached it.
  await send(karim, 'student-chat', 'Bonjour la M1')
  await expect(bodies(karim, 'student-chat')).toHaveText(['Bonjour la M1'])
  for (const text of ['Bonjour, le TP de chimie est pour quand ?', 'Mardi en salle B12.', 'Merci Madame']) await expect(karim.getByText(text)).toHaveCount(0)
  expect((await karim.request.get(`/app/chat/channels/${classChannel}/messages`)).status()).toBe(404)
  expect((await karim.request.get(`/app/classes/${cls.id}/chat`)).status()).toBe(404)

  // Amina writes privately to the professor, who answers live; Youssef sees no trace of it.
  await amina.getByTestId('student-dm-open').click()
  await send(amina, 'student-dm', 'Madame je serai absente mardi.')
  await expect(prof.locator('[data-testid^="class-dm-row-"][data-testid$="-name"]')).toHaveText(['Amina Benali'])
  await prof.locator('[data-testid^="class-dm-row-"][data-testid$="-open"]').first().click()
  await expect(bodies(prof, 'class-dm')).toHaveText(['Madame je serai absente mardi.'])
  await send(prof, 'class-dm', 'Bien noté.')
  // The thread column shows one conversation (UX3-T05): back to the class channel.
  await prof.getByTestId('class-chat-row-open').click()
  await expect(bodies(amina, 'student-dm')).toHaveText(['Madame je serai absente mardi.', 'Bien noté.'])
  const dmId = (await channels(amina)).find((c) => c.kind === 'dm')!.id
  await youssef.reload()
  await expect(youssef.getByTestId('student-dm-open')).toBeVisible()
  // His page has loaded its conversations (the class channel's three messages) before the absence is checked.
  await expect(bodies(youssef, 'student-chat')).toHaveText(['Bonjour, le TP de chimie est pour quand ?', 'Mardi en salle B12.', 'Merci Madame'])
  await expect(youssef.getByText('Madame je serai absente mardi.')).toHaveCount(0)
  expect((await channels(youssef)).map((c) => c.id)).not.toContain(dmId)
  expect((await youssef.request.get(`/app/chat/channels/${dmId}/messages`)).status()).toBe(404)
  expect((await karim.request.get(`/app/chat/channels/${dmId}/messages`)).status()).toBe(404)

  // A photo with text and a PDF alone: the photo inline for everyone, the PDF a download chip.
  const input = amina.getByTestId('student-chat-conversation-composer-file-input')
  await input.setInputFiles({ name: 'paillasse.png', mimeType: 'image/png', buffer: PNG })
  await amina.getByTestId('student-chat-conversation-composer-input').fill('La paillasse ce matin')
  await amina.getByTestId('student-chat-conversation-composer-send').click()
  await input.setInputFiles({ name: 'protocole.pdf', mimeType: 'application/pdf', buffer: PDF })
  await amina.getByTestId('student-chat-conversation-composer-send').click()
  for (const [p, side] of [[amina, 'student-chat'], [youssef, 'student-chat'], [prof, 'class-chat']] as const) {
    await expect(images(p, side)).toHaveAttribute('alt', 'paillasse.png')
    await expect.poll(() => images(p, side).evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBe(4)
    await expect(chips(p, side)).toContainText('protocole.pdf')
  }
  const pdfHref = (await chips(youssef, 'student-chat').getAttribute('href'))!
  const imgHref = (await youssef.locator('[data-testid$="-file-image"]').getAttribute('href'))!
  for (const url of [pdfHref, imgHref]) expect((await youssef.request.get(url, { maxRedirects: 0 })).status()).toBe(302)

  // Youssef is removed from the class: neither file opens for him; the others still read them.
  const youssefId = await memberId(prof, cls.id, 'Youssef Alami')
  expect((await prof.request.post(`/app/classes/${cls.id}/members/${youssefId}/remove`)).status()).toBe(204)
  for (const url of [pdfHref, imgHref]) {
    expect((await youssef.request.get(url, { maxRedirects: 0 })).status()).toBe(404)
    expect((await amina.request.get(url, { maxRedirects: 0 })).status()).toBe(302)
  }
  expect((await youssef.request.get(`/app/chat/channels/${classChannel}/messages`)).status()).toBe(404)
})

test('unread in two tabs, typing, delete, a report from the bell, mute, chat off and on, the export', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)
  const { prof, orgId, newClass } = await setup(page, browser)
  const cls = await newClass('L2 Chimie')
  expect((await prof.request.put(`/app/classes/${cls.id}/chat-settings`, { data: { class_enabled: true, dm_enabled: true } })).status()).toBe(200)
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `m8-a-${unique()}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `m8-y-${unique()}@e2e.test`)
  const youssefId = await memberId(prof, cls.id, 'Youssef Alami')
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()
  }

  // The professor's two tabs on the class's overview, each tab's socket proven subscribed (as chat-unread.spec).
  const classUrl = `/workspace/${orgId}/classes/${cls.id}`
  const prof2 = await prof.context().newPage()
  const subscribed = await Promise.all([prof, prof2].map(watchSocket))
  for (const p of [prof, prof2]) {
    await p.goto(classUrl)
    await expect(p.getByTestId('class-tabs-tab-discussion')).toBeVisible()
  }
  for (const s of subscribed) await expect.poll(s).toBe(true)

  // Youssef writes twice: both tabs count 2 on the Discussion tab and in the navigation.
  await send(youssef, 'student-chat', 'Message hors sujet à supprimer')
  await send(youssef, 'student-chat', 'Propos à signaler')
  const tabBadge = (p: Page) => p.getByTestId('class-tabs-tab-discussion-badge')
  const navBadge = (p: Page) => p.getByTestId('prof-shell-rail-item-classes-badge')
  for (const p of [prof, prof2]) {
    await expect(tabBadge(p)).toHaveText('2')
    await expect(navBadge(p)).toHaveText('2')
  }
  // Read in the first tab: the badges clear in both.
  await prof.getByTestId('class-tabs-tab-discussion').click()
  await expect(bodies(prof, 'class-chat')).toHaveText(['Message hors sujet à supprimer', 'Propos à signaler'])
  for (const p of [prof, prof2]) {
    await expect(tabBadge(p)).toHaveCount(0)
    await expect(navBadge(p)).toHaveCount(0)
  }
  await prof2.close()

  // Amina types: the professor sees it; she sends.
  await amina.getByTestId('student-chat-conversation-composer-input').fill('Je reviens vers vous')
  await expect(prof.getByTestId('class-chat-conversation-typing')).toHaveText('Amina Benali est en train d’écrire…')
  await amina.getByTestId('student-chat-conversation-composer-input').press('Enter')
  await expect(bodies(prof, 'class-chat')).toHaveText(['Message hors sujet à supprimer', 'Propos à signaler', 'Je reviens vers vous'])

  // The professor deletes Youssef's first message: a tombstone for everyone.
  await row(prof, 'class-chat', 'Message hors sujet à supprimer').locator('[data-testid$="-actions"]').click()
  await prof.locator('[data-testid$="-actions-delete"]').click()
  await prof.getByTestId('class-chat-conversation-delete-confirm').click()
  for (const [p, side] of [[prof, 'class-chat'], [amina, 'student-chat'], [youssef, 'student-chat']] as const) {
    await expect(tombstones(p, side)).toHaveText(['Message supprimé par l’enseignant'])
    await expect(bodies(p, side)).toHaveText(['Propos à signaler', 'Je reviens vers vous'])
  }

  // Amina reports the other one; the professor's bell leads to "Signalements", where it is handled.
  await row(amina, 'student-chat', 'Propos à signaler').locator('[data-testid$="-report"]').click()
  await amina.getByTestId('student-chat-conversation-report-reason').fill('Propos insultants')
  await amina.getByTestId('student-chat-conversation-report-submit').click()
  await expect(amina.getByText('Message signalé à l’enseignant.')).toBeVisible()
  const bell = 'prof-shell-topbar-bell'
  await expect(prof.getByTestId(`${bell}-badge`)).toBeVisible()
  await expect(prof.getByTestId(bell)).toHaveAccessibleName('Notifications, 1 non lue')
  await prof.goto(`/workspace/${orgId}`)
  await prof.getByTestId(bell).click()
  await expect(prof.locator('[data-kind="chat.reported"]')).toHaveCount(1)
  await prof.locator('[data-kind="chat.reported"]').click()
  await expect(prof).toHaveURL(/tab=discussion/)
  await expect(prof.locator('[data-testid^="class-reports-row-"][data-testid$="-body"]')).toHaveText(['« Propos à signaler »'])
  await expect(prof.getByTestId('class-report-review-fact-reporters-value')).toHaveText('Amina B.')
  await prof.getByTestId('class-report-review-decision-dismiss').check({ force: true })
  await prof.getByTestId('class-report-review-apply').click()
  await expect(prof.getByTestId('class-reports-empty')).toBeVisible()

  // The professor mutes Youssef: his class composer goes, live; he still writes privately.
  await prof.goto(`${classUrl}?tab=students`)
  await prof.getByTestId(`students-table-actions-${youssefId}`).click()
  await prof.getByTestId(`students-mute-${youssefId}`).click()
  await expect(prof.getByTestId(`students-status-muted-${youssefId}-trigger`)).toHaveAttribute('aria-label', 'Muet')
  await expect(youssef.getByTestId('student-chat-conversation-notice')).toHaveText(/Vous ne pouvez plus écrire dans ce canal/)
  await expect(youssef.getByTestId('student-chat-conversation-composer')).toHaveCount(0)
  await youssef.getByTestId('student-dm-open').click()
  await send(youssef, 'student-dm', 'Madame je suis désolé.')
  await expect(bodies(youssef, 'student-dm')).toHaveText(['Madame je suis désolé.'])

  // Chat off: the students lose the channel, live; on again: the history is back.
  await prof.goto(`${classUrl}?tab=discussion`)
  await prof.getByTestId('class-chat-switch').uncheck()
  for (const s of [amina, youssef]) await expect(s.getByTestId('student-chat')).toHaveCount(0)
  await prof.getByTestId('class-chat-switch').check()
  for (const s of [amina, youssef]) {
    await expect(bodies(s, 'student-chat')).toHaveText(['Propos à signaler', 'Je reviens vers vous'])
    await expect(tombstones(s, 'student-chat')).toHaveText(['Message supprimé par l’enseignant'])
  }

  // Youssef's export: his own messages only (the deleted one without its text, the private one), never Amina's.
  const res = await youssef.request.get('/app/me/export')
  expect(res.status()).toBe(200)
  const zip = unzip(await res.body())
  const csv = parseCSV(zip.get('chat_messages.csv')!.replace(/^\uFEFF/, ''))
  expect(csv[0]).toEqual(['class', 'channel', 'sent_at', 'body', 'file', 'deleted_at', 'deleted_by'])
  const rows = csv.slice(1)
  expect(rows.map((r) => [r[0], r[1], r[3], r[6]])).toEqual([
    ['L2 Chimie', 'class', '', 'professor'],
    ['L2 Chimie', 'class', 'Propos à signaler', ''],
    ['L2 Chimie', 'dm', 'Madame je suis désolé.', ''],
  ])
  const data = JSON.parse(zip.get('data.json')!) as { chat_messages: { channel: string; body: string; deleted_by: string }[] }
  expect(data.chat_messages.map((m) => m.body)).toEqual(['', 'Propos à signaler', 'Madame je suis désolé.'])
  for (const name of ['chat_messages.csv', 'data.json']) {
    expect(zip.get(name)).not.toContain('Je reviens vers vous')
    expect(zip.get(name)).not.toContain('Message hors sujet')
    expect(zip.get(name)).not.toContain('Amina')
  }
})
