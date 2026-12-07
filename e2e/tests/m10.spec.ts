import { expect, test, type Browser, type Page } from '@playwright/test'
import { adminPassword, ensureOrg, ensureSemester, invite, joinAs, mailDir, nameStamp, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M10's journey (M10-T08b, the demo checklist in short; docs/releases/v1.7.md).
// One professor, two students (French, Arabic, on a 390 px phone), a colleague
// of another org and the platform admin:
// 1. A quiz with two fixed questions and a draw of 3 among 6: each student
//    gets 5 questions, the draws differ, the totals are the same, the scores
//    reach the gradebook on 20; the builder shows the draw.
// 2. The quiz is imported into a class of another course: the candidates are
//    copied once, importing again copies nothing.
// 3. A matching, an ordering and a cloze question (an Arabic typed blank
//    answered with and without diacritics, a list blank) are answered in the
//    page by each student, scored with partial credit; the review in the
//    "key" mode shows the right pairs, order and answers.
// 4. Drop-lowest 1 in "Contrôle continu" leaves the lowest quiz out of each
//    student's average.
// 5. A section opens for a student once they mark the prerequisite page
//    done, and stays closed for the classmate.
// 6. A professor of another org gets the course as `read` (nothing copied),
//    then `copy`: a section and two questions are copied into their course.
// 7. The admin merges two accounts of one student after the preview, and a
//    merge with a second member of the same class is refused.
// Each item's details are the specs of the tasks (quiz-pools,
// matching-ordering, cloze, course-sharing, student-merge, member-delete) and
// the backend's tests: this journey is the check that they fit together.
// Needs the mail catcher: skipped before any sign-in against production.

const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)
const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)

// The right order, in Arabic on purpose.
const ORDER = ['اقرأ الموضوع', 'اكتب المسودة', 'راجع النص', 'انشر المقال']

async function professor(browser: Browser, admin: Page, orgId: string, name: string) {
  const email = `m10-prof-${unique()}@e2e.test`
  const page = await (await browser.newContext()).newPage()
  await page.goto(`/invite#${await invite(admin, orgId, email)}`)
  await page.getByTestId('invite-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await page.getByTestId('invite-name-last').fill(name.split(' ').slice(-1)[0]!)
  await page.getByTestId('invite-password').fill('e2e-prof-password')
  await page.getByTestId('invite-submit').click()
  await expect(page.getByTestId('classes-to-courses')).toBeVisible()
  const send = async <T,>(method: 'post' | 'put', url: string, data: unknown, status = 300): Promise<T> => {
    const res = await page.request[method](url, { data })
    expect(res.status(), `${method} ${url}: ${await res.text()}`).toBeLessThan(status)
    return (await res.json()) as T
  }
  return { page, email, post: <T,>(url: string, data: unknown) => send<T>('post', url, data), put: <T,>(url: string, data: unknown) => send<T>('put', url, data) }
}

/** Starts the quiz from the class page and returns the attempt as the server sent it. */
async function start(s: Page, classId: string, quizId: string): Promise<{ id: string; questions: { question_id: string; points: number }[] }> {
  await s.goto(`/home/classes/${classId}?tab=quizzes`)
  const started = s.waitForResponse((r) => r.request().method() === 'POST' && /\/quizzes\/[^/]+\/attempts$/.test(r.url()))
  await s.getByTestId(`student-quiz-${quizId}-start`).click()
  const attempt = ((await (await started).json()) as { attempt: { id: string; questions: { question_id: string; points: number }[] } }).attempt
  await expect(s.getByTestId('attempt-question-title')).toBeVisible()
  return attempt
}

async function submit(s: Page) {
  await s.getByTestId('attempt-finish').click()
  await s.getByTestId('attempt-confirm-submit').click()
}

/** The select of a matching premise, by the premise's text (its label). */
const selectOf = (page: Page, premise: string) => page.getByLabel(premise, { exact: true })

/** Moves the ordering items, with the buttons, until they stand in `target` order. */
async function arrange(page: Page, target: string[]) {
  const texts = () => page.locator('[data-testid^="answer-order-"][data-testid$="-text"]').allTextContents()
  // The answer is a lazy chunk: wait for the items before moving them.
  await expect(page.locator('[data-testid^="answer-order-"][data-testid$="-text"]')).toHaveCount(target.length)
  for (let i = 0; i < target.length; i++) {
    let at = (await texts()).indexOf(target[i]!)
    while (at > i) {
      await page.getByTestId(`answer-order-${at}-up`).click()
      at--
      await expect.poll(async () => (await texts())[at]).toBe(target[i])
    }
  }
}

/**
 * Answers the three questions of the quiz of the new kinds, whatever their order: matching two pairs of three right
 * (2 / 3 pts), ordering one neighbouring pair of three (1 / 3 pts), cloze both blanks right (2 / 2 pts).
 */
async function answerKinds(page: Page, attemptId: string, arabicSpelling: string) {
  const seen: string[] = []
  for (let i = 0; i < 3; i++) {
    const kind = (await page.getByTestId('attempt-question').getAttribute('data-kind'))!
    seen.push(kind)
    if (kind === 'matching') {
      for (const [premise, response] of [['Rabat', 'Maroc'], ['Tunis', 'Tunisie'], ['Alger', 'Libye']] as const) {
        const select = selectOf(page, premise)
        await select.selectOption((await select.locator('option', { hasText: response }).first().getAttribute('value'))!)
      }
    } else if (kind === 'ordering') {
      await arrange(page, [ORDER[0]!, ORDER[1]!, ORDER[3]!, ORDER[2]!])
    } else {
      await page.getByTestId('answer-cloze-1').fill(arabicSpelling)
      await page.getByTestId('answer-cloze-2').selectOption({ label: 'Maroc' })
    }
    expect(await overflow(page)).toBe(0)
    await expect(page.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
    // The indicator may still read "saved" for the previous question: wait until the server holds this answer.
    await expect
      .poll(async () => {
        const body = (await (await page.request.get(`/app/attempts/${attemptId}`)).json()) as { attempt: { answers: { answer: unknown }[] } }
        return body.attempt.answers.filter((a) => a.answer !== null).length
      })
      .toBe(i + 1)
    if (i < 2) await page.getByTestId('attempt-next').click()
  }
  expect(seen.sort()).toEqual(['cloze', 'matching', 'ordering'])
}

test('M10 journey: draws, new question kinds, drop-lowest, prerequisite release, sharing, merge', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(600_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m10', 'E2E M10')
  const orgB = await ensureOrg(page, 'e2e-m10-b', 'E2E M10 B')
  await ensureSemester(page, orgId)
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const semester = years.years[0]!.semesters[0]!.id

  const owner = await professor(browser, page, orgId, 'Test Dix Prof')
  const colleague = await professor(browser, page, orgB, 'Test Dix Colleague')
  const { post, put } = owner

  // The course: the bank (true/false questions for the draw, one of each new kind), two sections.
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Algorithmique M10', language: 'fr' })).course.id
  const question = async (data: Record<string, unknown>) => (await post<{ question: { id: string } }>(`/app/courses/${course}/questions`, data)).question.id
  const tf = (n: number, tag: string) => question({ kind: 'true_false', prompt_md: `Affirmation numéro ${n}.`, value: true, tags: [tag] })
  const fixed = [await tf(1, 'fixe'), await tf(2, 'fixe')]
  const candidates: string[] = []
  for (let n = 3; n <= 8; n++) candidates.push(await tf(n, 'tirage'))
  const matching = await question({
    kind: 'matching', prompt_md: 'Associez chaque capitale à son pays.', partial_credit: true, distractors: ['Libye'],
    pairs: [{ premise: 'Rabat', response: 'Maroc' }, { premise: 'Tunis', response: 'Tunisie' }, { premise: 'Alger', response: 'Algérie' }],
  })
  const ordering = await question({ kind: 'ordering', prompt_md: 'Remettez les étapes dans l’ordre.', partial_credit: true, items: ORDER.map((text) => ({ text })) })
  const cloze = await question({ kind: 'cloze', prompt_md: 'Capitale : {{Rabat|الرباط}}. Pays : {{Maroc|~Algérie|~Tunisie}}.', partial_credit: true })

  const section = async (title: string, body: string) => {
    const id = (await post<{ section: { id: string } }>(`/app/courses/${course}/sections`, { title })).section.id
    const item = (await post<{ item: { id: string } }>(`/app/courses/${course}/sections/${id}/items`, { kind: 'page', title: `${title} (page)`, body_md: body })).item.id
    return { id, item }
  }
  const prereq = await section('Prérequis', 'À lire d’abord.')
  const next = await section('Suite du cours', 'Après le prérequis.')

  // The class and its category; two quizzes in "Contrôle continu".
  const cls = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 M10', course_id: course, semester_id: semester, join_auto_approve: true })).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string; name: string }[] }>(`${root}/grade-categories`, { name: 'Contrôle continu', weight: 1 })).categories.find((c) => c.name === 'Contrôle continu')!.id
  const quizzes = `${root}/quizzes`
  const makeQuiz = async (title: string, maxAttempts: number) => {
    const id = (await post<{ quiz: { id: string } }>(quizzes, { title })).quiz.id
    // Open since yesterday, until tomorrow: open as soon as it is published, whatever the org's zone.
    await put(`${quizzes}/${id}`, {
      title, category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: maxAttempts,
      scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
    })
    return id
  }
  const poolQuiz = await makeQuiz('Quiz tirage', 5)
  await put(`${quizzes}/${poolQuiz}/items`, {
    items: [
      ...fixed.map((question_id) => ({ question_id, points: 1 })),
      { pool: { title: 'Tirage de tris', pick_count: 3, points: 1, question_ids: candidates } },
    ],
  })
  const kindsQuiz = await makeQuiz('Quiz formes', 1)
  await put(`${quizzes}/${kindsQuiz}/items`, { items: [{ question_id: matching, points: 3 }, { question_id: ordering, points: 3 }, { question_id: cloze, points: 2 }] })
  for (const id of [poolQuiz, kindsQuiz]) await put(`${quizzes}/${id}/review`, { review_mode: 'key' })
  for (const id of [poolQuiz, kindsQuiz]) await post(`${quizzes}/${id}/publish`, {})

  // 1. The builder shows the draw; the totals read what an attempt holds.
  await owner.page.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${poolQuiz}`)
  // The quiz is open: its page is the results screen, the questions in its "Questions" tab (UX8-T04).
  await owner.page.getByTestId('qres-tabs-tab-questions').click()
  await expect(owner.page.getByTestId('quiz-pool-0-pick')).toHaveValue('3')
  await expect(owner.page.getByTestId('quiz-pool-0-title')).toHaveValue('Tirage de tris')
  await expect(owner.page.getByTestId('quiz-total')).toHaveText('Total : 5 pts, 5 questions par tentative')
  await expect(owner.page.getByTestId('quiz-pool-0-pick')).toBeDisabled()

  // 5 (set up). Section 1 is visible; section 2 opens after the prerequisite page.
  await put(`${root}/materials/${prereq.id}`, { mode: 'visible' })
  await put(`${root}/materials/${next.id}`, { mode: 'after_item', prerequisite_item_id: prereq.item })

  // The students: one in French, one in Arabic.
  const stamp = unique()
  const sA = await joinAs(browser, cls.join_code, `Amina Benali ${nameStamp(stamp)}`, `m10-a-${stamp}@e2e.test`)
  const sB = await joinAs(browser, cls.join_code, `Youssef Alami ${nameStamp(stamp)}`, `m10-b-${stamp}@e2e.test`)
  await sB.goto('/home')
  await sB.getByTestId('home-shell-topbar-language').click()
  await expect(sB.locator('html')).toHaveAttribute('dir', 'rtl')

  // 1. Each student takes the draw quiz (all true: 5 of 5); two draws of 3 among 6 are the same one time in 20,
  // so the first student tries again until they differ.
  const takeDraw = async (s: Page) => {
    const attempt = await start(s, cls.id, poolQuiz)
    await expect(s.getByTestId('attempt-map-5')).toBeVisible()
    await expect(s.getByTestId('attempt-map-6')).toHaveCount(0)
    for (let i = 1; i <= 5; i++) {
      await s.getByTestId('attempt-answer-choice-true').click()
      if (i < 5) await s.getByTestId('attempt-next').click()
    }
    expect(await overflow(s)).toBe(0)
    await submit(s)
    await expect(s.getByTestId(`student-quiz-${poolQuiz}-start`)).toBeVisible()
    return attempt
  }
  const attempts = [await takeDraw(sA), await takeDraw(sB)]
  const drawn = (a: (typeof attempts)[number]) => a.questions.map((q) => q.question_id).filter((id) => !fixed.includes(id)).sort().join()
  for (let i = 0; i < 3 && drawn(attempts[0]!) === drawn(attempts[1]!); i++) attempts.push(await takeDraw(sA))
  expect(new Set(attempts.map(drawn)).size).toBeGreaterThan(1)
  for (const a of attempts) {
    expect(a.questions).toHaveLength(5)
    expect(a.questions.reduce((n, q) => n + q.points, 0)).toBe(5)
    for (const id of fixed) expect(a.questions.map((q) => q.question_id)).toContain(id)
    const picked = a.questions.map((q) => q.question_id).filter((id) => !fixed.includes(id))
    expect(new Set(picked).size).toBe(3)
    for (const id of picked) expect(candidates).toContain(id)
    expect(JSON.stringify(a)).not.toContain('pool')
  }

  // 3 and 4. Matching, ordering and cloze answered on the phone, in French and in Arabic, both Arabic spellings right.
  const spellings = ['الرباط', 'الرِّباط']
  for (const [i, s] of [sA, sB].entries()) {
    const attemptId = (await start(s, cls.id, kindsQuiz)).id
    await expect(s.getByTestId('attempt-question')).toHaveAttribute('data-kind', /matching|ordering|cloze/)
    await answerKinds(s, attemptId, spellings[i]!)
    await submit(s)
    await expect(s.getByTestId(`student-result-${kindsQuiz}-pending`)).toBeVisible()
  }

  // 5. The prerequisite: closed for both, open for the student who marks the page done only.
  const outline = async (s: Page) => ((await (await s.request.get(`/app/me/classes/${cls.id}/materials`)).json()) as { sections: { id: string; title: string }[] }).sections.map((x) => x.title)
  expect(await outline(sA)).toEqual(['Prérequis'])
  expect(await outline(sB)).toEqual(['Prérequis'])
  const done = await sA.request.put(`/app/me/classes/${cls.id}/items/${prereq.item}/done`, { data: { done: true } })
  expect(done.status(), await done.text()).toBeLessThan(300)
  expect(await outline(sA)).toEqual(['Prérequis', 'Suite du cours'])
  expect(await outline(sB)).toEqual(['Prérequis'])

  // 4. Close and publish both columns, then drop-lowest 1: the lowest quiz (12.5 of 20 against 20) is left out.
  for (const id of [poolQuiz, kindsQuiz]) await post(`${quizzes}/${id}/close`, {})
  await post(`${root}/gradebook/publish`, { assessment_ids: [poolQuiz, kindsQuiz] })
  type Grades = { categories: { id: string; average: number | null; complete: boolean }[]; columns: { id: string; cell: { value: number | null; dropped?: boolean } }[] }
  const grades = async (s: Page) => (await (await s.request.get(`/app/me/classes/${cls.id}/grades`)).json()) as Grades
  for (const s of [sA, sB]) {
    const g = await grades(s)
    // The draw quiz reaches the gradebook on 20; the new kinds are scored with partial credit (5 of 8 points).
    expect(g.columns.find((c) => c.id === poolQuiz)!.cell.value).toBe(20)
    expect(g.columns.find((c) => c.id === kindsQuiz)!.cell.value).toBe(12.5)
    expect(g.categories.find((c) => c.id === category)!.average).toBe(16.25)
    expect(g.columns.some((c) => c.cell.dropped)).toBe(false)
  }
  await put(`${root}/grade-categories/${category}`, { name: 'Contrôle continu', weight: 1, drop_lowest: 1 })
  for (const s of [sA, sB]) {
    const g = await grades(s)
    expect(g.categories.find((c) => c.id === category)!.average).toBe(20)
    expect(g.columns.find((c) => c.id === kindsQuiz)!.cell.dropped).toBe(true)
    expect(g.columns.find((c) => c.id === poolQuiz)!.cell.dropped).toBeFalsy()
  }

  // 3. The review in the "key" mode, in French: the right pair and the right order beside the answer given.
  await sA.goto(`/home/classes/${cls.id}?tab=quizzes`)
  await sA.getByTestId(`student-result-${kindsQuiz}-review`).click()
  const alger = sA.locator('[data-testid$="-matches"] > li').filter({ hasText: 'Alger' })
  await expect(alger.locator('[data-testid$="-given"]')).toContainText('Libye')
  await expect(alger.locator('[data-testid$="-key-text"]')).toHaveText('Algérie')
  await expect(sA.locator('[data-testid$="-order-key-2-text"]')).toContainText(ORDER[2]!)
  await expect(sA.locator('[data-testid$="-cloze-1-mark"]')).toContainText('Juste')
  await expect(sA.locator('[data-testid$="-cloze-1-key-text"]')).toHaveText('Rabat / الرباط')
  expect(await overflow(sA)).toBe(0)

  // 2. Import into a class of another course: the candidates are copied once.
  const course2 = (await post<{ course: { id: string } }>('/app/courses', { title: 'Algorithmique M10 bis', language: 'fr' })).course.id
  const cls2 = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 M10 bis', course_id: course2, semester_id: semester, join_auto_approve: true })).class
  type Imported = { quizzes: { id: string }[]; copied: { quizzes: number; questions_copied: number; questions_reused: number; pools: number; pools_short: number } }
  const first = await post<Imported>(`/app/classes/${cls2.id}/quizzes/import`, { source_class_id: cls.id, quiz_ids: [poolQuiz] })
  expect(first.copied).toMatchObject({ quizzes: 1, questions_copied: 8, questions_reused: 0, pools: 1, pools_short: 0 })
  const bank2 = async () => ((await (await owner.page.request.get(`/app/courses/${course2}/questions`)).json()) as { questions: unknown[] }).questions.length
  expect(await bank2()).toBe(8)
  const again = await post<Imported>(`/app/classes/${cls2.id}/quizzes/import`, { source_class_id: cls.id, quiz_ids: [poolQuiz] })
  expect(again.copied).toMatchObject({ quizzes: 1, questions_copied: 0, questions_reused: 8, pools: 1, pools_short: 0 })
  expect(await bank2()).toBe(8)
  // The copy is a draft of the same shape (a draw of 3, 5 questions an attempt) and can be published once it has a window.
  const copy = ((await (await owner.page.request.get(`/app/classes/${cls2.id}/quizzes/${first.quizzes[0]!.id}`)).json()) as { quiz: { state: string; max_points: number; pools: { pick_count: number; questions: unknown[] }[] } }).quiz
  expect(copy).toMatchObject({ state: 'draft', max_points: 5 })
  expect(copy.pools).toHaveLength(1)
  expect(copy.pools[0]).toMatchObject({ pick_count: 3 })
  expect(copy.pools[0]!.questions).toHaveLength(6)

  // 6. Sharing across orgs: `read` sees but copies nothing; `copy` copies a section and two questions.
  const found = await post<{ professor: { id: string } | null }>(`/app/courses/${course}/collaborators/lookup`, { email: colleague.email })
  expect(found.professor).toBeTruthy()
  const share = (role: string) => put(`/app/courses/${course}/collaborators/${found.professor!.id}`, { role })
  await share('read')
  const mine = (await colleague.post<{ course: { id: string } }>('/app/courses', { title: 'Mon cours M10', language: 'fr' })).course.id
  expect((await colleague.page.request.get(`/app/courses/${course}`)).status()).toBe(200)
  const copySection = () => colleague.page.request.post(`/app/courses/${mine}/sections/copy`, { data: { source_id: course, section_ids: [prereq.id] } })
  const copyQuestions = () => colleague.page.request.post(`/app/courses/${mine}/questions/copy`, { data: { source_id: course, question_ids: [matching, ordering] } })
  expect((await copySection()).status()).toBe(403)
  expect((await copyQuestions()).status()).toBe(403)
  await share('copy')
  const sectionsCopied = await copySection()
  expect(sectionsCopied.status(), await sectionsCopied.text()).toBeLessThan(300)
  const questionsCopied = await copyQuestions()
  expect(questionsCopied.status(), await questionsCopied.text()).toBe(200)
  expect(((await questionsCopied.json()) as { copied: { questions: number } }).copied.questions).toBe(2)
  const theirs = (await (await colleague.page.request.get(`/app/courses/${mine}/sections`)).json()) as { sections: { title: string }[] }
  expect(theirs.sections.map((x) => x.title)).toEqual(['Prérequis'])
  // The colleague's own list shows the course under "Partagés avec moi" (another org than the owner's).
  await colleague.page.goto(`/workspace/${orgB}/courses`)
  await colleague.page.getByTestId('courses-lists-tab-shared').click()
  await expect(colleague.page.locator('[data-testid^="courses-shared-link-"]', { hasText: 'Algorithmique M10' }).first()).toBeVisible()

  // 7. Merge: two accounts of one student (one in each class), a third account in the same class as the first.
  const name = `Fusion Dix ${nameStamp(stamp)}`
  await joinAs(browser, cls.join_code, name, `m10-keep-${stamp}@e2e.test`)
  await joinAs(browser, cls2.join_code, `${name} bis`, `m10-absorb-${stamp}@e2e.test`)
  await joinAs(browser, cls.join_code, `${name} doublon`, `m10-dup-${stamp}@e2e.test`)
  const accounts = async (q: string) => ((await (await page.request.get(`/app/admin/orgs/${orgId}/students?q=${encodeURIComponent(q)}`)).json()) as { students: { id: string; display_name: string; classes: number }[] }).students
  const byName = async (n: string) => (await accounts(n)).find((s) => s.display_name === n)!
  const [keep, absorb, dup] = [await byName(name), await byName(`${name} bis`), await byName(`${name} doublon`)]
  const preview = async (a: string, b: string) => {
    const res = await page.request.post(`/app/admin/orgs/${orgId}/student-merges/preview`, { data: { keep_id: a, absorb_id: b } })
    expect(res.status(), await res.text()).toBe(200)
    return (await res.json()) as { counts: { memberships: number }; conflicts: { class_id: string }[] }
  }
  const merge = (a: string, b: string) => page.request.post(`/app/admin/orgs/${orgId}/student-merges`, { data: { keep_id: a, absorb_id: b } })
  const reauth = async () => expect((await page.request.post('/app/auth/reauth', { data: { password: adminPassword } })).status()).toBeLessThan(300)
  // The preview counts what moves; without the admin's password nothing is merged, with it the membership moves.
  const ok = await preview(keep.id, absorb.id)
  expect(ok.conflicts).toHaveLength(0)
  expect(ok.counts.memberships).toBe(1)
  const noPassword = await merge(keep.id, absorb.id)
  expect(noPassword.status()).toBe(403)
  expect(((await noPassword.json()) as { error: { code: string } }).error.code).toBe('reauth_required')
  expect(await accounts(`${name} bis`)).toHaveLength(1)
  await reauth()
  const merged = await merge(keep.id, absorb.id)
  expect(merged.status(), await merged.text()).toBe(200)
  expect(await accounts(`${name} bis`)).toHaveLength(0)
  expect((await byName(name)).classes).toBe(2)
  // A merge across a class both accounts belong to: the preview names the class, the merge is refused and nothing moves.
  const clash = await preview(keep.id, dup.id)
  expect(clash.conflicts.map((c) => c.class_id)).toEqual([cls.id])
  await reauth()
  const refused = await merge(keep.id, dup.id)
  expect(refused.status()).toBe(409)
  expect(((await refused.json()) as { error: { code: string } }).error.code).toBe('merge_conflict')
  expect(await accounts(`${name} doublon`)).toHaveLength(1)
})
