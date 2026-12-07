import { crc32, deflateSync } from 'node:zlib'
import { expect, test, type Locator, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

/** A one-colour RGB PNG of the given size. */
function png(width: number, height: number): Buffer {
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type, 'latin1'), data])
    const out = Buffer.alloc(body.length + 8)
    out.writeUInt32BE(data.length, 0)
    body.copy(out, 4)
    out.writeUInt32BE(crc32(body) >>> 0, body.length + 4)
    return out
  }
  const head = Buffer.alloc(13)
  head.writeUInt32BE(width, 0)
  head.writeUInt32BE(height, 4)
  head[8] = 8 // bit depth
  head[9] = 2 // RGB
  const rows = Buffer.alloc((width * 3 + 1) * height, 120)
  for (let y = 0; y < height; y++) rows[y * (width * 3 + 1)] = 0 // no filter
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', deflateSync(rows)), chunk('IEND', Buffer.alloc(0))])
}

/** Picks a file in a settings card; skips where the deployment has no file storage. */
async function upload(page: Page, card: string, path: string, width: number, height: number) {
  const signed = page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === path)
  await page.getByTestId(`${card}-input`).setInputFiles({ name: 'e2e.png', mimeType: 'image/png', buffer: png(width, height) })
  const res = await signed
  test.skip(res.status() === 503, 'file storage is not configured on this deployment (gate G6)')
  expect(res.status()).toBe(201)
  await expect(page.getByTestId(`${card}-remove`)).toBeVisible()
}

/** Really loaded from the bucket (CSP img-src, the presigned GET). */
const loaded = (img: Locator) => expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0)).toBe(true)

const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)

// Logos and banners (MD-T03; docs/specs/files.md): a class banner and a course
// logo show on the join page and the student's home, then go.
test('a class banner and a course logo show to students, then are removed', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-media', 'E2E Media')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `media-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Media')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Médias', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Médias', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class

  await prof.goto(`/workspace/${orgId}/courses/${course.id}`)
  await upload(prof, 'course-logo', `/app/courses/${course.id}/media/logo/upload`, 128, 128)
  await loaded(prof.getByTestId('course-header-logo'))
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await upload(prof, 'class-banner', `/app/classes/${cls.id}/media/banner/upload`, 900, 300)

  // The public join page has the class banner.
  const visitor = await (await browser.newContext({ viewport: { width: 360, height: 740 } })).newPage()
  await visitor.goto(`/join?code=${cls.join_code}`)
  await loaded(visitor.getByTestId('join-class-banner'))
  expect(await fits(visitor)).toBe(true)

  // The student's home: the class banner and the course's logo (the fallback).
  const student = await joinAs(browser, cls.join_code, 'Amina Benali', `media-s-${Date.now()}@e2e.test`)
  await student.setViewportSize({ width: 360, height: 740 })
  await student.goto('/home')
  await loaded(student.getByTestId(`home-class-banner-${cls.id}`))
  await loaded(student.getByTestId(`home-class-logo-${cls.id}`))
  expect(await fits(student)).toBe(true)

  await prof.getByTestId('class-banner-remove').click()
  await expect(prof.getByTestId('class-banner-placeholder')).toBeVisible()
  await prof.goto(`/workspace/${orgId}/courses/${course.id}`)
  await prof.getByTestId('course-logo-remove').click()
  await expect(prof.getByTestId('course-logo-placeholder')).toBeVisible()
  await expect(prof.getByTestId('course-header-logo')).toHaveCount(0)

  await student.reload()
  await expect(student.getByTestId(`home-class-title-${cls.id}`)).toBeVisible()
  await expect(student.getByTestId(`home-class-banner-${cls.id}`)).toHaveCount(0)
  await expect(student.getByTestId(`home-class-logo-${cls.id}`)).toHaveCount(0)
  await visitor.reload()
  await expect(visitor.getByTestId('join-class-title')).toBeVisible()
  await expect(visitor.getByTestId('join-class-banner')).toHaveCount(0)
})
