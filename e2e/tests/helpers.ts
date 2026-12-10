import { expect, type Browser, type Page } from '@playwright/test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

// The seeded platform admin (CapRover SEED_ADMIN_*), given to CI as secrets.
export const adminEmail = process.env.E2E_ADMIN_EMAIL
export const adminPassword = process.env.E2E_ADMIN_PASSWORD

export function requireAdminEnv() {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
  if (!adminEmail || !adminPassword) throw new Error('set E2E_ADMIN_EMAIL and E2E_ADMIN_PASSWORD to the seeded admin')
}

// The admin's session cookies, kept for the worker after the first sign-in:
// every spec signs the admin in, and a full run signed in often enough to hit
// the login rate limit ("Trop de tentatives") on its last specs.
let adminCookies: Awaited<ReturnType<ReturnType<Page['context']>['cookies']>> | null = null

export async function signIn(page: Page, returnTo: string) {
  if (adminCookies) {
    await page.context().addCookies(adminCookies)
    // Still signed in: done. A spec that ended the session (sign-out, revocation) sends us to the form.
    if ((await page.request.get('/app/me')).ok()) {
      await page.goto(returnTo)
      return
    }
    adminCookies = null
    await page.context().clearCookies()
  }
  await page.goto(`/login?returnTo=${encodeURIComponent(returnTo)}`)
  await page.getByTestId('login-email').fill(adminEmail!)
  await page.getByTestId('login-password').fill(adminPassword!)
  await page.getByTestId('login-submit').click()
  await page.waitForURL((u) => !u.pathname.startsWith('/login'))
  adminCookies = await page.context().cookies()
}

/** The org's id, found through the API across every page of the list (null if absent). */
export async function findOrgId(page: Page, slug: string): Promise<string | null> {
  let cursor = ''
  for (let i = 0; i < 100; i++) {
    const res = await page.request.get(`/app/admin/orgs?status=all${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`)
    expect(res.ok()).toBeTruthy()
    const body = (await res.json()) as { orgs: { id: string; slug: string }[]; next: string }
    const found = body.orgs.find((o) => o.slug === slug)
    if (found) return found.id
    if (!body.next) return null
    cursor = body.next
  }
  throw new Error('orgs list does not end')
}

/** The id of the fixed test org `slug`, created through the API when missing. */
export async function ensureOrg(page: Page, slug: string, name: string): Promise<string> {
  const id = await findOrgId(page, slug)
  if (id) return id
  const res = await page.request.post('/app/admin/orgs', { data: { name, slug } })
  // Two runs at once (a deploy during the nightly run) may both create it.
  if (res.status() === 409) {
    const again = await findOrgId(page, slug)
    if (again) return again
  }
  expect(res.status()).toBe(201)
  return ((await res.json()) as { org: { id: string } }).org.id
}

/** A stamp fit for a person's name: digits become the letters a to j (names refuse digits). */
export const nameStamp = (stamp: string | number) => String(stamp).replace(/\d/g, (d) => 'abcdefghij'[Number(d)]!)

// The invite link travels by email, so journeys that create a professor need a
// mail catcher: the API with MAILER=dir and E2E_MAIL_DIR pointing at its
// MAILER_DIR (local runs, docs/specs/invites.md). Against production (real
// SMTP) they are skipped.
export const mailDir = process.env.E2E_MAIL_DIR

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

/** The data of a new email with `template` to `to` whose text contains `marker`, waiting for the worker. */
export async function findMail(to: string, template: string, marker: string): Promise<{ subject: string; text: string }> {
  for (let i = 0; i < 50; i++) {
    for (const f of readdirSync(mailDir!).filter((f) => f.endsWith('.json') && !f.startsWith('.') && !seen.has(f)).sort()) {
      const mail = JSON.parse(readFileSync(join(mailDir!, f), 'utf8')) as { to: string; template: string; subject: string; text: string }
      if (mail.to === to && mail.template === template && mail.text.includes(marker)) {
        seen.add(f)
        return mail
      }
    }
    await new Promise((r) => setTimeout(r, 200))
  }
  throw new Error(`no new ${template} email to ${to}`)
}

/** Invites `email` to the org as the signed-in admin; resolves to the token from the email. */
export async function invite(admin: Page, orgId: string, email: string) {
  const res = await admin.request.post(`/app/admin/orgs/${orgId}/invites`, { data: { email, locale: 'fr' } })
  expect(res.status()).toBe(201)
  return inviteToken(email)
}

/** A year with a semester in the org, created as the signed-in admin when missing. */
export async function ensureSemester(admin: Page, orgId: string) {
  const base = `/app/admin/orgs/${orgId}/years`
  const firstYear = async () => ((await (await admin.request.get(base)).json()) as { years: { id: string; semesters: unknown[] }[] }).years[0]
  let year = await firstYear()
  if (!year) {
    const res = await admin.request.post(base, { data: { label: '2025-2026', starts_on: '2025-09-01', ends_on: '2026-08-31' } })
    // Two workers on a fresh database may both create it (as in ensureOrg).
    if (res.status() === 409) year = await firstYear()
    else {
      expect(res.status()).toBe(201)
      year = ((await res.json()) as { year: { id: string; semesters: unknown[] } }).year
    }
    expect(year).toBeTruthy()
  }
  if (year!.semesters.length === 0) {
    const res = await admin.request.post(`${base}/${year!.id}/semesters`, { data: { label: 'S1', starts_on: '2025-09-01', ends_on: '2026-01-31' } })
    if (res.status() !== 409) expect(res.status()).toBe(201)
  }
}

/** A student signs up from the class's join link on a phone-sized page (the mail catcher gives the code) and joins. */
export async function joinAs(browser: Browser, code: string, name: string, email: string): Promise<Page> {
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

/**
 * Opens a tab of the student's class page: the tabs from 768px; on a phone the
 * section bar, or its "Plus" sheet. Waits for a tab that appears live.
 */
export async function openClassTab(page: Page, tab: 'overview' | 'discussion' | 'course' | 'quizzes' | 'assignments' | 'labs' | 'presentations' | 'surveys' | 'attendance' | 'grades') {
  const direct = page.getByTestId(`student-class-tabs-tab-${tab}`).or(page.getByTestId(`student-class-section-nav-item-${tab}`))
  const more = page.getByTestId('student-class-section-nav-item-more')
  await expect(direct.or(more).first()).toBeVisible()
  if (await direct.isVisible()) {
    await direct.click()
    return
  }
  await more.click()
  await page.getByTestId(`student-class-sections-tile-${tab}`).click()
}
