import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M3-T07's acceptance: a student takes a quiz on a phone, in French and in
// Arabic, with no layout shift. The professor builds a quiz of the six kinds
// (through the API: the builder has its own journey in classes.spec.ts),
// open now; each student signs up from the join link (mail catcher), opens
// the class page, starts the quiz and answers every question.

/**
 * Sums the layout shifts (CLS) that no input caused, across the tab's page
 * loads (kept in sessionStorage, so a reload adds to it).
 */
const clsProbe = () => {
  new PerformanceObserver((list) => {
    for (const e of list.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) {
      if (!e.hadRecentInput) sessionStorage.setItem('__cls', String(Number(sessionStorage.getItem('__cls') ?? 0) + e.value))
    }
  }).observe({ type: 'layout-shift', buffered: true })
}
const shift = (page: Page) => page.evaluate(() => Number(sessionStorage.getItem('__cls') ?? 0))

const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

async function student(browser: Browser, code: string, name: string): Promise<{ page: Page; email: string }> {
  const page = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })).newPage()
  await page.addInitScript(clsProbe)
  const email = `quiz-${Date.now()}-${Math.random().toString(36).slice(2, 7)}@e2e.test`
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

/** Answers the question on screen, whatever its kind (the order is shuffled). */
async function answer(page: Page) {
  const question = page.getByTestId('attempt-question')
  const kind = await question.getAttribute('data-kind')
  const choice = (text: string) => page.locator('[data-testid^="attempt-answer-choice-"][data-testid$="-text"]', { hasText: new RegExp(`^${text}$`) })
  switch (kind) {
    case 'single':
      await choice('O\\(n log n\\)').click()
      break
    case 'multiple':
      await choice('Fusion').click()
      await choice('Insertion').click()
      break
    case 'true_false':
      await page.getByTestId('attempt-answer-choice-true').click()
      break
    case 'numeric':
      await page.getByTestId('attempt-answer-number').fill('2,5')
      break
    case 'short_text':
      await page.getByTestId('attempt-answer-text').fill('rapide')
      break
    case 'word_bag':
      for (const word of ['fusion', 'log']) {
        await page.locator('[data-testid^="attempt-answer-wordbag-word-"]', { hasText: new RegExp(`^${word}$`) }).click()
      }
      await expect(page.getByTestId('attempt-answer-wordbag-blank-2')).not.toHaveAttribute('data-word', '')
      break
    default:
      throw new Error(`unknown kind ${kind}`)
  }
}

test('students take a quiz on a phone, in French and in Arabic, without layout shift', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-quiz', 'E2E Quiz')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `quiz-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Quiz')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course
  const ids: string[] = []
  for (const body of [
    { kind: 'single', prompt_md: 'Complexité du **tri fusion** ?', choices: [{ text: 'O(n)', correct: false }, { text: 'O(n log n)', correct: true }, { text: 'O(n²)', correct: false }] },
    { kind: 'multiple', prompt_md: 'Quels tris sont stables ?', choices: [{ text: 'Fusion', correct: true }, { text: 'Rapide', correct: false }, { text: 'Insertion', correct: true }] },
    { kind: 'true_false', prompt_md: 'Un tas est un arbre binaire complet.', value: true },
    { kind: 'numeric', prompt_md: 'Combien font 2 + 0,5 ?', number: 2.5, tolerance: 0 },
    { kind: 'short_text', prompt_md: 'Le tri en place le plus connu (un mot) ?', accepted: ['rapide'] },
    { kind: 'word_bag', prompt_md: 'Le tri [[fusion]] est en O(n [[log]] n).', distractors: ['bulles'] },
  ]) {
    const res = await prof.request.post(`/app/courses/${course.id}/questions`, { data: body })
    expect(res.status(), await res.text()).toBe(201)
    ids.push(((await res.json()) as { question: { id: string } }).question.id)
  }
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const res = await prof.request.post('/app/classes', {
    data: { title: 'L3 Quiz', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true },
  })
  expect(res.status()).toBe(201)
  const cls = ((await res.json()) as { class: { id: string; join_code: string } }).class
  const quizzes = `/app/classes/${cls.id}/quizzes`
  const quiz = ((await (await prof.request.post(quizzes, { data: { title: 'Quiz 1 : tris' } })).json()) as { quiz: { id: string } }).quiz
  expect((await prof.request.put(`${quizzes}/${quiz.id}/items`, { data: { items: ids.map((id) => ({ question_id: id, points: 1 })) } })).status()).toBe(200)
  // Open since yesterday, until tomorrow: whatever the org's time zone, open now.
  const settings = {
    title: 'Quiz 1 : tris', category_id: null, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 2,
    scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
  }
  const saved = await prof.request.put(`${quizzes}/${quiz.id}`, { data: settings })
  expect(saved.status(), await saved.text()).toBe(200)
  expect((await prof.request.post(`${quizzes}/${quiz.id}/publish`)).status()).toBe(200)

  for (const lang of ['fr', 'ar'] as const) {
    const { page: s, email } = await student(browser, cls.join_code, lang === 'fr' ? 'Amina Benali' : 'Youssef Alami')
    if (lang === 'ar') {
      await s.getByTestId('home-shell-topbar-language').click()
      await expect(s.locator('html')).toHaveAttribute('dir', 'rtl')
    }
    await s.getByTestId(`home-class-link-${cls.id}`).click()
    await openClassTab(s, 'quizzes')
    const row = s.getByTestId(`student-quiz-${quiz.id}`)
    await expect(row).toBeVisible()
    await expect(s.getByTestId(`student-quiz-${quiz.id}-state`)).toHaveText(lang === 'fr' ? 'Ouvert' : 'مفتوح')
    await s.getByTestId(`student-quiz-${quiz.id}-start`).click()

    await expect(s.getByTestId('attempt-question-title')).toBeVisible()
    await expect(s.getByTestId('attempt-timer-value')).toHaveText(/^(30:00|29:5\d)$/)
    const bar = s.getByTestId('attempt-bar')
    for (let i = 1; i <= 6; i++) {
      await expect(s.getByTestId('attempt-question-title')).toHaveText(lang === 'fr' ? `Question ${i} / 6` : `السؤال ${i} / 6`)
      await answer(s)
      await expect(s.getByTestId(`attempt-map-${i}`)).toHaveClass(/bg-brand-subtle/)
      // The timer stays on screen however long the question is.
      await expect(bar).toBeInViewport()
      if (i < 6) await s.getByTestId('attempt-next').click()
    }
    // Every target is big enough for a thumb.
    for (const id of ['attempt-finish', 'attempt-map-1', 'attempt-previous']) {
      expect((await s.getByTestId(id).boundingBox())!.height).toBeGreaterThanOrEqual(44)
    }
    // No layout shift from the class page through the six questions.
    expect(await shift(s)).toBeLessThan(0.01)
    // A reload keeps the answers and the place.
    await s.reload()
    await expect(s.getByTestId('attempt-question-title')).toHaveText(lang === 'fr' ? 'Question 6 / 6' : 'السؤال 6 / 6')
    await expect(s.getByTestId('attempt-map-6')).toHaveAttribute('aria-current', 'step')
    await expect(s.getByTestId('attempt-map-1')).toHaveClass(/bg-brand-subtle/)
    await s.getByTestId('attempt-finish').click()
    await expect(s.getByTestId('attempt-confirm-message')).toHaveText(lang === 'fr' ? 'Vous avez répondu aux 6 questions.' : 'أجبت عن 6 أسئلة.')
    await s.getByTestId('attempt-confirm-cancel').click()

    // Nor with the reload (the total runs across it).
    expect(await shift(s)).toBeLessThan(0.01)
    // Back on the class page: the attempt in progress is resumed, not started again.
    await s.getByTestId('attempt-back').click()
    await expect(s.getByTestId(`student-quiz-${quiz.id}-start`)).toHaveText(lang === 'fr' ? 'Reprendre' : 'استأنف')
    await s.getByTestId(`student-quiz-${quiz.id}-start`).click()
    await expect(s.getByTestId('attempt-map-6')).toHaveClass(/bg-brand-subtle/)
    expect(await shift(s)).toBeLessThan(0.01)
    // M3-T08: every answer is saved on the server.
    await expect(s.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
    const attemptUrl = new URL(s.url()).pathname
    await s.context().close()

    // Another device: the same student signs in and finds every answer.
    const other = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })).newPage()
    await other.goto(`/login?returnTo=${encodeURIComponent(attemptUrl)}`)
    await other.getByTestId('login-email').fill(email)
    await other.getByTestId('login-password').fill('e2e-student-password')
    await other.getByTestId('login-submit').click()
    await expect(other.getByTestId('attempt-question-title')).toBeVisible()
    for (let i = 1; i <= 6; i++) await expect(other.getByTestId(`attempt-map-${i}`)).toHaveClass(/bg-brand-subtle/)
    await other.getByTestId('attempt-map-1').click()
    await other.getByTestId('attempt-finish-early').click()
    await expect(other.getByTestId('attempt-confirm-message')).toHaveText(lang === 'fr' ? 'Vous avez répondu aux 6 questions.' : 'أجبت عن 6 أسئلة.')
    await other.getByTestId('attempt-confirm-submit').click()
    // Submitted: back on the class page, one attempt left.
    await expect(other.getByTestId(`student-quiz-${quiz.id}-facts`)).toContainText(lang === 'fr' ? 'Tentatives restantes : 1/2' : 'المحاولات المتبقية: 1/2')
    await expect(other.getByTestId(`student-quiz-${quiz.id}-start`)).toHaveText(lang === 'fr' ? 'Commencer' : 'ابدأ')
    // M3-T09: scored at once; the class releases grades by hand, so no score yet.
    await expect(other.getByTestId(`student-result-${quiz.id}-pending`)).toHaveText(lang === 'fr' ? 'Note pas encore publiée' : 'النقطة لم تُنشر بعد')
    await other.context().close()
  }
})
