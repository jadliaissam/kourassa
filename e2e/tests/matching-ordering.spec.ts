import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M10-T02b: matching and ordering questions, end to end. The professor writes
// one of each in the bank (partial credit on by default), publishes a quiz of
// them; two students (French, Arabic) answer on a 360 px phone without
// horizontal scroll or layout shift, the answers are saved and found on a
// second device, the attempt is scored with partial credit and the review in
// the "key" mode shows the right pairs and order.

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

// The right order, in Arabic on purpose.
const ORDER = ['اقرأ الموضوع', 'اكتب المسودة', 'راجع النص', 'انشر المقال']

async function student(browser: Browser, code: string, name: string): Promise<{ page: Page; email: string }> {
  const page = await (await browser.newContext(PHONE)).newPage()
  await page.addInitScript(clsProbe)
  const email = `mo-${unique()}@e2e.test`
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

/** The select of a premise, by the premise's text (its label). */
const selectOf = (page: Page, premise: string) => page.getByLabel(premise, { exact: true })

async function pick(page: Page, premise: string, response: string) {
  const select = selectOf(page, premise)
  const value = await select.locator('option', { hasText: response }).first().getAttribute('value')
  await select.selectOption(value!)
}

/** Moves the items, with the buttons, until they stand in `target` order. */
async function arrange(page: Page, target: string[]) {
  const texts = () => page.locator('[data-testid^="answer-order-"][data-testid$="-text"]').allTextContents()
  let moved = false
  for (let i = 0; i < target.length; i++) {
    let at = (await texts()).indexOf(target[i]!)
    while (at > i) {
      await page.getByTestId(`answer-order-${at}-up`).click()
      moved = true
      at--
      await expect.poll(async () => (await texts())[at]).toBe(target[i])
    }
  }
  // The shuffle may already show the target (nothing to move, so nothing answered): swap the first two and back.
  if (!moved) {
    await page.getByTestId('answer-order-0-down').click()
    await arrange(page, target)
  }
}

async function answerAll(page: Page) {
  // Matching: two right, one wrong (Alger with Libye).
  await expect(page.getByTestId('attempt-question')).toHaveAttribute('data-kind', /matching|ordering/)
  const kinds: string[] = []
  for (let i = 0; i < 2; i++) {
    const kind = (await page.getByTestId('attempt-question').getAttribute('data-kind'))!
    kinds.push(kind)
    if (kind === 'matching') {
      // One select per premise on a phone, "—" first.
      await expect(page.locator('[data-testid^="answer-match-"][data-testid$="-select"]')).toHaveCount(3)
      await expect(selectOf(page, 'Rabat').locator('option').first()).toHaveText('—')
      await pick(page, 'Rabat', 'Maroc')
      await pick(page, 'Tunis', 'Tunisie')
      await pick(page, 'Alger', 'Libye')
      // A response taken twice is marked, and still allowed.
      await expect(selectOf(page, 'Rabat').locator('option', { hasText: 'Libye' })).toContainText(/\(.+\)/)
    } else {
      // Never shown solved; untouched means unanswered.
      await expect(page.getByTestId('answer-order-status')).toContainText(/Pas encore classé|لم يُرتَّب/)
      const shown = await page.locator('[data-testid^="answer-order-"][data-testid$="-text"]').allTextContents()
      expect(shown).not.toEqual(ORDER)
      // First, second, fourth, third: one neighbouring pair of three stands.
      await arrange(page, [ORDER[0]!, ORDER[1]!, ORDER[3]!, ORDER[2]!])
      await expect(page.getByTestId('answer-order-live')).not.toHaveText('')
    }
    expect(await overflow(page)).toBe(0)
    await expect(page.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
    if (i === 0) await page.getByTestId('attempt-next').click()
  }
  expect(kinds.sort()).toEqual(['matching', 'ordering'])
}

test('matching and ordering: written in the bank, answered on a phone in French and Arabic, scored with partial credit, reviewed with the key', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(240_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-mo', 'E2E Matching Ordering')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `mo-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test MO')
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

  // The bank: a matching question (extra answer, partial credit left on) and an ordering one.
  await prof.goto(`/workspace/${orgId}/courses/${course.id}/questions/new`)
  await prof.getByTestId('question-kind-matching-option').click()
  await expect(prof.getByTestId('question-partial')).toBeChecked()
  await prof.getByTestId('question-prompt').fill('Associez chaque capitale à son pays.')
  const pairs: [string, string][] = [['Rabat', 'Maroc'], ['Tunis', 'Tunisie'], ['Alger', 'Algérie']]
  for (const [i, [premise, response]] of pairs.entries()) {
    if (i >= 2) await prof.getByTestId('question-pair-add').click()
    await prof.getByTestId(`question-pair-${i}-premise`).fill(premise)
    await prof.getByTestId(`question-pair-${i}-response`).fill(response)
  }
  await prof.getByTestId('question-pair-extra').fill('Libye')
  // The student preview answers like the student, and scores.
  await prof.getByTestId('preview-match-0-select').selectOption({ label: 'Maroc' })
  await expect(prof.getByTestId('question-matching-preview-score')).toContainText('1 / 3')
  await prof.getByTestId('question-points').fill('3')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)

  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind-ordering-option').click()
  await expect(prof.getByTestId('question-partial')).toBeChecked()
  await prof.getByTestId('question-prompt').fill('Remettez les étapes de rédaction dans l’ordre.')
  for (const [i, text] of ORDER.entries()) {
    if (i >= 3) await prof.getByTestId('question-item-add').click()
    await prof.getByTestId(`question-item-${i}-text`).fill(text)
  }
  // The preview starts scrambled and counts nothing before the first move.
  await expect(prof.getByTestId('question-ordering-preview-score')).toHaveCount(0)
  await prof.getByTestId('preview-order-0-down').click()
  await expect(prof.getByTestId('question-ordering-preview-score')).toContainText('/ 3')
  await prof.getByTestId('question-points').fill('3')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(2)
  // The bank's type filter and labels.
  await prof.getByTestId('bank-kind-matching').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-kind"]')).toHaveText(['Appariement'])
  await prof.getByTestId('bank-kind-ordering').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-kind"]')).toHaveText(['Ordre'])

  const bank = (await (await prof.request.get(`/app/courses/${course.id}/questions`)).json()) as { questions: { id: string; kind: string }[] }
  const ids = bank.questions.map((q) => q.id)
  expect(ids).toHaveLength(2)
  // Partial credit was sent explicitly (the server reads an absent value as false).
  for (const id of ids) {
    const q = ((await (await prof.request.get(`/app/courses/${course.id}/questions/${id}`)).json()) as { question: { partial_credit: boolean } }).question
    expect(q.partial_credit).toBe(true)
  }

  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (await post<{ class: { id: string; join_code: string } }>('/app/classes', { title: 'L3 Géo', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true })).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Quiz', weight: 1 })).categories[0]!.id
  const quizzes = `${root}/quizzes`
  const quiz = (await post<{ quiz: { id: string } }>(quizzes, { title: 'Quiz cartes' })).quiz.id
  await put(`${quizzes}/${quiz}/items`, { items: ids.map((id) => ({ question_id: id, points: 3 })) })
  await put(`${quizzes}/${quiz}`, {
    title: 'Quiz cartes', category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 1,
    scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
  })
  await post(`${quizzes}/${quiz}/publish`, {})
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz}`)
  // An open quiz is its results screen (UX8-T04): the correction is in its "Réglages" tab.
  await prof.getByTestId('qres-tabs-tab-settings').click()
  await prof.getByTestId('quiz-review-settings-mode-key-option').click()
  await expect.poll(async () => ((await (await prof.request.get(`${quizzes}/${quiz}`)).json()) as { quiz: { review_mode: string } }).quiz.review_mode).toBe('key')

  const done: { email: string; lang: 'fr' | 'ar' }[] = []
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
    await answerAll(s)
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
    await expect(other.getByTestId('attempt-map-1')).toHaveClass(/bg-brand-subtle/)
    await expect(other.getByTestId('attempt-map-2')).toHaveClass(/bg-brand-subtle/)
    for (let i = 0; i < 2; i++) {
      const kind = await other.getByTestId('attempt-question').getAttribute('data-kind')
      if (kind === 'matching') {
        expect(await selectOf(other, 'Rabat').locator('option:checked').textContent()).toContain('Maroc')
        expect(await selectOf(other, 'Alger').locator('option:checked').textContent()).toContain('Libye')
      } else {
        await expect(other.getByTestId('answer-order-status')).toContainText(/enregistré|حفظ/)
        expect(await other.locator('[data-testid^="answer-order-"][data-testid$="-text"]').allTextContents()).toEqual([ORDER[0], ORDER[1], ORDER[3], ORDER[2]])
      }
      if (i === 0) await other.getByTestId('attempt-next').click()
    }
    await other.getByTestId('attempt-finish').click()
    await other.getByTestId('attempt-confirm-submit').click()
    await expect(other.getByTestId(`student-result-${quiz}-pending`)).toBeVisible()
    await other.context().close()
    done.push({ email, lang })
  }

  // Scored: 2 of 3 pairs (2 / 3 pts) and 1 of 3 neighbouring pairs (1 / 3 pts) make 10 / 20.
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
    const cards = s.locator('[data-testid^="quiz-review-attempt-1-q-"]')
    await expect(cards.locator('[data-testid$="-earned"]')).toHaveCount(2)
    // The key mode: each pair marked, the right response beside the wrong one.
    const marks = s.locator('[data-testid$="-match-0-mark"], [data-testid$="-match-1-mark"], [data-testid$="-match-2-mark"]')
    await expect(marks).toHaveCount(3)
    // The premises are shuffled in an attempt: find Alger's row by its text.
    const alger = s.locator('[data-testid$="-matches"] > li').filter({ hasText: 'Alger' })
    await expect(alger.locator('[data-testid$="-given"]')).toContainText('Libye')
    await expect(alger.locator('[data-testid$="-key-text"]')).toHaveText('Algérie')
    // The order given and the right one.
    await expect(s.locator('[data-testid$="-order-given-2-text"]')).toContainText(ORDER[3]!)
    await expect(s.locator('[data-testid$="-order-key-2-text"]')).toContainText(ORDER[2]!)
    if (lang === 'fr') {
      // The marks follow the scoring's neighbouring pairs: given order 1, 2, 4, 3 keeps the first pair only.
      await expect(s.locator('[data-testid$="-order-given-0-mark"]')).toHaveCount(0)
      await expect(s.locator('[data-testid$="-order-given-1-mark"]')).toContainText('Suit bien le précédent')
      await expect(s.locator('[data-testid$="-order-given-2-mark"]')).toContainText('Ne suit pas le précédent')
      await expect(s.locator('[data-testid$="-match-0-mark"]')).toContainText(/Juste|Faux/)
      // The questions are shuffled: compare as a set.
      const earned = (await cards.locator('[data-testid$="-earned"]').allInnerTexts()).map((x) => x.replace(/\s+/g, ' ').trim()).sort()
      expect(earned).toEqual(['1 / 3 pts', '2 / 3 pts'])
    }
    expect(await overflow(s)).toBe(0)
    await s.context().close()
  }
})
