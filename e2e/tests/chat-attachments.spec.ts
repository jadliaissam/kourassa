import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Chat attachments (M8-T03b): a student sends a photo with text and a PDF
// alone; a classmate and the professor see the photo inline (loaded from the
// bucket) and the PDF as a download chip; a removed student's file reads are
// 404; a deleted message's file no longer downloads. The browser checks, the
// progress, the cancel and the retry are covered by the component tests
// (web/src/pages/ChatAttachments.test.tsx) and the server's rules by
// internal/chat and internal/files (docs/specs/chat.md).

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

// A 4x3 red PNG and a one-page PDF.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAQAAAADCAIAAAA7ljmRAAAAEElEQVR4nGP4z8AARww4OQD1MQv1NXv7ggAAAABJRU5ErkJggg==',
  'base64',
)
const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n',
)

const images = (p: Page, side: string) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-file-image-img"]`)
const chips = (p: Page, side: string) => p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-file-chip"]`)

test('attachments: a photo and a PDF sent and seen by a classmate; a removed student and a deleted message lose the file', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat-files', 'E2E Pièces jointes')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `files-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Pièces')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Optique', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (await prof.request.post('/app/classes', { data: { title: 'L2 Optique', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
    class: { id: string; join_code: string }
  }).class
  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `files-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `files-y-${stamp}@e2e.test`)

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await prof.getByTestId('class-chat-switch').check()
  await expect(prof.getByTestId('class-chat-conversation-empty')).toBeVisible()
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()
  }

  // A photo with text: previewed in the composer, then inline for everyone, loaded from the bucket.
  // The org's limits come with the chat list: the input accepts its types, the hint tells its size.
  for (const ext of [/(^|,)\.png(,|$)/, /(^|,)\.pdf(,|$)/]) await expect(amina.getByTestId('student-chat-conversation-composer-file-input')).toHaveAttribute('accept', ext)
  await expect(amina.getByTestId('student-chat-conversation-composer-attach-hint')).toContainText('10')
  await amina.getByTestId('student-chat-conversation-composer-file-input').setInputFiles({ name: 'tableau.png', mimeType: 'image/png', buffer: PNG })
  await expect(amina.getByTestId('student-chat-conversation-composer-file-name')).toHaveText('tableau.png')
  await amina.getByTestId('student-chat-conversation-composer-input').fill('Le tableau de ce matin')
  await amina.getByTestId('student-chat-conversation-composer-send').click()
  for (const [p, side] of [[amina, 'student-chat'], [youssef, 'student-chat'], [prof, 'class-chat']] as const) {
    await expect(images(p, side)).toHaveCount(1)
    await expect(images(p, side)).toHaveAttribute('alt', 'tableau.png')
    await expect.poll(() => images(p, side).evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBe(4)
  }

  // A PDF alone: a download chip; the classmate downloads it.
  await amina.getByTestId('student-chat-conversation-composer-file-input').setInputFiles({ name: 'sujet.pdf', mimeType: 'application/pdf', buffer: PDF })
  await amina.getByTestId('student-chat-conversation-composer-send').click()
  for (const [p, side] of [[amina, 'student-chat'], [youssef, 'student-chat'], [prof, 'class-chat']] as const) {
    await expect(chips(p, side)).toHaveCount(1)
    await expect(chips(p, side)).toContainText('sujet.pdf')
  }
  const href = (await chips(youssef, 'student-chat').getAttribute('href'))!
  const pdf = await youssef.request.get(href)
  expect(pdf.status()).toBe(200)
  expect(pdf.headers()['content-type']).toBe('application/pdf')
  expect((await pdf.body()).equals(PDF)).toBe(true)
  const imgHref = (await youssef.locator('[data-testid$="-file-image"]').getAttribute('href'))!
  expect((await youssef.request.get(imgHref, { maxRedirects: 0 })).status()).toBe(302)

  // Youssef is removed from the class: both files are 404 for him.
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const youssefId = members.find((m) => m.display_name === 'Youssef Alami')!.id
  expect((await prof.request.post(`/app/classes/${cls.id}/members/${youssefId}/remove`)).status()).toBe(204)
  for (const url of [href, imgHref]) expect((await youssef.request.get(url, { maxRedirects: 0 })).status()).toBe(404)
  // The others still read them.
  expect((await amina.request.get(href, { maxRedirects: 0 })).status()).toBe(302)

  // Amina deletes the PDF's message: a tombstone, and the file is gone for everyone.
  const pdfRow = amina.locator('[data-testid^="student-chat-conversation-m-"]:has([data-testid$="-file-chip"])').first()
  await pdfRow.locator('[data-testid$="-delete"]').click()
  await expect(amina.getByTestId('student-chat-conversation-delete-quote')).toHaveText('sujet.pdf')
  await amina.getByTestId('student-chat-conversation-delete-confirm').click()
  await expect(chips(amina, 'student-chat')).toHaveCount(0)
  await expect(chips(prof, 'class-chat')).toHaveCount(0)
  await expect(prof.locator('[data-testid^="class-chat-conversation-m-"][data-testid$="-tombstone"]')).toHaveText(['Message supprimé par l’auteur'])
  for (const p of [amina, prof]) expect((await p.request.get(href, { maxRedirects: 0 })).status()).toBe(404)
  // The photo stays.
  expect((await prof.request.get(imgHref, { maxRedirects: 0 })).status()).toBe(302)
})
