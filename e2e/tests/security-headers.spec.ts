import { expect, test, type BrowserContext, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M8-T09: Trusted Types and the security headers. The site's CSP enforces
// `require-trusted-types-for 'script'` (nginx in production; `vite preview`
// serves the same Trusted Types directives for the local suite): the
// Markdown, the editor's preview and the quiz word bag must render without a
// single violation.

/** Records every CSP violation and every Trusted Types error of the context's pages. */
async function watchViolations(context: BrowserContext): Promise<string[]> {
  const seen: string[] = []
  await context.exposeFunction('__cspViolation', (v: string) => seen.push(v))
  await context.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (e) => {
      ;(window as unknown as { __cspViolation: (v: string) => void }).__cspViolation(`${e.effectiveDirective} ${e.sample} at ${e.sourceFile}:${e.lineNumber}`)
    })
  })
  context.on('console', (m) => {
    if (m.type() === 'error' && /Trusted ?Type|TrustedHTML|Content Security Policy/i.test(m.text())) seen.push(`console: ${m.text()}`)
  })
  context.on('weberror', (e) => {
    if (/TrustedHTML|Trusted ?Type/i.test(e.error().message)) seen.push(`error: ${e.error().message}`)
  })
  return seen
}

/** The page's document was served with Trusted Types enforced (else the check proves nothing). */
async function expectEnforced(page: Page, path: string) {
  const res = await page.goto(path)
  const csp = res!.headers()['content-security-policy'] ?? ''
  expect(csp).toContain("require-trusted-types-for 'script'")
  expect(csp).toMatch(/trusted-types sanitize-html dompurify pdfjs-worker(;|$)/)
}

const PROMPT = [
  'Complexité du **tri fusion** ? Voir [le cours](https://example.org/tri?x=1) et `n log n`.',
  '',
  '```js',
  'const tri = (t) => t.sort((a, b) => a - b) // <b>pas du HTML</b>',
  '```',
  '',
  '| n | coût |',
  '|---|---|',
  '| 8 | 24 |',
  '',
  '- [x] stable',
  '',
  '<img src=x onerror=alert(1)> <script>alert(2)</script>',
].join('\n')

test('Markdown, the editor and the quiz word bag render with no Trusted Types violation', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-trusted-types', 'E2E Trusted Types')
  await ensureSemester(page, orgId)

  // The professor: the question form's editor preview and word-bag preview.
  const profContext = await browser.newContext()
  const profSeen = await watchViolations(profContext)
  const prof = await profContext.newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `tt-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test TT')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo TT', language: 'fr' } })).json()) as { course: { id: string } }).course
  expect((await prof.request.put(`/app/courses/${course.id}/syllabus`, { data: { syllabus_md: PROMPT } })).status()).toBe(200)

  await expectEnforced(prof, `/workspace/${orgId}/courses/${course.id}`)
  await prof.getByTestId('course-tabs-tab-questions').click()
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-prompt').fill(PROMPT)
  const preview = prof.getByTestId('question-prompt-preview')
  await expect(preview.locator('strong')).toHaveText('tri fusion')
  await expect(preview.locator('code.hljs')).toContainText('const tri')
  await expect(preview.locator('table')).toBeVisible()
  await expect(preview).toContainText('<img src=x onerror=alert(1)>')
  await expect(preview.locator('img, script')).toHaveCount(0)
  await prof.getByTestId('question-kind-word_bag-option').click()
  await prof.getByTestId('question-prompt').fill('Le tri [[fusion]] est en O(n [[log]] n) ; **gras** [[1]].')
  await prof.getByTestId('question-distractors').fill('bulles, <b>tas</b>')
  await expect(prof.getByTestId('wordbag-blank-2')).toBeVisible()
  await prof.getByTestId('wordbag-bag').getByRole('button', { name: 'fusion', exact: true }).click()
  await expect(prof.getByTestId('wordbag-blank-1')).toHaveText('fusion')
  await prof.getByTestId('wordbag-bag').getByRole('button', { name: '<b>tas</b>', exact: true }).click()
  await expect(prof.getByTestId('wordbag-blank-2')).toHaveText('<b>tas</b>')
  await expect(prof.getByTestId('wordbag-text').locator('b')).toHaveCount(0)
  // The blank's button takes the tap: the word goes back to the bag.
  await prof.getByTestId('wordbag-blank-1').click()
  await expect(prof.getByTestId('wordbag-blank-1')).toHaveAttribute('data-word', '')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)

  // A quiz with a Markdown question and the word bag, for a student.
  const ids: string[] = []
  for (const body of [
    { kind: 'single', prompt_md: PROMPT, choices: [{ text: 'O(n)', correct: false }, { text: 'O(n log n)', correct: true }] },
    { kind: 'word_bag', prompt_md: 'Le tri [[fusion]] est en O(n [[log]] n).', distractors: ['bulles'] },
  ]) {
    const res = await prof.request.post(`/app/courses/${course.id}/questions`, { data: body })
    expect(res.status(), await res.text()).toBe(201)
    ids.push(((await res.json()) as { question: { id: string } }).question.id)
  }
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', {
    data: { title: 'L3 TT', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true },
  })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const quizzes = `/app/classes/${cls.id}/quizzes`
  const quiz = ((await (await prof.request.post(quizzes, { data: { title: 'Quiz TT' } })).json()) as { quiz: { id: string } }).quiz
  expect((await prof.request.put(`${quizzes}/${quiz.id}/items`, { data: { items: ids.map((id) => ({ question_id: id, points: 1 })) } })).status()).toBe(200)
  const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)
  const saved = await prof.request.put(`${quizzes}/${quiz.id}`, {
    data: {
      title: 'Quiz TT', category_id: null, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 1,
      scoring_policy: 'best', navigation: 'free', shuffle_questions: false, shuffle_choices: false, score_rounding: 0,
    },
  })
  expect(saved.status(), await saved.text()).toBe(200)
  expect((await prof.request.post(`${quizzes}/${quiz.id}/publish`)).status()).toBe(200)

  // The student: the syllabus (Markdown) on the class page, then the quiz.
  const studentContext = await browser.newContext()
  const studentSeen = await watchViolations(studentContext)
  const s = await studentContext.newPage()
  const email = `tt-student-${Date.now()}@e2e.test`
  await s.goto(`/join?code=${cls.join_code}`)
  await s.getByTestId('join-signup').click()
  await s.getByTestId('signup-name-first').fill('Amina')
  await s.getByTestId('signup-name-last').fill('TT')
  await s.getByTestId('signup-email').fill(email)
  await s.getByTestId('signup-password').fill('e2e-student-password')
  await s.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await s.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await s.getByTestId('verify-submit').click()
  await s.getByTestId('join-submit').click()
  await s.getByTestId('join-home').click()
  await expectEnforced(s, '/home')
  await s.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(s, 'course')
  await s.getByTestId('student-class-syllabus-title').click()
  const syllabus = s.getByTestId('student-class-syllabus-content')
  await expect(syllabus.locator('strong')).toHaveText('tri fusion')
  await expect(syllabus.locator('code.hljs')).toContainText('const tri')

  await openClassTab(s, 'quizzes')
  await s.getByTestId(`student-quiz-${quiz.id}-start`).click()
  await expect(s.getByTestId('attempt-question-title')).toBeVisible()
  await expect(s.getByTestId('attempt-question').locator('strong')).toHaveText('tri fusion')
  await s.getByTestId('attempt-next').click()
  await expect(s.getByTestId('attempt-question')).toHaveAttribute('data-kind', 'word_bag')
  for (const word of ['fusion', 'log']) {
    await s.locator('[data-testid^="attempt-answer-wordbag-word-"]', { hasText: new RegExp(`^${word}$`) }).click()
  }
  await expect(s.getByTestId('attempt-answer-wordbag-blank-1')).toHaveText('fusion')
  await expect(s.getByTestId('attempt-answer-wordbag-blank-2')).toHaveText('log')
  await expect(s.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')

  expect(profSeen).toEqual([])
  expect(studentSeen).toEqual([])

  // Enforced, not reported only: a string written to an HTML sink is refused.
  const probe = await s.evaluate(() => {
    try {
      document.createElement('div').innerHTML = '<b>x</b>'
      return 'written'
    } catch (e) {
      return e instanceof TypeError ? 'refused' : String(e)
    }
  })
  expect(probe).toBe('refused')
  await profContext.close()
  await studentContext.close()
})

test('every page carries the security headers', async ({ page }) => {
  const res = await page.goto('/login')
  const h = res!.headers()
  expect(h['content-security-policy']).toContain("require-trusted-types-for 'script'")
  // nginx only (production); vite preview serves the Trusted Types directives alone.
  if (h['strict-transport-security']) {
    expect(h['cross-origin-opener-policy']).toBe('same-origin-allow-popups')
    expect(h['cross-origin-resource-policy']).toBe('same-origin')
    expect(h['reporting-endpoints']).toBe('csp-endpoint="/public/reports"')
    expect(h['content-security-policy']).toContain('report-to csp-endpoint')
  }
})

test('logout clears the site storage but keeps the device keys', async ({ page }) => {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  // The session cookie: __Host- over https; over http, its plain name unless
  // the API runs with COOKIE_SECURE (E2E_COOKIE_SECURE=true make e2e-local).
  const session = (await page.context().cookies()).filter((c) => c.name === '__Host-kourassa_session' || c.name === 'kourassa_session')
  expect(session).toHaveLength(1)
  if (new URL(page.url()).protocol === 'https:') expect(session[0]!.name).toBe('__Host-kourassa_session')
  if (session[0]!.name.startsWith('__Host-')) expect(session[0]).toMatchObject({ secure: true, path: '/', httpOnly: true, sameSite: 'Lax' })

  await page.evaluate(() => {
    localStorage.setItem('kourassa-theme', 'dark')
    localStorage.setItem('kourassa-device', 'e2e-device-id-0001')
    localStorage.setItem('e2e-account-data', 'x')
    sessionStorage.setItem('e2e-account-session', 'y')
  })
  await page.getByTestId('admin-shell-topbar-user').click()
  const [logout] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/app/auth/logout')),
    page.getByTestId('admin-shell-topbar-user-logout').click(),
  ])
  expect(logout.status()).toBe(204)
  await expect(page.getByTestId('login-form')).toBeVisible()
  const left = await page.evaluate(() => ({
    theme: localStorage.getItem('kourassa-theme'),
    device: localStorage.getItem('kourassa-device'),
    account: localStorage.getItem('e2e-account-data'),
    session: sessionStorage.getItem('e2e-account-session'),
  }))
  expect(left).toEqual({ theme: 'dark', device: 'e2e-device-id-0001', account: null, session: null })
  expect((await page.context().cookies()).map((c) => c.name).filter((n) => n.endsWith('kourassa_session'))).toEqual([])
  // The browser consumes the header; the API client sees it.
  const again = await page.request.post('/app/auth/logout')
  expect(again.headers()['clear-site-data']).toBe('"cache", "storage"')
})
