import { expect, test } from '@playwright/test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { ensureOrg, requireAdminEnv, signIn } from './helpers'

// Needs the mail catcher (MAILER=dir, E2E_MAIL_DIR), like invite-accept: the
// reset link travels by email. A professor of its own is created through an
// invite, so the admin's password never changes. Skipped against production.
const mailDir = process.env.E2E_MAIL_DIR

test.beforeAll(requireAdminEnv)

async function linkTo(to: string, template: string, path: string): Promise<string> {
  for (let i = 0; i < 50; i++) {
    for (const f of readdirSync(mailDir!).filter((f) => f.endsWith('.json') && !f.startsWith('.')).sort().reverse()) {
      const mail = JSON.parse(readFileSync(join(mailDir!, f), 'utf8')) as { to: string; template: string; text: string }
      const m = new RegExp(`${path}#([A-Za-z0-9_-]+)`).exec(mail.text)
      if (mail.to === to && mail.template === template && m) return m[1]!
    }
    await new Promise((r) => setTimeout(r, 200))
  }
  throw new Error(`no ${template} email to ${to}`)
}

test('a professor resets a forgotten password; other sessions end', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const org = await ensureOrg(page, 'e2e-invite-a', 'E2E Invite A')
  const email = `reset-${Date.now()}@e2e.test`
  expect((await page.request.post(`/app/admin/orgs/${org}/invites`, { data: { email } })).status()).toBe(201)

  // The professor accepts and is signed in (this browser stays signed in).
  const first = await (await browser.newContext()).newPage()
  await first.goto(`/invite#${await linkTo(email, 'invite', '/invite')}`)
  await first.getByTestId('invite-name').fill('Reset Prof')
  await first.getByTestId('invite-password').fill('first-password-1')
  await first.getByTestId('invite-confirm').fill('first-password-1')
  await first.getByTestId('invite-submit').click()
  await expect(first.getByTestId('classes-empty')).toBeVisible()

  // On another device: forgot, then reset from the emailed link.
  const other = await (await browser.newContext()).newPage()
  await other.goto('/login')
  await other.getByTestId('login-forgot').click()
  await other.getByTestId('forgot-email').fill(email)
  await other.getByTestId('forgot-submit').click()
  await expect(other.getByTestId('forgot-sent')).toBeVisible()
  await other.goto(`/reset#${await linkTo(email, 'password_reset', '/reset')}`)
  await other.getByTestId('reset-password').fill('second-password-2')
  await other.getByTestId('reset-confirm').fill('second-password-2')
  await other.getByTestId('reset-submit').click()
  await expect(other.getByTestId('login-reset-done')).toBeVisible()
  await other.getByTestId('login-email').fill(email)
  await other.getByTestId('login-password').fill('second-password-2')
  await other.getByTestId('login-submit').click()
  await expect(other.getByTestId('classes-empty')).toBeVisible()

  // The first browser's session ended with the reset.
  await first.reload()
  await expect(first.getByTestId('login-form')).toBeVisible()
})
