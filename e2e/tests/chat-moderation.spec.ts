import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Chat moderation (M8-T04b): the professor deletes a student's message (the
// students see "par l'enseignant" live); mutes a student from the Students
// tab (her class composer is replaced live, her DM still sends, a refused
// class send is 403 chat_muted); a student reports a classmate's message
// (the professor's bell, the "Signalements" list, "Voir le message",
// "Marquer comme traité"); a student sees no owner action. The menus'
// paging, the jump's older pages and the Arabic copy are covered by the
// component tests (web/src/pages/ChatModeration.test.tsx).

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

const row = (p: Page, side: string, text: string) => p.locator(`[data-testid^="${side}-conversation-m-"][data-message-id]`).filter({ hasText: text })

async function send(p: Page, side: string, text: string) {
  const input = p.getByTestId(`${side}-conversation-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

test('moderation: delete, mute (DM still open), report through the bell, a student moderates nothing', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat-mod', 'E2E Modération')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `mod-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Mod')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Systèmes', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (await prof.request.post('/app/classes', { data: { title: 'L2 Systèmes', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
    class: { id: string; join_code: string }
  }).class

  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `mod-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `mod-y-${stamp}@e2e.test`)

  // Both switches on.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await prof.getByTestId('class-chat-switch').check()
  await expect(prof.getByTestId('class-chat-conversation-empty')).toBeVisible()
  await prof.getByTestId('class-dm-switch').check()
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}?tab=discussion`)
    await expect(s.getByTestId('student-chat-conversation-empty')).toBeVisible()
  }

  await send(youssef, 'student-chat', 'Message hors sujet à supprimer')
  await send(youssef, 'student-chat', 'Propos à signaler')
  await send(amina, 'student-chat', 'Bonjour à tous')

  // A student sees no owner action: no menu, no delete on others' messages; "Signaler" on a classmate's only.
  await expect(row(amina, 'student-chat', 'Propos à signaler')).toBeVisible()
  await expect(amina.locator('[data-testid^="student-chat-conversation-m-"][data-testid$="-actions"]')).toHaveCount(0)
  await expect(row(amina, 'student-chat', 'Propos à signaler').locator('[data-testid$="-delete"]')).toHaveCount(0)
  await expect(row(amina, 'student-chat', 'Bonjour à tous').locator('[data-testid$="-report"]')).toHaveCount(0)
  // Nor through the API.
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const youssefId = members.find((m) => m.display_name === 'Youssef Alami')!.id
  expect((await amina.request.put(`/app/classes/${cls.id}/members/${youssefId}/chat-mute`, { data: { muted: true } })).status()).toBe(403)
  expect((await amina.request.get(`/app/classes/${cls.id}/chat/reports`)).status()).toBe(403)

  // The professor deletes Youssef's message: the students see the tombstone live.
  const target = row(prof, 'class-chat', 'Message hors sujet à supprimer')
  await target.locator('[data-testid$="-actions"]').click()
  await prof.locator('[data-testid$="-actions-delete"]').click()
  await expect(prof.getByTestId('class-chat-conversation-delete-text')).toContainText('Youssef Alami')
  await prof.getByTestId('class-chat-conversation-delete-confirm').click()
  for (const p of [prof, amina, youssef]) {
    const side = p === prof ? 'class-chat' : 'student-chat'
    await expect(p.locator(`[data-testid^="${side}-conversation-m-"][data-testid$="-tombstone"]`)).toHaveText(['Message supprimé par l’enseignant'])
    await expect(p.getByText('Message hors sujet à supprimer')).toHaveCount(0)
  }

  // Amina reports Youssef's other message with a reason.
  await row(amina, 'student-chat', 'Propos à signaler').locator('[data-testid$="-report"]').click()
  // On the phone sheet (UX3-T07) the details field is not focused on open: the keyboard would cover the kinds.
  await expect(amina.getByTestId('student-chat-conversation-report-reason')).not.toBeFocused()
  await amina.getByTestId('student-chat-conversation-report-reason').fill('Propos insultants')
  await expect(amina.getByTestId('student-chat-conversation-report-counter')).toContainText('17')
  await amina.getByTestId('student-chat-conversation-report-submit').click()
  await expect(amina.getByText('Message signalé à l’enseignant.')).toBeVisible()
  // Again: told plainly.
  await row(amina, 'student-chat', 'Propos à signaler').locator('[data-testid$="-report"]').click()
  await amina.getByTestId('student-chat-conversation-report-submit').click()
  await expect(amina.getByTestId('student-chat-conversation-report-error')).toHaveText('Vous avez déjà signalé ce message.')
  await amina.getByTestId('student-chat-conversation-report-cancel').click()

  // The professor's bell names it live and leads to "Signalements".
  const bell = 'prof-shell-topbar-bell'
  await expect(prof.getByTestId(`${bell}-badge`)).toBeVisible()
  await expect(prof.getByTestId(bell)).toHaveAccessibleName('Notifications, 1 non lue')
  // Notified once (the second report was refused): one bell item after a reload.
  await prof.goto(`/workspace/${orgId}`)
  await prof.getByTestId(bell).click()
  const item = prof.locator('[data-kind="chat.reported"]')
  await expect(item).toHaveCount(1)
  await expect(item).toContainText(/Un message a été signalé dans la discussion de \W?L2 Systèmes/)
  await item.click()
  await expect(prof).toHaveURL(/tab=discussion/)
  const reports = prof.locator('[data-testid^="class-reports-row-"][data-testid$="-body"]')
  await expect(reports).toHaveText(['« Propos à signaler »'])
  // The reporter and his note are the owner's review (UX3-T06), never the list's.
  await expect(prof.getByTestId('class-report-review-fact-reporters-value')).toHaveText('Amina B.')
  await expect(prof.getByTestId('class-report-review-note')).toContainText('Propos insultants')
  await prof.getByTestId('class-report-review-jump').click()
  const reported = row(prof, 'class-chat', 'Propos à signaler')
  await expect(reported).toHaveAttribute('data-highlighted', 'true')
  await expect(reported).toBeFocused()
  // The professor deletes the reported message: the report stays open, on the tombstone, without its text.
  await reported.locator('[data-testid$="-actions"]').click()
  await prof.locator('[data-testid$="-actions-delete"]').click()
  await prof.getByTestId('class-chat-conversation-delete-confirm').click()
  await prof.getByTestId('class-discussion-reports-examine').click()
  const tombstones = prof.locator('[data-testid^="class-reports-row-"][data-testid$="-tombstone"]')
  await expect(tombstones).toHaveText(['Message supprimé'])
  await expect(reports).toHaveCount(0)
  await expect(prof.getByText('Propos à signaler')).toHaveCount(0)
  // "Classer sans suite" closes it, with no action on the message.
  await prof.getByTestId('class-report-review-decision-dismiss').check({ force: true })
  await prof.getByTestId('class-report-review-apply').click()
  await expect(prof.getByTestId('class-reports-empty')).toBeVisible()
  await prof.getByTestId('class-reports-filter-handled').click()
  await expect(tombstones).toHaveText(['Message supprimé'])
  await expect(prof.locator('[data-testid^="class-reports-row-"][data-testid$="-handled"]')).toHaveCount(1)

  // Search (UX3-T06): live messages only, highlighted, the thread around the hit.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion`)
  await prof.getByTestId('class-chat-search-open').click()
  await prof.getByTestId('discussion-search-input').fill('bonjour')
  const hit = prof.locator('[data-testid^="discussion-search-hit-"][data-testid$="-excerpt"]')
  await expect(hit).toHaveCount(1)
  await expect(hit.locator('mark')).toHaveText('Bonjour')
  await expect(prof.getByTestId('discussion-search-banner-position')).toHaveText('1 sur 1')
  await expect(prof.locator('[data-testid^="discussion-search-msg-"][data-highlighted]')).toContainText('Bonjour à tous')
  // A deleted message is never a result.
  await prof.getByTestId('discussion-search-input').fill('Propos')
  await expect(prof.getByTestId('discussion-search-empty')).toBeVisible()

  // A decision (UX3-T06): Youssef reports Amina's message; "Avertir en privé" sends the text as written.
  await row(youssef, 'student-chat', 'Bonjour à tous').locator('[data-testid$="-report"]').click()
  await youssef.getByTestId('student-chat-conversation-report-submit').click()
  await expect(youssef.getByText('Message signalé à l’enseignant.')).toBeVisible()
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=discussion&chat=reports`)
  await expect(prof.getByTestId('class-report-review-fact-reporters-value')).toHaveText('Youssef A.')
  // Warning needs the author: enabled once the review is read.
  await expect(prof.getByTestId('class-report-review-decision-warn')).toBeEnabled()
  await prof.getByTestId('class-report-review-decision-warn').check({ force: true })
  await prof.getByTestId('class-report-review-warn-text').fill('Merci de rester courtois.')
  await prof.getByTestId('class-report-review-apply').click()
  await expect(prof.getByText('Avertissement envoyé en privé.')).toBeVisible()
  await expect(prof.getByTestId('class-reports-empty')).toBeVisible()
  await expect(prof.locator('[data-testid^="class-report-aside-recent-"][data-testid$="-badge"]').first()).toHaveText('Averti')
  // Amina now has a private conversation with the professor.
  const aminaChat = (await (await amina.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { kind: string }[] } }
  expect(aminaChat.chat.channels.some((c) => c.kind === 'dm')).toBe(true)

  // The professor mutes Youssef from the Students tab: his class composer is replaced live; his DM still sends.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  await prof.getByTestId(`students-table-actions-${youssefId}`).click()
  await prof.getByTestId(`students-mute-${youssefId}`).click()
  await expect(prof.getByTestId(`students-status-muted-${youssefId}-trigger`)).toHaveAttribute('aria-label', 'Muet')
  await expect(youssef.getByTestId('student-chat-conversation-notice')).toHaveText(/Vous ne pouvez plus écrire dans ce canal/)
  await expect(youssef.getByTestId('student-chat-conversation-composer')).toHaveCount(0)
  await expect(amina.getByTestId('student-chat-conversation-composer-input')).toBeVisible()
  const chat = ((await (await youssef.request.get(`/app/classes/${cls.id}/chat`)).json()) as { chat: { channels: { id: string; kind: string }[] } }).chat
  const classChannel = chat.channels.find((c) => c.kind === 'class')!.id
  const refused = await youssef.request.post(`/app/chat/channels/${classChannel}/messages`, { data: { client_id: `e2e-muted-${stamp}`, body: 'Encore ?' } })
  expect(refused.status()).toBe(403)
  expect(((await refused.json()) as { error: { code: string } }).error.code).toBe('chat_muted')
  await youssef.getByTestId('student-dm-open').click()
  await send(youssef, 'student-dm', 'Madame, je suis désolé.')
  await expect(youssef.locator('[data-testid^="student-dm-conversation-m-"][data-testid$="-body"]')).toHaveText(['Madame, je suis désolé.'])

  // The mute is lifted: the composer comes back live.
  await prof.getByTestId(`students-table-actions-${youssefId}`).click()
  await prof.getByTestId(`students-mute-${youssefId}`).click()
  await expect(prof.getByTestId(`students-muted-${youssefId}`)).toHaveCount(0)
  await expect(youssef.getByTestId('student-chat-conversation-composer-input')).toBeVisible()
})
