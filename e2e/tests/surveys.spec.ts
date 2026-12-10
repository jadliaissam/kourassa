import { expect, test, type APIResponse, type Page } from '@playwright/test'
import { inflateRawSync } from 'node:zlib'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, openClassTab, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Surveys (SV-T08; docs/specs/surveys.md): the professor builds a survey in
// the builder, students answer it (a validation error, then success), public
// respondents answer a link with no account (a paused, regenerated or full
// link refuses), results with the anonymity floor, exports in CSV, XLSX and
// JSON checked in the file, and the isolation and anonymity checks.

/** The first sheet's rows of an XLSX file: a minimal zip reader, inline strings and numbers. */
function xlsxRows(buf: Buffer): (string | number)[][] {
  let eocd = buf.length - 22
  while (eocd >= 0 && buf.readUInt32LE(eocd) !== 0x06054b50) eocd--
  const count = buf.readUInt16LE(eocd + 10)
  let p = buf.readUInt32LE(eocd + 16)
  const files = new Map<string, Buffer>()
  for (let i = 0; i < count; i++) {
    const method = buf.readUInt16LE(p + 10)
    const size = buf.readUInt32LE(p + 20)
    const nameLen = buf.readUInt16LE(p + 28)
    const extra = buf.readUInt16LE(p + 30)
    const comment = buf.readUInt16LE(p + 32)
    const local = buf.readUInt32LE(p + 42)
    const name = buf.subarray(p + 46, p + 46 + nameLen).toString()
    const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28)
    const data = buf.subarray(start, start + size)
    files.set(name, method === 8 ? inflateRawSync(data) : data)
    p += 46 + nameLen + extra + comment
  }
  const xml = files.get('xl/worksheets/sheet1.xml')!.toString()
  const unesc = (s: string) => s.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, '&')
  return [...xml.matchAll(/<row[^>]*>(.*?)<\/row>/gs)].map((r) =>
    [...r[1]!.matchAll(/<c([^>]*?)(?:\/>|>(.*?)<\/c>)/gs)].map((c) => {
      const t = /<t[^>]*>(.*?)<\/t>/s.exec(c[2] ?? '')
      if (t) return unesc(t[1]!)
      const v = /<v>(.*?)<\/v>/s.exec(c[2] ?? '')
      return v ? Number(v[1]) : ''
    }),
  )
}

const json = async <T>(res: APIResponse, status: number): Promise<T> => {
  expect(res.status(), await res.text()).toBe(status)
  return (await res.json()) as T
}

test('surveys: build, answer, public link, results, exports, isolation', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(150_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-surveys', 'E2E Enquêtes')
  await ensureSemester(page, orgId)
  expect((await page.request.put(`/app/admin/orgs/${orgId}/public-surveys`, { data: { enabled: true } })).status()).toBe(200)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `sv-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Enquêtes')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = (await json<{ course: { id: string } }>(await prof.request.post('/app/courses', { data: { title: 'Sociologie', language: 'fr' } }), 201)).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (await json<{ class: { id: string; join_code: string } }>(
    await prof.request.post('/app/classes', { data: { title: 'L3 Sociologie', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } }),
    201,
  )).class
  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `sv-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `sv-y-${stamp}@e2e.test`)
  const root = `/app/classes/${cls.id}/surveys`

  // The professor creates a survey in the screen and adds two questions in the builder.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=surveys`)
  await prof.getByTestId('surveys-new').or(prof.getByTestId('surveys-empty-new')).first().click()
  await prof.getByTestId('surveys-form-name').fill('Avis sur le cours')
  await prof.getByTestId('surveys-form-submit').click()
  await expect(prof.getByTestId('survey-title')).toHaveText('Avis sur le cours')
  const label = prof.getByTestId(/^survey-q-u\d+-label$/)
  await prof.getByTestId('survey-palette-short_text').click()
  await label.fill('Commentaire')
  await prof.getByTestId(/^survey-q-u\d+-required$/).check()
  await prof.getByTestId('survey-palette-number').click()
  await label.fill('Note')
  await prof.getByTestId('survey-builder-save').click()
  await expect(prof.getByTestId('survey-builder-dirty')).toHaveCount(0)
  const list = await json<{ surveys: { id: string }[] }>(await prof.request.get(root), 200)
  expect(list.surveys).toHaveLength(1)
  const sid = list.surveys[0]!.id

  // The rest of the form through the API: bounds on the note, a choice and an optional remark.
  const form = (await json<{ survey: { form: { pages: { questions: Record<string, unknown>[] }[] } } }>(await prof.request.get(`${root}/${sid}`), 200)).survey.form
  const qs = form.pages[0]!.questions
  expect(qs.map((q) => q.key)).toEqual(['commentaire', 'note'])
  expect(qs[0]!.required).toBe(true)
  qs[1]!.required = true
  qs[1]!.settings = { integer: true, min: 1, max: 5 }
  qs.push(
    { id: null, key: 'couleur', type: 'single_choice', label: 'Couleur', required: false, settings: {}, options: [{ id: null, value: 'red', label: 'Rouge' }, { id: null, value: 'green', label: 'Vert' }, { id: null, value: 'blue', label: 'Bleu' }], rows: [] },
    { id: null, key: 'remarque', type: 'short_text', label: 'Remarque', required: false, settings: {} },
  )
  await json(await prof.request.put(`${root}/${sid}/form`, { data: form }), 200)
  await json(await prof.request.post(`${root}/${sid}/open`), 200)

  // Students: the screen refuses an empty answer; the API refuses a note out of range; then success.
  const mine = `/app/me/classes/${cls.id}/surveys/${sid}`
  await amina.getByTestId('join-home').click()
  await amina.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(amina, 'surveys')
  await amina.getByTestId(`student-survey-${sid}-open`).click()
  await amina.getByTestId('student-survey-form-submit').click()
  await expect(amina.getByTestId('student-survey-form-errors')).toBeVisible()
  const bad = await json<{ error: { fields: { key: string; code: string }[] } }>(
    await amina.request.post(`${mine}/responses`, { data: { answers: { commentaire: 'Trop', note: 9 } } }),
    400,
  )
  expect(bad.error.fields).toEqual(expect.arrayContaining([expect.objectContaining({ key: 'note', code: 'too_large' })]))
  await amina.getByTestId('student-survey-form-q-commentaire-input').fill('Cours très bien')
  await amina.getByTestId('student-survey-form-q-note-input').fill('4')
  await amina.getByTestId('student-survey-form-q-couleur-option-red').check()
  await amina.getByTestId('student-survey-form-submit').click()
  await expect(amina.getByTestId('student-survey-thanks')).toBeVisible()
  await json(await youssef.request.post(`${mine}/responses`, { data: { answers: { commentaire: 'Cours bien', note: 5, couleur: 'blue' } } }), 201)

  // A second survey: anonymous, open to a public link (no proof of work, two answers at most).
  const sv2 = (await json<{ survey: { id: string } }>(await prof.request.post(root, { data: { title: 'Sondage anonyme', anonymous: true } }), 201)).survey.id
  await json(await prof.request.put(`${root}/${sv2}/form`, { data: { pages: [{ title: '', questions: [{ id: null, key: 'avis', type: 'short_text', label: 'Avis', required: true, settings: {} }] }] } }), 200)
  await json(await prof.request.put(`${root}/${sv2}/access`, { data: { access: 'both', public_cap: 2, proof_of_work: false } }), 200)
  await json(await prof.request.post(`${root}/${sv2}/open`), 200)
  const pathOf = async (res: APIResponse) => (await json<{ survey: { public_link: { path: string } } }>(res, 200)).survey.public_link.path
  const link1 = await pathOf(await prof.request.get(`${root}/${sv2}`))
  expect(link1).toMatch(/^\/s\/[\w-]{32,64}$/)

  const gone = async (path: string) => {
    const ctx = await browser.newContext()
    const p = await ctx.newPage()
    await p.goto(path)
    await expect(p.getByTestId('public-survey-gone')).toBeVisible()
    await ctx.close()
  }
  const answerPublic = async (path: string, text: string) => {
    const ctx = await browser.newContext()
    const p = await ctx.newPage()
    await p.goto(path)
    await p.getByTestId('public-survey-form-q-avis-input').fill(text)
    await p.getByTestId('public-survey-form-submit').click()
    await expect(p.getByTestId('public-survey-thanks')).toBeVisible()
    // No account: the page never signed anyone in.
    expect((await p.request.get('/app/me')).status()).toBe(401)
    await ctx.close()
  }
  await answerPublic(link1, 'Très clair')
  // A paused link refuses, a resumed one answers again.
  await json(await prof.request.put(`${root}/${sv2}/public-link`, { data: { paused: true } }), 200)
  await gone(link1)
  await json(await prof.request.put(`${root}/${sv2}/public-link`, { data: { paused: false } }), 200)
  // A regenerated link: the old one stops at once.
  const link2 = await pathOf(await prof.request.post(`${root}/${sv2}/public-link/token`))
  expect(link2).not.toBe(link1)
  await gone(link1)
  await answerPublic(link2, 'Un peu long')
  // Full (the cap of two): the link refuses a third respondent.
  await gone(link2)
  // A signed-in student answers the anonymous survey too.
  await json(await amina.request.post(`/app/me/classes/${cls.id}/surveys/${sv2}/responses`, { data: { answers: { avis: 'Bien' } } }), 201)

  // Results of the identified survey: the summaries and the answers.
  const res = (await json<{ results: { counts: { responses: number; withheld: number }; questions: { key: string; options?: { value: string; count: number }[] }[] } }>(await prof.request.get(`${root}/${sid}/results`), 200)).results
  expect(res.counts.responses).toBe(2)
  expect(res.questions.find((q) => q.key === 'couleur')!.options!.filter((o) => o.count === 1).map((o) => o.value).sort()).toEqual(['blue', 'red'])
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=surveys`)
  await prof.getByTestId(`surveys-s-${sid}-open`).click()
  await prof.getByTestId('survey-results').click()
  await expect(prof.getByTestId('results-count-responses')).toContainText('2')

  // The anonymous survey: below the floor its answers are withheld (the notice shows, no response, no identity).
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=surveys`)
  await prof.getByTestId(`surveys-s-${sv2}-open`).click()
  await prof.getByTestId('survey-results').click()
  await expect(prof.getByTestId('results-withheld')).toBeVisible()
  const anon = await json<{ results: { counts: { responses: number; withheld: number } } }>(await prof.request.get(`${root}/${sv2}/results`), 200)
  expect(anon.results.counts.responses).toBe(0)
  expect(anon.results.counts.withheld).toBeGreaterThan(0)
  const anonResponses = await json<{ responses: { member: unknown; answers: unknown }[] }>(await prof.request.get(`${root}/${sv2}/responses`), 200)
  expect(anonResponses.responses).toHaveLength(0)
  const respondents = await prof.request.get(`${root}/${sv2}/respondents`)
  const rbody = await respondents.text()
  expect(rbody).not.toContain('Bien')
  expect(rbody).not.toContain('Très clair')
  const anonExport = await prof.request.post(`${root}/${sv2}/export`, { data: { config: { columns: [{ source: '_student_name' }], format: { type: 'csv' } } } })
  expect(anonExport.status()).toBe(400)
  expect(await anonExport.text()).toContain('identity_on_anonymous')
  const anonCsv = await prof.request.post(`${root}/${sv2}/export`, { data: {} })
  expect(anonCsv.status()).toBe(200)
  const anonText = await anonCsv.text()
  for (const secret of ['Très clair', 'Un peu long', 'Bien', 'Amina', 'Benali', `sv-a-${stamp}`]) expect(anonText).not.toContain(secret)

  // Exports of the identified survey: a renamed column, a missing-data rule, a string replacement and a one-hot column.
  const config = (type: string) => ({
    config: {
      columns: [
        { source: 'commentaire', pipeline: [{ op: 'replace', rules: [{ from: 'bien', to: 'good' }] }] },
        { source: 'note', name: 'note_sur_5' },
        { source: 'couleur', onehot: { prefix: 'couleur' } },
        { source: 'remarque', missing: { action: 'placeholder', value: 'N/A' } },
      ],
      format: { type },
    },
  })
  const csvRes = await prof.request.post(`${root}/${sid}/export`, { data: config('csv') })
  expect(csvRes.status()).toBe(200)
  expect(csvRes.headers()['content-type']).toContain('text/csv')
  const csv = (await csvRes.text()).replace(/^﻿/, '').trim().split(/\r?\n/)
  expect(csv[0]).toBe('commentaire,note_sur_5,couleur_red,couleur_green,couleur_blue,remarque')
  expect(csv.slice(1).sort()).toEqual(['Cours très good,4,1,0,0,N/A', 'Cours good,5,0,0,1,N/A'].sort())

  const xlsxRes = await prof.request.post(`${root}/${sid}/export`, { data: config('xlsx') })
  expect(xlsxRes.status()).toBe(200)
  expect(xlsxRes.headers()['content-type']).toContain('spreadsheetml')
  const rows = xlsxRows(await xlsxRes.body())
  expect(rows[0]).toEqual(['commentaire', 'note_sur_5', 'couleur_red', 'couleur_green', 'couleur_blue', 'remarque'])
  expect(rows.slice(1).map((r) => r.join('|')).sort()).toEqual(['Cours très good|4|1|0|0|N/A', 'Cours good|5|0|0|1|N/A'].sort())

  const jsonRes = await prof.request.post(`${root}/${sid}/export`, { data: config('json') })
  expect(jsonRes.status()).toBe(200)
  const records = (await jsonRes.json()) as Record<string, unknown>[]
  expect(records).toHaveLength(2)
  expect(Object.keys(records[0]!)).toEqual(['commentaire', 'note_sur_5', 'couleur_red', 'couleur_green', 'couleur_blue', 'remarque'])
  const amina1 = records.find((r) => r.couleur_red === 1)!
  expect(amina1).toMatchObject({ commentaire: 'Cours très good', note_sur_5: 4, couleur_green: 0, couleur_blue: 0, remarque: 'N/A' })

  // Isolation: a student reads no result, no export, no other answer; the identified survey shows only their own.
  const other = `/app/classes/${cls.id}/surveys/${sid}`
  expect((await youssef.request.get(`${other}/results`)).status()).toBe(403)
  expect((await youssef.request.get(`${other}/responses`)).status()).toBe(403)
  expect((await youssef.request.post(`${other}/export`, { data: {} })).status()).toBe(403)
  expect((await youssef.request.get(`${other}/respondents`)).status()).toBe(403)
  const own = await json<{ survey: { responses: { answers: { commentaire: string } }[] } }>(await youssef.request.get(mine), 200)
  expect(own.survey.responses).toHaveLength(1)
  expect(JSON.stringify(own)).not.toContain('Cours très bien')
  const anonMine = await youssef.request.get(`/app/me/classes/${cls.id}/surveys/${sv2}`)
  expect(anonMine.status()).toBe(200)
  expect(await anonMine.text()).not.toContain('Bien')
  // A full link answers 404 on the public API as well.
  const pub = await (await prof.request.get(`/public/surveys/${link2.slice(3)}`)).status()
  expect(pub).toBe(404)
})
