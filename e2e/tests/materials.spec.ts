import { expect, request, test, type APIRequestContext, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A page with code and a table (the M2 exit checklist).
const PAGE_MD = [
  '# Bienvenue',
  '',
  'Le plan du semestre.',
  '',
  '```python',
  'def tri_rapide(t):',
  '    return sorted(t)',
  '```',
  '',
  '| Algorithme | Moyenne | Pire cas |',
  '|---|---|---|',
  '| Tri rapide | n log n | n² |',
  '| Tri fusion | n log n | n log n |',
].join('\n')

// A one-page PDF, small enough to keep the run fast.
const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n' +
    '3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n',
)

type Id = { id: string }

async function post<T>(req: APIRequestContext, url: string, data: unknown, status = 201): Promise<T> {
  const res = await req.post(url, { data })
  expect(res.status(), `${url}: ${await res.text()}`).toBe(status)
  return (await res.json()) as T
}

/** Sets a section's or chapter's release on the class's Supports tab (the one-click switch and its schedule popover, UX6-T05) and waits for its pill. */
async function release(prof: Page, node: string, mode: 'visible' | 'hidden' | 'scheduled', badge: string | RegExp, date?: string) {
  if (mode === 'scheduled') {
    await prof.getByTestId(`materials-node-${node}-vis-scheduled`).click()
    const [day, time] = date!.split('T')
    await prof.getByTestId(`materials-node-${node}-sched-date`).fill(day!)
    await prof.getByTestId(`materials-node-${node}-sched-time`).fill(time!)
    await prof.getByTestId(`materials-node-${node}-sched-confirm`).click()
  } else {
    await prof.getByTestId(`materials-node-${node}-vis-${mode}`).click()
  }
  await expect(prof.getByTestId(`materials-node-${node}-status`)).toHaveText(badge)
}

// The M2 journey (M2-T06..T08, M2-T10): a course with a syllabus, three
// sections, two chapters, a page with code and a table, a link, a video and a
// PDF feeds two classes. Each class releases on its own: chapter 2 opens at a
// past date in one class and next year in the other, and a chapter stays
// hidden while its section is. The student, on a phone, sees releases arrive
// without a reload, reads the page, plays the video inline, opens the PDF and
// marks items done; the professor sees the progress, and deleting a released
// section names both classes. The professor and the student's verification
// code come from the mail catcher.
test('a course released differently in two classes is read on a phone and its progress reaches the professor', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-materials', 'E2E Materials')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `materials-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Materials')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // The course, through the API (the editor has its own tests): a syllabus,
  // three sections, two chapters under the second, and one item of each kind.
  const api = prof.request
  const course = (await post<{ course: Id }>(api, '/app/courses', { title: 'Algo', language: 'fr' })).course.id
  const syl = await api.put(`/app/courses/${course}/syllabus`, { data: { syllabus_md: '## Programme\n\nTris, puis graphes.' } })
  expect(syl.status()).toBe(200)
  const section = async (title: string, parent_id?: string) =>
    (await post<{ section: Id }>(api, `/app/courses/${course}/sections`, { title, parent_id })).section.id
  const item = async (sid: string, data: Record<string, unknown>) =>
    (await post<{ item: Id }>(api, `/app/courses/${course}/sections/${sid}/items`, data)).item.id
  const intro = await section('Introduction')
  const tris = await section('Tris')
  const graphes = await section('Graphes')
  const rapide = await section('Tri rapide', tris)
  const fusion = await section('Tri fusion', tris)
  const pageItem = await item(intro, { kind: 'page', title: 'Bienvenue', body_md: PAGE_MD })
  const linkItem = await item(intro, { kind: 'link', title: 'Documentation Python', url: 'https://docs.python.org/3/' })
  const videoItem = await item(rapide, { kind: 'video', title: 'Le pivot en vidéo', url: 'https://youtu.be/dQw4w9WgXcQ' })
  await item(graphes, { kind: 'page', title: 'Parcours', body_md: 'Largeur et profondeur.' })

  // The PDF: signed by the API, sent to the bucket (MinIO locally), confirmed, then the item.
  const signed = await post<{ file: Id; upload: { method: string; url: string; headers: Record<string, string> } }>(api, `/app/courses/${course}/files`, {
    name: 'tri-fusion.pdf',
    size: PDF.length,
  })
  const bucket = await request.newContext()
  expect((await bucket.fetch(signed.upload.url, { method: signed.upload.method, headers: signed.upload.headers, data: PDF })).ok()).toBeTruthy()
  await bucket.dispose()
  expect((await api.post(`/app/courses/${course}/files/${signed.file.id}/confirm`)).status()).toBe(200)
  const fileItem = await item(fusion, { kind: 'file', title: 'Tri fusion (PDF)', file_id: signed.file.id })

  // Two classes of the course: A admits on approval, B at once.
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: Id[] }[] }
  const semester_id = years.years[0]!.semesters[0]!.id
  const clsA = (await post<{ class: { id: string; join_code: string } }>(api, '/app/classes', { title: 'L3 Groupe A', course_id: course, semester_id })).class
  const clsB = (
    await post<{ class: { id: string; join_code: string } }>(api, '/app/classes', { title: 'L3 Groupe B', course_id: course, semester_id, join_auto_approve: true })
  ).class

  // The student joins A from a phone; the professor approves.
  const student = await (await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })).newPage()
  const email = `materials-student-${Date.now()}@e2e.test`
  await student.goto(`/join?code=${clsA.join_code}`)
  await student.getByTestId('join-signup').click()
  await student.getByTestId('signup-name-first').fill('Yassine')
  await student.getByTestId('signup-name-last').fill('Alaoui')
  await student.getByTestId('signup-email').fill(email)
  await student.getByTestId('signup-password').fill('e2e-student-password')
  await student.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await student.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await student.getByTestId('verify-submit').click()
  await student.getByTestId('join-submit').click()
  await expect(student.getByTestId('join-status')).toBeVisible()
  await prof.goto(`/workspace/${orgId}/classes/${clsA.id}`)
  await prof.getByTestId('overview-todo-item-join-requests-action').click()
  await prof.getByTestId('join-queue-approve').click()
  await expect(prof.getByTestId('join-queue')).toHaveCount(0)

  // The syllabus is always there, folded on the phone (M2-T10a); nothing
  // else is released yet.
  await student.goto(`/home/classes/${clsA.id}?tab=course`)
  await expect(student.getByTestId('student-class-syllabus')).not.toHaveAttribute('open')
  await student.getByTestId('student-class-syllabus-title').click()
  await expect(student.getByTestId('student-class-syllabus-content')).toContainText('Tris, puis graphes.')
  await expect(student.getByTestId('student-materials-empty')).toBeVisible()

  // Class A releases the introduction: the student's page follows live.
  await prof.goto(`/workspace/${orgId}/classes/${clsA.id}?tab=materials`)
  await release(prof, intro, 'visible', 'Visible')
  await expect(student.getByTestId(`student-materials-section-${intro}-title`)).toHaveText('Introduction')
  await expect(student.getByTestId(`student-materials-section-${intro}-progress`)).toHaveText('0/2 terminés')

  // The link opens in a new tab, without access to the opener.
  const link = student.getByTestId(`student-item-${linkItem}-open`)
  await expect(link).toHaveAttribute('href', 'https://docs.python.org/3/')
  await expect(link).toHaveAttribute('target', '_blank')
  await expect(link).toHaveAttribute('rel', /noopener/)

  // Reads the page (code and table, no sideways scroll on the phone) and marks it done.
  await student.getByTestId(`student-item-${pageItem}-open`).click()
  await expect(student.getByTestId('student-item-header-title')).toHaveText('Bienvenue')
  const content = student.getByTestId('student-item-content')
  await expect(content).toContainText('Le plan du semestre.')
  await expect(content.locator('pre code')).toContainText('def tri_rapide(t):')
  await expect(content.locator('table tbody tr')).toHaveCount(2)
  expect(await student.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  // The professor edits the page's text while the student reads it: the
  // new text arrives without a reload (content.updated, M2-T10a).
  const edited = PAGE_MD.replace('Le plan du semestre.', 'Le plan du semestre, revu.')
  const put = await api.put(`/app/courses/${course}/items/${pageItem}`, { data: { title: 'Bienvenue', body_md: edited } })
  expect(put.status(), await put.text()).toBe(200)
  await expect(content).toContainText('Le plan du semestre, revu.')
  await student.getByTestId('student-item-done').click()
  await expect(student.getByTestId('student-item-done')).toHaveAttribute('aria-pressed', 'true')
  await student.getByTestId('student-item-back').click()
  await expect(student.getByTestId(`student-item-${pageItem}-done`)).toHaveAttribute('aria-pressed', 'true')
  await expect(student.getByTestId(`student-materials-section-${intro}-progress`)).toHaveText('1/2 terminés')
  await student.reload()
  await expect(student.getByTestId(`student-item-${pageItem}-done`)).toHaveAttribute('aria-pressed', 'true')

  // Class A opens the sorts: both chapters now, the second through a date
  // already past. "Graphes" stays hidden.
  await release(prof, tris, 'visible', 'Visible')
  await release(prof, rapide, 'visible', 'Visible')
  await release(prof, fusion, 'scheduled', 'Visible', '2025-09-01T08:00')
  await expect(student.getByTestId(`student-materials-chapter-${rapide}-title`)).toHaveText('Tri rapide')
  await expect(student.getByTestId(`student-materials-chapter-${fusion}-title`)).toHaveText('Tri fusion')
  await expect(student.getByTestId(`student-materials-section-${graphes}`)).toHaveCount(0)

  // The video plays inline: a 16:9 frame within the phone's width.
  await student.getByTestId(`student-item-${videoItem}-open`).click()
  const frame = student.getByTestId('student-item-video-frame')
  await expect(frame).toHaveAttribute('src', 'https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ')
  const box = (await student.getByTestId('student-item-video').boundingBox())!
  expect(box.width).toBeLessThanOrEqual(390)
  expect(Math.abs((box.width * 9) / 16 - box.height)).toBeLessThan(2)
  await student.getByTestId('student-item-done').click()
  await expect(student.getByTestId('student-item-done')).toHaveAttribute('aria-pressed', 'true')
  await student.getByTestId('student-item-back').click()

  // The PDF opens (the phone's viewer gets it from the bucket) and is marked done from the list.
  const pdf = await student.request.get((await student.getByTestId(`student-item-${fileItem}-open`).getAttribute('href'))!)
  expect(pdf.status()).toBe(200)
  expect(pdf.headers()['content-type']).toBe('application/pdf')
  await student.getByTestId(`student-item-${fileItem}-done`).click()
  await expect(student.getByTestId(`student-item-${fileItem}-done`)).toHaveAttribute('aria-pressed', 'true')
  await expect(student.getByTestId(`student-materials-section-${tris}-progress`)).toHaveText('2/2 terminés')

  // Class B, same course, its own settings. The student joins it at once.
  expect((await student.request.post('/app/join', { data: { code: clsB.join_code } })).ok()).toBeTruthy()
  await prof.goto(`/workspace/${orgId}/classes/${clsB.id}?tab=materials`)
  await release(prof, intro, 'visible', 'Visible')
  // A released chapter stays hidden while its section is.
  await release(prof, rapide, 'visible', 'Masqué')
  await student.goto(`/home/classes/${clsB.id}?tab=course`)
  await expect(student.getByTestId(`student-materials-section-${intro}-title`)).toHaveText('Introduction')
  await expect(student.getByTestId(`student-materials-section-${tris}`)).toHaveCount(0)
  // Chapter 2 opens next year here; the section opens now, live for the student.
  await release(prof, fusion, 'scheduled', 'Masqué', `${new Date().getFullYear() + 1}-01-15T08:00`)
  await release(prof, tris, 'visible', 'Visible')
  await expect(prof.getByTestId(`materials-node-${rapide}-status`)).toHaveText('Visible')
  await expect(prof.getByTestId(`materials-node-${fusion}-status`)).toContainText('Ouvre le')
  await expect(student.getByTestId(`student-materials-chapter-${rapide}-title`)).toHaveText('Tri rapide')
  await expect(student.getByTestId(`student-materials-chapter-${fusion}`)).toHaveCount(0)
  await expect(student.getByTestId(`student-materials-section-${graphes}`)).toHaveCount(0)
  // Nor through the API: the scheduled chapter's file is out of reach.
  expect((await student.request.get(`/app/me/classes/${clsB.id}/items/${fileItem}`)).status()).toBe(404)

  // Deleting a released section warns and names both classes (cancelled here).
  // The delete is on the section's own page (UX6-T08).
  await prof.goto(`/workspace/${orgId}/courses/${course}/sections/${tris}`)
  await prof.getByTestId(`outline-item-${tris}-delete`).click()
  const body = prof.getByTestId('outline-delete-body')
  await expect(body).toContainText('L3 Groupe A')
  await expect(body).toContainText('L3 Groupe B')
  await prof.getByTestId('outline-delete-close').click()
  await expect(prof.getByTestId('chapter-title')).toBeVisible()

  // The professor sees class A's progress (M2-T08): each item's count on the
  // Supports tab, and the student's progress on their page.
  await prof.goto(`/workspace/${orgId}/classes/${clsA.id}?tab=materials`)
  // The items are listed under their section and chapter.
  await expect(prof.getByTestId(`materials-item-${pageItem}-done`)).toHaveText('1 / 1 terminé')
  await expect(prof.getByTestId(`materials-item-${videoItem}-done`)).toHaveText('1 / 1 terminé')
  await expect(prof.getByTestId(`materials-item-${linkItem}-done`)).toHaveText('0 / 1 terminé')
  const members = (await (await api.get(`/app/classes/${clsA.id}/members`)).json()) as { members: Id[] }
  await prof.goto(`/workspace/${orgId}/classes/${clsA.id}/students/${members.members[0]!.id}`)
  await expect(prof.getByTestId('student-details-progress-count')).toHaveText('3 / 4 contenus publiés terminés')
  await expect(prof.getByTestId(`student-details-progress-${pageItem}-status`)).toContainText('Terminé le')
  await expect(prof.getByTestId(`student-details-progress-${linkItem}-status`)).toHaveText('Pas encore')
})
