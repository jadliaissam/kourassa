import { expect, test, type Page } from '@playwright/test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { ensureOrg, requireAdminEnv, signIn } from './helpers'

// The invite link travels by email, so this journey needs a mail catcher: the
// API with MAILER=dir and E2E_MAIL_DIR pointing at its MAILER_DIR (local runs,
// docs/specs/invites.md). Against production (real SMTP) it is skipped.
const mailDir = process.env.E2E_MAIL_DIR

test.beforeAll(requireAdminEnv)

const seen = new Set<string>()

/** The token of a new invite email to `to` (one not read before), waiting for the worker to send it. */
async function inviteToken(to: string): Promise<string> {
  for (let i = 0; i < 50; i++) {
    for (const f of readdirSync(mailDir!).filter((f) => f.endsWith('.json') && !f.startsWith('.') && !seen.has(f)).sort()) {
      const mail = JSON.parse(readFileSync(join(mailDir!, f), 'utf8')) as { to: string; template: string; text: string }
      const m = /\/invite#([A-Za-z0-9_-]+)/.exec(mail.text)
      if (mail.to === to && mail.template === 'invite' && m) {
        seen.add(f)
        return m[1]!
      }
    }
    await new Promise((r) => setTimeout(r, 200))
  }
  throw new Error(`no new invite email to ${to}`)
}

async function invite(admin: Page, orgId: string, email: string) {
  const res = await admin.request.post(`/app/admin/orgs/${orgId}/invites`, { data: { email, locale: 'fr' } })
  expect(res.status()).toBe(201)
  return inviteToken(email)
}

test('a professor accepts an invite, joins a second org and switches between them', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgA = await ensureOrg(page, 'e2e-invite-a', 'E2E Invite A')
  const orgB = await ensureOrg(page, 'e2e-invite-b', 'E2E Invite B')
  const email = `prof-${Date.now()}@e2e.test`

  // A new professor, in a separate browser (no admin session).
  const prof = await (await browser.newContext()).newPage()
  const firstToken = await invite(page, orgA, email)
  await prof.goto(`/invite#${firstToken}`)
  await expect(prof.getByTestId('invite-intro')).toContainText('E2E Invite A')
  await prof.getByTestId('invite-name').fill('E2E Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-empty')).toBeVisible()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgA}$`))
  await expect(prof.getByTestId('prof-shell-sidebar-org')).toHaveCount(0)

  // A second org: the existing professor joins without a password and sees the switcher.
  await prof.goto(`/invite#${await invite(page, orgB, email)}`)
  await expect(prof.getByTestId('invite-existing')).toBeVisible()
  await prof.getByTestId('invite-submit').click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgB}$`))
  const switcher = prof.getByTestId('prof-shell-sidebar-org')
  await expect(switcher).toBeVisible()
  await switcher.selectOption(orgA)
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgA}$`))
  await expect(prof.getByTestId('classes-header-description')).toHaveText('E2E Invite A')

  // The first link, once used, no longer works.
  await prof.goto(`/invite#${firstToken}`)
  await expect(prof.getByTestId('invite-error')).toContainText('déjà été acceptée')
})
