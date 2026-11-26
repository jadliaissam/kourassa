import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn, unzip } from './helpers'

test.beforeAll(requireAdminEnv)

// M12's journey (M12-T07b, the demo checklist in docs/releases/v2.0.md):
// 1. Professor creates a PFE project and links a student.
// 2. Professor adds a milestone with deadline; student marks it done.
// 3. Professor schedules a meeting with agenda, marks it held and records
//    minutes; student reads agenda and minutes.
// 4. Student uploads a report version; professor posts needs_revision
//    feedback; student sees the feedback.
// 5. Professor and student exchange messages in the project discussion card.
// 6. Student data export includes projects.csv, project_meetings.csv, and
//    project_reports.csv.

const stamp = () => Date.now()

test('M12 journey: project, milestones, meetings, reports, feedback, chat, data rights', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m12', 'E2E M12')
  await ensureSemester(page, orgId)
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as {
    years: { semesters: { id: string }[] }[]
  }
  const semester = years.years[0]!.semesters[0]!.id

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `m12-prof-${stamp()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E M12 Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // Create a class so the student can join the org via join code, then link them to a project.
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'PFE M12', language: 'fr' } })).json()) as {
    course: { id: string }
  }).course
  const createdCls = await prof.request.post('/app/classes', {
    data: { title: 'L3 PFE M12', course_id: course.id, semester_id: semester, join_auto_approve: true },
  })
  expect(createdCls.status()).toBe(201)
  const cls = ((await createdCls.json()) as { class: { id: string; join_code: string } }).class

  const studentEmail = `m12-s-${stamp()}@e2e.test`
  const student = await joinAs(browser, cls.join_code, 'Amina Benali', studentEmail)
  const members = ((await (await prof.request.get(`/app/classes/${cls.id}/members`)).json()) as {
    members: { account_id: string; display_name: string }[]
  }).members
  const studentId = members.find((m) => m.display_name === 'Amina Benali')!.account_id

  // 1. Professor creates a PFE project and links Amina.
  await prof.goto(`/workspace/${orgId}/projects`)
  await prof.getByTestId('projects-new').click()
  await prof.getByTestId('project-create-title').fill('PFE Vision M12')
  await prof.getByTestId('project-create-kind').selectOption('pfe')
  await prof.getByTestId('project-create-company').fill('TechLab')
  await prof.getByTestId('project-create-student-search').fill('Amina')
  await prof.getByTestId(`project-create-student-link-${studentId}`).click()
  await prof.getByTestId('project-create-submit').click()

  // The new project opens with its student.
  await expect(prof.getByTestId('project-header-title')).toHaveText('PFE Vision M12')
  const listJson = (await (await prof.request.get('/app/projects')).json()) as { projects: { id: string; title: string }[] }
  const projectId = listJson.projects.find((p) => p.title === 'PFE Vision M12')!.id
  await expect(prof.getByTestId(`project-header-student-${studentId}`)).toHaveText('Amina Benali')

  // Her only project opens in place of the list.
  await student.goto('/home/projects')
  await expect(student).toHaveURL(new RegExp(`/home/projects/${projectId}$`))
  await expect(student.getByTestId('student-project-header-title')).toHaveText('PFE Vision M12')
  await student.getByTestId('student-project-tabs-tab-details').click()
  await expect(student.getByTestId('student-project-supervisor-value')).toHaveText('E2E M12 Prof')

  // 2. Professor adds a milestone; student marks it done.
  await prof.getByTestId('project-tabs-tab-plan').click()
  await prof.getByTestId('project-milestone-add-toggle').click()
  await prof.getByTestId('project-milestone-create-title').fill('Cahier des charges')
  await prof.getByTestId('project-milestone-create-due').fill('2026-12-15T14:00')
  await prof.getByTestId('project-milestone-create-submit').click()
  const milestonesJson = (await (await prof.request.get(`/app/projects/${projectId}/milestones`)).json()) as {
    milestones: { id: string }[]
  }
  const milestoneId = milestonesJson.milestones[0]!.id
  await expect(prof.getByTestId(`project-milestone-title-${milestoneId}`)).toHaveText('Cahier des charges')

  await student.goto(`/home/projects/${projectId}?tab=plan`)
  await student.getByTestId(`student-project-milestone-status-select-${milestoneId}`).selectOption('done')
  await expect(student.getByTestId(`student-project-milestone-status-select-${milestoneId}`)).toHaveValue('done')

  // 3. Professor schedules a meeting, closes it with its minutes; student reads them.
  await prof.getByTestId('project-tabs-tab-meetings').click()
  await prof.getByTestId('project-meeting-add-toggle').click()
  await prof.getByTestId('project-meeting-create-title').fill('Lancement PFE')
  await prof.getByTestId('project-meeting-create-scheduled').fill('2026-12-01T10:00')
  await prof.getByTestId('project-meeting-create-location').fill('Salle B12')
  await prof.getByTestId('project-meeting-create-agenda').fill('Revue du sujet')
  await prof.getByTestId('project-meeting-create-submit').click()
  const meetingsJson = (await (await prof.request.get(`/app/projects/${projectId}/meetings`)).json()) as {
    meetings: { id: string }[]
  }
  const meetingId = meetingsJson.meetings[0]!.id
  await prof.getByTestId(`project-meeting-close-${meetingId}`).click()
  await prof.getByTestId(`project-meeting-close-minutes-${meetingId}`).fill('Périmètre validé.')
  await prof.getByTestId(`project-meeting-close-submit-${meetingId}`).click()
  await expect(prof.getByTestId(`project-meeting-state-${meetingId}`)).toHaveText('Tenue')

  await student.goto(`/home/projects/${projectId}?tab=meetings`)
  await expect(student.getByTestId(`student-project-meeting-state-${meetingId}`)).toHaveText('Tenue')
  await expect(student.getByTestId(`student-project-meeting-minutes-${meetingId}`)).toHaveText('Périmètre validé.')

  // 4. Student uploads report v1; professor posts needs_revision feedback; student sees it.
  await student.getByTestId('student-project-tabs-tab-reports').click()
  await student.getByTestId('student-project-report-open').click()
  await student.getByTestId('student-project-report-file-input').setInputFiles({
    name: 'rapport-v1.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4\n%e2e\n'),
  })
  await student.getByTestId('student-project-report-note').fill('Première version')
  await student.getByTestId('student-project-report-submit').click()
  // The form closes once the version is saved.
  await expect(student.getByTestId('student-project-report-form')).toHaveCount(0)
  const reportsJson = (await (await student.request.get(`/app/me/projects/${projectId}/reports`)).json()) as {
    reports: { id: string }[]
  }
  const reportId = reportsJson.reports[0]!.id
  await expect(student.getByTestId(`student-project-report-note-${reportId}`)).toHaveText('Première version')

  await prof.reload()
  await prof.getByTestId('project-tabs-tab-reports').click()
  await prof.getByTestId(`project-report-feedback-open-${reportId}`).click()
  await prof.getByTestId(`project-report-feedback-status-select-${reportId}`).selectOption('needs_revision')
  await prof.getByTestId(`project-report-feedback-comment-input-${reportId}`).fill('Détailler la section 2.')
  await prof.getByTestId(`project-report-feedback-submit-${reportId}`).click()

  await student.reload()
  const reportsAfter = (await (await student.request.get(`/app/me/projects/${projectId}/reports`)).json()) as {
    reports: { feedback: { id: string }[] }[]
  }
  const fbId = reportsAfter.reports[0]!.feedback[0]!.id
  await expect(student.getByTestId(`student-project-report-feedback-status-${reportId}-${fbId}`)).toHaveText('Révision demandée')
  await expect(student.getByTestId(`student-project-report-feedback-comment-${reportId}-${fbId}`)).toHaveText('Détailler la section 2.')

  // 5. Project chat: professor and student exchange messages.
  await prof.getByTestId('project-tabs-tab-discussion').click()
  await prof.getByTestId('project-chat-input').fill('Bonjour Amina, bon démarrage !')
  await prof.getByTestId('project-chat-send').click()
  await expect(prof.getByTestId('project-chat-list')).toContainText('Bonjour Amina, bon démarrage !')

  await student.getByTestId('student-project-tabs-tab-discussion').click()
  await student.getByTestId('student-project-chat-input').fill('Merci professeur !')
  await student.getByTestId('student-project-chat-send').click()
  await expect(student.getByTestId('student-project-chat-list')).toContainText('Merci professeur !')

  // 6. Student data export includes projects.csv, project_meetings.csv, project_reports.csv.
  const exp = await student.request.get('/app/me/export')
  expect(exp.status()).toBe(200)
  const files = unzip(await exp.body())
  expect(files.get('projects.csv')).toContain('PFE Vision M12')
  expect(files.get('project_meetings.csv')).toContain('Lancement PFE')
  expect(files.get('project_reports.csv')).toContain('rapport-v1.pdf')
})
