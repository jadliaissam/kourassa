import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn, unzip } from './helpers'

test.beforeAll(requireAdminEnv)

// M13's journey (M13-T06b, the demo checklist in docs/releases/v2.1.md). A
// supervisor, a co-supervisor and a PhD student on a phone:
// 1. The supervisor creates a PhD record for the student and links the
//    co-supervisor; all three exchange comments, and the co-supervisor cannot
//    change the record.
// 2. The supervisor adds two thesis stages and marks the first done; the
//    student sees it, with a bell notification.
// 3. The student submits a yearly report with a PDF; the supervisor reviews
//    it; the student sees the review and its notification.
// 4. The student adds a conference paper; the supervisor marks it accepted,
//    then the student marks it published.
// 5. The timeline holds all of it, newest first, on both sides.
// 6. The student's data export holds the record, stages, report, publication
//    and her own comment only. Purge and merge are covered by the backend tests.
// Needs the mail catcher: skipped before any sign-in against production.

async function newProfessor(admin: Page, browser: Browser, orgId: string, email: string, name: string): Promise<Page> {
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(admin, orgId, email)}`)
  await prof.getByTestId('invite-name').fill(name)
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  return prof
}

const getJson = async <T>(page: Page, url: string): Promise<T> => {
  const res = await page.request.get(url)
  expect(res.status()).toBe(200)
  return (await res.json()) as T
}

/** The testids of the timeline's events, in page order. */
const eventIds = (page: Page, prefix: string) =>
  page.getByTestId(new RegExp(`^${prefix}-event-`)).evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')))

test('M13 journey: PhD record, comments, stages, yearly report, publication, timeline, data rights', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(240_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m13', 'E2E M13')
  await ensureSemester(page, orgId)
  const years = await getJson<{ years: { semesters: { id: string }[] }[] }>(page, `/app/admin/orgs/${orgId}/years`)
  const semester = years.years[0]!.semesters[0]!.id

  // The org is kept between runs: unique names, so the searches find one person.
  const t = Date.now()
  const supName = `Directrice M13 ${t}`
  const coName = `Encadrant M13 ${t}`
  const studentName = `Amina Doctorante ${t}`
  const prof = await newProfessor(page, browser, orgId, `m13-sup-${t}@e2e.test`, supName)
  const co = await newProfessor(page, browser, orgId, `m13-co-${t}@e2e.test`, coName)

  // A student account exists in the org once she joins a class.
  const courseRes = await prof.request.post('/app/courses', { data: { title: 'Doctorat M13', language: 'fr' } })
  expect(courseRes.status()).toBe(201)
  const course = ((await courseRes.json()) as { course: { id: string } }).course
  const clsRes = await prof.request.post('/app/classes', {
    data: { title: 'Séminaire doctoral M13', course_id: course.id, semester_id: semester, join_auto_approve: true },
  })
  expect(clsRes.status()).toBe(201)
  const cls = ((await clsRes.json()) as { class: { join_code: string } }).class
  const student = await joinAs(browser, cls.join_code, studentName, `m13-s-${t}@e2e.test`)

  const students = await getJson<{ students: { id: string }[] }>(prof, `/app/phd/students?q=${encodeURIComponent(studentName)}`)
  const studentId = students.students[0]!.id
  const professors = await getJson<{ professors: { id: string }[] }>(prof, `/app/phd/professors?q=${encodeURIComponent(coName)}`)
  const coId = professors.professors[0]!.id

  // 1. The record, the co-supervisor and the comments.
  const thesis = 'Détection d’anomalies dans les réseaux M13'
  await prof.goto(`/workspace/${orgId}/phd`)
  await prof.getByTestId('phd-new').click()
  await prof.getByTestId('phd-create-student-search').fill(studentName)
  await prof.getByTestId(`phd-create-student-pick-${studentId}`).click()
  await prof.getByTestId('phd-create-title').fill(thesis)
  await prof.getByTestId('phd-create-laboratory').fill('LIM')
  await prof.getByTestId('phd-create-specialty').fill('Informatique')
  await prof.getByTestId('phd-create-submit').click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/phd/[0-9a-f-]{36}$`))
  const phdId = new URL(prof.url()).pathname.split('/').pop()!
  await expect(prof.getByTestId('phd-student-name')).toHaveText(studentName)

  await prof.getByTestId('phd-cosupervisor-search').fill(coName)
  await prof.getByTestId(`phd-cosupervisor-link-${coId}`).click()
  await expect(prof.getByTestId(`phd-cosupervisor-name-${coId}`)).toHaveText(coName)

  const fromSupervisor = 'Bienvenue, commencez par la revue de littérature.'
  const fromCo = 'Je relirai le premier chapitre.'
  const fromStudent = 'Merci, je prépare le plan.'
  await prof.getByTestId('phd-comments-input').fill(fromSupervisor)
  await prof.getByTestId('phd-comments-submit').click()
  await expect(prof.getByTestId('phd-comments-list')).toContainText(fromSupervisor)

  await co.goto(`/workspace/${orgId}/phd/${phdId}`)
  await expect(co.getByTestId('phd-cosupervisor-banner')).toBeVisible()
  await expect(co.getByTestId('phd-comments-list')).toContainText(fromSupervisor)
  await expect(co.getByTestId('phd-stages-empty')).toBeVisible()
  await expect(co.getByTestId('phd-stage-add-toggle')).toHaveCount(0)
  await expect(co.getByTestId('phd-save')).toBeDisabled()
  expect((await co.request.patch(`/app/phd/${phdId}`, { data: { title: 'Interdit' } })).status()).toBe(403)
  await co.getByTestId('phd-comments-input').fill(fromCo)
  await co.getByTestId('phd-comments-submit').click()
  await expect(co.getByTestId('phd-comments-list')).toContainText(fromCo)

  await student.goto('/home/phd')
  await student.getByTestId(`student-phd-link-${phdId}`).click()
  await expect(student.getByTestId('student-phd-supervisor-value')).toHaveText(supName)
  await expect(student.getByTestId(`student-phd-cosupervisor-badge-${coId}`)).toHaveText(coName)
  await expect(student.getByTestId('student-phd-comments-list')).toContainText(fromSupervisor)
  await expect(student.getByTestId('student-phd-comments-list')).toContainText(fromCo)
  await student.getByTestId('student-phd-comments-input').fill(fromStudent)
  await student.getByTestId('student-phd-comments-submit').click()
  await expect(student.getByTestId('student-phd-comments-list')).toContainText(fromStudent)

  // Comment lists are not pushed live: the others reload.
  await co.reload()
  await expect(co.getByTestId('phd-comments-list')).toContainText(fromStudent)
  await prof.reload()
  await expect(prof.getByTestId('phd-comments-list')).toContainText(fromStudent)
  await expect(prof.getByTestId('phd-comments-list')).toContainText(fromCo)

  // 2. Two stages; the first one done.
  const stage1 = 'Revue de littérature'
  const stage2 = 'Prototype expérimental'
  for (const [i, title] of [stage1, stage2].entries()) {
    await prof.getByTestId('phd-stage-add-toggle').click()
    await prof.getByTestId('phd-stage-create-title').fill(title)
    await prof.getByTestId('phd-stage-create-due').fill(`${2028 + i}-06-30`)
    await prof.getByTestId('phd-stage-create-submit').click()
    // The form closes once the stage is saved and the list read again.
    await expect(prof.getByTestId('phd-stage-create-form')).toHaveCount(0)
    await expect(prof.getByTestId('phd-stages-list')).toContainText(title)
  }
  const stages = await getJson<{ stages: { id: string; title: string }[] }>(prof, `/app/phd/${phdId}/stages`)
  expect(stages.stages.map((s) => s.title)).toEqual([stage1, stage2])
  const stageId = stages.stages[0]!.id
  await prof.getByTestId(`phd-stage-edit-${stageId}`).click()
  await prof.getByTestId(`phd-stage-edit-status-${stageId}`).selectOption('done')
  await prof.getByTestId(`phd-stage-edit-save-${stageId}`).click()
  await expect(prof.getByTestId(`phd-stage-status-${stageId}`)).toHaveText('Terminée')

  await student.reload()
  await expect(student.getByTestId(`student-phd-stage-status-${stageId}`)).toHaveText('Terminée')
  await expect(student.getByTestId(`student-phd-stage-title-${stages.stages[1]!.id}`)).toHaveText(stage2)
  const bell = 'student-phd-detail-shell-topbar-bell'
  await student.getByTestId(bell).click()
  // The names in the sentence are wrapped in bidi isolates (U+2068, U+2069).
  await expect(student.getByTestId(`${bell}-list`)).toContainText(/Étape «\s*⁨?Revue de littérature⁩?\s*» terminée/)

  // 3. The yearly report with a PDF, then its review.
  await student.reload()
  await student.getByTestId('student-phd-report-new').click()
  await student.getByTestId('student-phd-report-create-year').fill('2025-2026')
  await student.getByTestId('student-phd-report-create-summary').fill('État de l’art terminé.')
  await student.getByTestId('student-phd-report-create-file-input').setInputFiles({
    name: 'rapport-annuel.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4\n%e2e\n'),
  })
  await expect(student.getByTestId('student-phd-report-create-staged')).toContainText('rapport-annuel.pdf')
  await student.getByTestId('student-phd-report-create-submit').click()
  await expect(student.getByTestId('student-phd-report-create-form')).toHaveCount(0)
  const reports = await getJson<{ reports: { id: string; files: { id: string }[] }[] }>(student, `/app/me/phd/${phdId}/reports`)
  const reportId = reports.reports[0]!.id
  const fileId = reports.reports[0]!.files[0]!.id
  await expect(student.getByTestId(`student-phd-report-state-${reportId}`)).toHaveText('Déposé')

  await prof.reload()
  await expect(prof.getByTestId(`phd-report-summary-${reportId}`)).toHaveText('État de l’art terminé.')
  await expect(prof.getByTestId(`phd-report-file-name-${reportId}-${fileId}`)).toHaveText('rapport-annuel.pdf')
  // The link redirects to a short-lived download from the bucket.
  const download = await prof.request.get(`/app/phd/${phdId}/reports/files/${fileId}/download`, { maxRedirects: 0 })
  expect(download.status()).toBe(302)
  await prof.getByTestId(`phd-report-review-${reportId}-note`).fill('Bon avancement, préciser le calendrier.')
  await prof.getByTestId(`phd-report-review-${reportId}-submit`).click()
  await expect(prof.getByTestId(`phd-report-state-${reportId}`)).toHaveText('Évalué')

  await student.reload()
  await expect(student.getByTestId(`student-phd-report-state-${reportId}`)).toHaveText('Évalué')
  await expect(student.getByTestId(`student-phd-report-note-${reportId}`)).toHaveText('Bon avancement, préciser le calendrier.')
  await expect(student.getByTestId(`student-phd-report-edit-toggle-${reportId}`)).toHaveCount(0)
  await student.getByTestId(bell).click()
  await expect(student.getByTestId(`${bell}-list`)).toContainText(/Rapport annuel ⁨?2025-2026⁩? évalué/)

  // 4. A conference paper: added by the student, accepted, then published.
  const paper = 'Un détecteur léger pour réseaux M13'
  await student.reload()
  await student.getByTestId('student-phd-deliverable-new').click()
  await student.getByTestId('student-phd-deliverable-create-kind').selectOption('conference')
  await student.getByTestId('student-phd-deliverable-create-status').selectOption('submitted')
  await student.getByTestId('student-phd-deliverable-create-title').fill(paper)
  await student.getByTestId('student-phd-deliverable-create-venue').fill('CARI')
  await student.getByTestId('student-phd-deliverable-create-year').fill('2026')
  await student.getByTestId('student-phd-deliverable-create-submit').click()
  await expect(student.getByTestId('student-phd-deliverable-create-form')).toHaveCount(0)
  const deliverables = await getJson<{ deliverables: { id: string }[] }>(student, `/app/me/phd/${phdId}/deliverables`)
  const paperId = deliverables.deliverables[0]!.id
  await expect(student.getByTestId(`student-phd-deliverable-status-${paperId}`)).toHaveText('Soumis')

  await prof.reload()
  await expect(prof.getByTestId(`phd-deliverable-title-${paperId}`)).toHaveText(paper)
  // Each side deletes only its own entries.
  await expect(prof.getByTestId(`phd-deliverable-delete-${paperId}`)).toHaveCount(0)
  await prof.getByTestId(`phd-deliverable-edit-toggle-${paperId}`).click()
  await prof.getByTestId(`phd-deliverable-edit-${paperId}-status`).selectOption('accepted')
  await prof.getByTestId(`phd-deliverable-edit-${paperId}-submit`).click()
  await expect(prof.getByTestId(`phd-deliverable-status-${paperId}`)).toHaveText('Accepté')

  await student.reload()
  await expect(student.getByTestId(`student-phd-deliverable-status-${paperId}`)).toHaveText('Accepté')
  await student.getByTestId(`student-phd-deliverable-edit-toggle-${paperId}`).click()
  await student.getByTestId(`student-phd-deliverable-edit-${paperId}-status`).selectOption('published')
  await student.getByTestId(`student-phd-deliverable-edit-${paperId}-submit`).click()
  await expect(student.getByTestId(`student-phd-deliverable-status-${paperId}`)).toHaveText('Publié')

  // 5. The timeline, newest first.
  const { events } = await getJson<{ events: { type: string; source_id: string; excerpt: string }[] }>(prof, `/app/phd/${phdId}/timeline`)
  expect(events.map((e) => e.type)).toEqual([
    'deliverable_added',
    'report_reviewed',
    'report_submitted',
    'stage_completed',
    'comment_posted',
    'comment_posted',
    'comment_posted',
    'record_created',
  ])
  expect(events.filter((e) => e.type === 'comment_posted').map((e) => e.excerpt)).toEqual([fromStudent, fromCo, fromSupervisor])
  for (const [who, prefix] of [
    [prof, 'phd-timeline'],
    [student, 'student-phd-timeline'],
  ] as const) {
    await who.reload()
    await expect
      .poll(() => eventIds(who, prefix))
      .toEqual(events.map((e) => `${prefix}-event-${e.type}-${e.source_id}`))
  }

  // 6. Data rights: the student's export.
  const exp = await student.request.get('/app/me/export')
  expect(exp.status()).toBe(200)
  const files = unzip(await exp.body())
  expect(files.get('phd_records.csv')).toContain(thesis)
  expect(files.get('phd_records.csv')).toContain(supName)
  expect(files.get('phd_records.csv')).toContain(coName)
  expect(files.get('phd_stages.csv')).toContain(stage1)
  expect(files.get('phd_yearly_reports.csv')).toContain('2025-2026')
  expect(files.get('phd_yearly_reports.csv')).toContain('rapport-annuel.pdf')
  expect(files.get('phd_deliverables.csv')).toContain(paper)
  expect(files.get('phd_deliverables.csv')).toContain('published')
  expect(files.get('phd_comments.csv')).toContain(fromStudent)
  expect(files.get('phd_comments.csv')).not.toContain(fromSupervisor)
  expect(files.get('phd_comments.csv')).not.toContain(fromCo)
})
