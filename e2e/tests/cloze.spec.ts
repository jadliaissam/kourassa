import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M10-T03b: a cloze question, end to end. The professor writes it in the bank
// (partial credit on by default, a malformed blank named before any request),
// publishes a quiz of it; two students (French, Arabic) answer on a 360 px
// phone without horizontal scroll or layout shift (typed blanks, a native
// select, one blank in code answered below the text), the answers are saved
// and found on a second device, the attempt is scored with partial credit, the
// review in the "key" mode marks each blank and the professor reads the same.

const clsProbe = () => {
  new PerformanceObserver((list) => {
    for (const e of list.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) {
      if (!e.hadRecentInput) sessionStorage.setItem('__cls', String(Number(sessionStorage.getItem('__cls') ?? 0) + e.value))
    }
  }).observe({ type: 'layout-shift', buffered: true })
}
const shift = (page: Page) => page.evaluate(() => Number(sessionStorage.getItem('__cls') ?? 0))
const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const PHONE = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true }

// Blanks 1 (typed, two spellings), 2 (a list), 3 (typed), 4 (typed, inside inline code).
const PROMPT = 'Capitale : {{Rabat|الرباط}}. Pays : {{Maroc|~Algérie|~Tunisie}}. Fleuve : {{Bouregreg}}. Commande : `echo "{{Atlantique}}"`.'

async function student(browser: Browser, code: string, name: string): Promise<{ page: Page; email: string }> {
  const page = await (await browser.newContext(PHONE)).newPage()
  await page.addInitScript(clsProbe)
  const email = `cz-${unique()}@e2e.test`
  await page.goto(`/join?code=${code}`)
  await page.getByTestId('join-signup').click()
  await page.getByTestId('signup-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await page.getByTestId('signup-name-last').fill(name.split(' ').slice(-1)[0]!)
  await page.getByTestId('signup-email').fill(email)
  await page.getByTestId('signup-password').fill('e2e-student-password')
  await page.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await page.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await page.getByTestId('verify-submit').click()
  await page.getByTestId('join-submit').click()
  await page.getByTestId('join-home').click()
  await expect(page.getByTestId('home-class-list')).toBeVisible()
  // The budget runs from the home page on: the sign-up's cards change size once
  // the server answers, more than 0.5 s after the click on a slow machine, so the
  // browser stops counting them as caused by the click.
  await page.evaluate(() => sessionStorage.removeItem('__cls'))
  return { page, email }
}

test('cloze: written in the bank, answered on a phone in French and Arabic, scored with partial credit, reviewed with the key', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(240_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-cz', 'E2E Cloze')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `cz-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test CZ')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const post = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.post(url, { data })
    expect(res.status(), await res.text()).toBeLessThan(300)
    return (await res.json()) as T
  }
  const put = async (url: string, data: unknown) => {
    const res = await prof.request.put(url, { data })
    expect(res.status(), await res.text()).toBe(200)
  }
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Géographie', language: 'fr' })).course

  // The bank: the legend, a malformed blank named at once, partial credit on by default.
  await prof.goto(`/workspace/${orgId}/courses/${course.id}/questions/new`)
  await prof.getByTestId('question-kind-cloze-option').click()
  await expect(prof.getByTestId('question-partial')).toBeChecked()
  await expect(prof.getByTestId('question-cloze-legend')).toContainText('{{Rabat|~Fès|~Tanger}}')
  await expect(prof.getByTestId('question-cloze-syntax-escape')).toContainText('\\{\\{')
  await prof.getByTestId('question-prompt').fill('Capitale : {{Rabat|}}. Pays : {{Maroc|~Algérie}}.')
  await expect(prof.getByTestId('question-cloze-blank-1')).toContainText('Trou 1 : un trou ou l’un de ses morceaux')
  await prof.getByTestId('question-save').click()
  await expect(prof.getByTestId('question-save-error')).toContainText('Trou 1')
  await prof.getByTestId('question-prompt').fill(PROMPT)
  await expect(prof.getByTestId('question-cloze-blank-1')).toHaveText(/Trou 1 : à saisir — Rabat, الرباط/)
  await expect(prof.getByTestId('question-cloze-blank-2')).toContainText('Trou 2 : liste — Maroc')
  await expect(prof.getByTestId('question-cloze-blank-2')).toContainText('Algérie, Tunisie')
  // The student preview answers like the student, and scores.
  await prof.getByTestId('preview-cloze-1').fill('rabat.')
  await expect(prof.getByTestId('question-cloze-preview-score')).toContainText('1 / 4')
  await prof.getByTestId('question-points').fill('4')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toContainText('Capitale : …. Pays : ….')
  // The bank's type filter and label.
  await prof.getByTestId('bank-kind-cloze').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-kind"]')).toHaveText(['Texte à trous (saisie ou liste)'])

  const bank = (await (await prof.request.get(`/app/courses/${course.id}/questions`)).json()) as { questions: { id: string }[] }
  const questionId = bank.questions[0]!.id
  // Partial credit was sent explicitly (the server reads an absent value as false), and the prompt is read back as written.
  const stored = ((await (await prof.request.get(`/app/courses/${course.id}/questions/${questionId}`)).json()) as { question: { partial_credit: boolean; prompt_md: string; blanks: { kind: string }[] } }).question
  expect(stored.partial_credit).toBe(true)
  expect(stored.prompt_md).toBe(PROMPT)
  expect(stored.blanks.map((b) => b.kind)).toEqual(['text', 'list', 'text', 'text'])
  // An edit shows the prompt as written again.
  await prof.goto(`/workspace/${orgId}/courses/${course.id}/questions/${questionId}`)
  await expect(prof.getByTestId('question-prompt')).toHaveValue(PROMPT)
  await expect(prof.getByTestId('question-cloze-blank-4')).toContainText('Atlantique')

  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 Géo', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true })).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Quiz', weight: 1 })).categories[0]!.id
  const quizzes = `${root}/quizzes`
  const quiz = (await post<{ quiz: { id: string } }>(quizzes, { title: 'Quiz trous' })).quiz.id
  await put(`${quizzes}/${quiz}/items`, { items: [{ question_id: questionId, points: 4 }] })
  await put(`${quizzes}/${quiz}`, {
    title: 'Quiz trous', category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 1,
    scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
  })
  await post(`${quizzes}/${quiz}/publish`, {})
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz}`)
  // An open quiz is its results screen (UX8-T04): the correction is in its "Réglages" tab.
  await prof.getByTestId('qres-tabs-tab-settings').click()
  await prof.getByTestId('quiz-review-settings-mode-key-option').click()
  await expect.poll(async () => ((await (await prof.request.get(`${quizzes}/${quiz}`)).json()) as { quiz: { review_mode: string } }).quiz.review_mode).toBe('key')

  const done: { email: string; lang: 'fr' | 'ar'; attemptId: string }[] = []
  for (const lang of ['fr', 'ar'] as const) {
    const { page: s, email } = await student(browser, cls.join_code, lang === 'fr' ? 'Amina Benali' : 'Youssef Alami')
    if (lang === 'ar') {
      await s.getByTestId('home-shell-topbar-language').click()
      await expect(s.locator('html')).toHaveAttribute('dir', 'rtl')
    }
    await s.getByTestId(`home-class-link-${cls.id}`).click()
    await openClassTab(s, 'quizzes')
    await s.getByTestId(`student-quiz-${quiz}-start`).click()
    await expect(s.getByTestId('attempt-question-title')).toBeVisible()
    await expect(s.getByTestId('attempt-question')).toHaveAttribute('data-kind', 'cloze')

    // Blanks 1 to 3 stand in the text, blank 4 (in code) is answered below it.
    const text = s.getByTestId('answer-cloze-text')
    await expect(text.locator('input, select')).toHaveCount(3)
    await expect(text.locator('code')).toContainText('{{4}}')
    await expect(s.getByTestId('answer-cloze-extra-4')).toBeVisible()
    // Touch targets of 44 px at least; the text fields and the select are native.
    for (const n of [1, 2, 3, 4]) {
      const box = (await s.getByTestId(`answer-cloze-${n}`).boundingBox())!
      expect(box.height).toBeGreaterThanOrEqual(43.5)
    }
    await expect(s.getByTestId('answer-cloze-1')).toHaveAttribute('dir', 'auto')
    await expect(s.getByTestId('answer-cloze-2').locator('option').first()).toHaveText('—')
    // The key is not in the page: the options are there, which one is right is not.
    expect(await s.getByTestId('answer-cloze-2').locator('option').allTextContents()).toEqual(expect.arrayContaining(['Maroc', 'Algérie', 'Tunisie']))

    // Blank 1 right (a spelling of its own language), the list right, blank 3 wrong, blank 4 left empty: 2 of 4.
    await s.getByTestId('answer-cloze-1').fill(lang === 'fr' ? ' rabat. ' : 'الرِّباط')
    await s.getByTestId('answer-cloze-2').selectOption({ label: 'Maroc' })
    await s.getByTestId('answer-cloze-3').fill('Loire')
    expect(await overflow(s)).toBe(0)
    await expect(s.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
    expect(await shift(s)).toBeLessThan(0.01)
    const attemptUrl = new URL(s.url()).pathname
    await s.context().close()

    // Another device: the same answers, from the server; submitted there.
    const other = await (await browser.newContext(PHONE)).newPage()
    await other.goto(`/login?returnTo=${encodeURIComponent(attemptUrl)}`)
    await other.getByTestId('login-email').fill(email)
    await other.getByTestId('login-password').fill('e2e-student-password')
    await other.getByTestId('login-submit').click()
    await expect(other.getByTestId('attempt-question-title')).toBeVisible()
    await expect(other.getByTestId('answer-cloze-1')).toHaveValue(lang === 'fr' ? ' rabat. ' : 'الرِّباط')
    expect(await other.getByTestId('answer-cloze-2').locator('option:checked').textContent()).toBe('Maroc')
    await expect(other.getByTestId('answer-cloze-3')).toHaveValue('Loire')
    await expect(other.getByTestId('answer-cloze-4')).toHaveValue('')
    expect(await overflow(other)).toBe(0)
    await other.getByTestId('attempt-finish').click()
    await other.getByTestId('attempt-confirm-submit').click()
    await expect(other.getByTestId(`student-result-${quiz}-pending`)).toBeVisible()
    await other.context().close()
    done.push({ email, lang, attemptId: attemptUrl.split('/').pop()! })
  }

  // Scored: 2 of 4 blanks right (2 / 4 pts) make 10 / 20.
  await post(`${quizzes}/${quiz}/close`, {})
  await post(`${root}/gradebook/publish`, { assessment_ids: [quiz] })
  for (const { email, lang } of done) {
    const s = await (await browser.newContext(PHONE)).newPage()
    await s.goto(`/login?returnTo=${encodeURIComponent(`/home/classes/${cls.id}?tab=quizzes`)}`)
    await s.getByTestId('login-email').fill(email)
    await s.getByTestId('login-password').fill('e2e-student-password')
    await s.getByTestId('login-submit').click()
    // The language chosen at sign-up is saved with the account: Arabic comes back by itself on this device.
    if (lang === 'ar') await expect(s.locator('html')).toHaveAttribute('dir', 'rtl')
    await expect(s.getByTestId(`student-result-${quiz}-score`)).toContainText('10')
    await s.getByTestId(`student-result-${quiz}-review`).click()
    const card = 'quiz-review-attempt-1-q-0-cloze'
    await expect(s.getByTestId(`${card}-1-mark`)).toContainText(lang === 'fr' ? 'Juste' : 'صحيح')
    await expect(s.getByTestId(`${card}-1-mark-icon`)).toBeVisible()
    await expect(s.getByTestId(`${card}-2-mark`)).toContainText(lang === 'fr' ? 'Juste' : 'صحيح')
    await expect(s.getByTestId(`${card}-3-mark`)).toContainText(lang === 'fr' ? 'Faux' : 'خطأ')
    await expect(s.getByTestId(`${card}-4-mark`)).toContainText(lang === 'fr' ? 'Faux' : 'خطأ')
    // The key mode: the accepted answers beside each blank.
    await expect(s.getByTestId(`${card}-1-key-text`)).toHaveText('Rabat / الرباط')
    await expect(s.getByTestId(`${card}-3-given`)).toContainText('Loire')
    await expect(s.getByTestId(`${card}-3-key-text`)).toHaveText('Bouregreg')
    await expect(s.getByTestId(`${card}-4-key-text`)).toHaveText('Atlantique')
    if (lang === 'fr') await expect(s.getByTestId('quiz-review-attempt-1-q-0-earned')).toContainText('2 / 4')
    expect(await overflow(s)).toBe(0)
    await s.context().close()
  }

  // The professor reads the same attempt: each blank with its answer, a word and an icon, the accepted answers.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz}/attempts/${done[0]!.attemptId}`)
  const id = `review-q-${questionId}-cloze`
  await expect(prof.getByTestId(`${id}-1-mark`)).toContainText('Juste')
  await expect(prof.getByTestId(`${id}-2-mark`)).toContainText('Juste')
  await expect(prof.getByTestId(`${id}-3-mark`)).toContainText('Faux')
  await expect(prof.getByTestId(`${id}-3-expected`)).toContainText('Bouregreg')
  await expect(prof.getByTestId(`${id}-1-expected`)).toContainText('Rabat / الرباط')
})
