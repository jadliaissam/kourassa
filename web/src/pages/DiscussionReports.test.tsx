import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ChatReport, ReportDecision, ReportReview } from '../app/chat-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { zonedDayStart } from '../i18n/format'
import { shortName } from '../app/chat-reports-api'
import { stubDesktopViewport } from '../test/viewport'

// The columns of the Discussion are the desktop layout; the phone flow has its own tests (DiscussionPhone.test.tsx).
stubDesktopViewport()

// The reports review (UX3-T06): tabs with counts, cards with kind, the review
// (reporter and note for the owner only, the message in context, the author's
// history and semester), every decision and its refusals, the recent
// decisions, a read-only class.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CH = 'ch1'
const CLASS = {
  id: 'k1',
  title: 'L3 Info',
  course_id: 'c1',
  semester_id: 's1',
  course_title: 'Algo',
  semester_label: 'S1',
  join_code: 'ABCD2345',
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: 'manual',
  archived_at: null as string | null,
  purge_at: null,
  created_at: '',
  updated_at: '',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
  chat_class_enabled: true,
}

const msg = (id: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: CH,
  sender: { id: 'acc-h', name: 'Hamza Mouline', role: 'student' },
  mine: false,
  body: `Texte ${id}`,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

const report = (id: string, message: ChatMessage, over: Partial<ChatReport> = {}): ChatReport => ({
  id,
  message,
  reporter: { id: 'acc-a', name: 'Salma Bennani' },
  reason: 'Ce n’est pas la première fois.',
  details: 'Ce n’est pas la première fois.',
  kind: 'disrespectful',
  created_at: '2026-11-16T10:30:00Z',
  handled_at: null,
  decision: null,
  ...over,
})

const DEC = (kind: ReportDecision['kind'], over: Partial<ReportDecision> = {}): ReportDecision => ({ kind, warned: false, mute_until: null, at: '2026-11-17T09:00:00Z', ...over })

interface Setup {
  reports?: ChatReport[]
  archived?: boolean
  account?: Account
  author?: ReportReview['author']
  history?: ReportReview['history']
  decide?: (body: Record<string, unknown>) => Response
  reviewFails?: boolean
  decisions?: { decisions: unknown[]; more: boolean }[]
}

function professor({ reports = [], archived = false, account = PROF, author = { member_id: 'mem-h', name: 'Hamza Mouline' }, history = [], decide, reviewFails = false, decisions = [{ decisions: [], more: false }] }: Setup = {}) {
  const st = { reports, decided: [] as Record<string, unknown>[], decisionPages: 0 }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k1/chat': () =>
        json(200, { chat: { class_enabled: true, dm_enabled: true, read_only: archived ? 'class_archived' : '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: !archived }] } }),
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [], more: false }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [], more: false }),
      'GET /app/classes/k1/members': () => json(200, { members: [], next: '' }),
      'GET /app/classes/k1/chat/reports': (_init, url) => {
        const status = url.searchParams.get('status')
        const rows = st.reports.filter((r) => (status === 'handled') === (r.handled_at !== null))
        return json(200, {
          reports: rows,
          more: false,
          counts: { open: st.reports.filter((r) => r.handled_at === null).length, handled: st.reports.filter((r) => r.handled_at !== null).length },
        })
      },
      'GET /app/classes/k1/chat/reports/*': (_init, url) => {
        const r = st.reports.find((x) => x.id === url.pathname.split('/').at(-1))
        if (!r || reviewFails) return apiError(r ? 500 : 404, r ? 'internal' : 'not_found')
        const review: ReportReview = {
          report: r,
          author: r.message.sender ? author : null,
          stats: author && { semester: 'S1 2026-2027', since: '', until: '', messages: 40, reports: 3, deleted: 1, muted: 0, warned: 1, dismissed: 1 },
          history,
          context: {
            messages: [msg('m3', { body: 'Après' }), r.message, msg('m1', { body: 'Avant', sender: { id: 'acc-s', name: 'Salma Bennani', role: 'student' } })],
            more: false,
            more_after: false,
            target: r.message.id,
          },
        }
        return json(200, review)
      },
      'POST /app/classes/k1/chat/reports/*/decision': (init, url) => {
        const body = JSON.parse(String(init!.body)) as Record<string, unknown>
        st.decided.push(body)
        if (decide) {
          const res = decide(body)
          if (!res.ok) return res
        }
        const id = url.pathname.split('/').at(-2)!
        const kind = body.decision as ReportDecision['kind']
        const decision = DEC(kind, { warned: kind === 'warn' || body.warn !== undefined, mute_until: (body.mute_until as string | undefined) ?? null })
        st.reports = st.reports.map((r) => (r.id === id ? { ...r, handled_at: decision.at, decision } : r))
        return json(200, { report: { id, handled_at: decision.at, decision } })
      },
      'GET /app/classes/k1/chat/decisions': () => json(200, decisions[Math.min(st.decisionPages++, decisions.length - 1)]),
    },
  })
  return { ...api, st }
}

const open = (id: string, over: Partial<ChatReport> = {}, m: Partial<ChatMessage> = {}) => report(id, msg(`m-${id}`, m), over)
const URL_ = '/workspace/org-a/classes/k1?tab=discussion&chat=reports'

test('tabs with their counts, a card per report with its kind and message; every element has a testid', async () => {
  const { container } = renderReports({
    reports: [open('r1'), open('r2', {}, { sender: { id: 'acc-i', name: 'Imane Kettani', role: 'student' }, body: '' , deleted: { at: '', by: 'professor' } }), open('r3', { handled_at: '2026-11-17T09:00:00Z', decision: DEC('dismiss') })],
  })
  expect(await screen.findByTestId('class-reports-row-r1-body')).toHaveTextContent('Texte m-r1')
  expect(screen.getByTestId('class-reports-filter-open')).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByTestId('class-reports-filter-open-count')).toHaveTextContent('2')
  expect(screen.getByTestId('class-reports-filter-handled-count')).toHaveTextContent('1')
  expect(screen.getByTestId('class-reports-row-r1-kind')).toHaveTextContent('Propos irrespectueux')
  expect(screen.getByTestId('class-reports-row-r1-sender')).toHaveTextContent('Hamza Mouline')
  // A tombstone shows no text.
  expect(screen.getByTestId('class-reports-row-r2-tombstone')).toHaveTextContent('Message supprimé')
  expect(screen.queryByTestId('class-reports-row-r2-body')).not.toBeInTheDocument()
  await screen.findByTestId('class-report-review-form')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('class-reports-filter-handled'))
  expect(await screen.findByTestId('class-reports-row-r3-handled')).toBeInTheDocument()
  expect(await screen.findByTestId('class-report-review-decided-kind')).toHaveTextContent('Sans suite')
  expect(screen.queryByTestId('class-report-review-form')).not.toBeInTheDocument()
})

function renderReports(setup: Setup, url = URL_) {
  const api = professor(setup)
  return { ...api, ...renderApp(url) }
}

test('the review shows the reporter and his note to the owner, the author’s history and semester, and the message in context', async () => {
  renderReports({
    reports: [open('r1'), open('r4', {}, { id: 'm-r1' })],
    history: [{ id: 'old', kind: 'spam', created_at: '2026-10-01T10:00:00Z', handled_at: '2026-10-02T10:00:00Z', decision: DEC('delete'), message_id: 'x' }],
  })
  expect(await screen.findByTestId('class-report-review-fact-kind-value')).toHaveTextContent('Propos irrespectueux')
  expect(screen.getByTestId('class-report-review-fact-reporters-value')).toHaveTextContent('Salma B.')
  expect(screen.getByTestId('class-report-review-note')).toHaveTextContent('Note de Salma : « Ce n’est pas la première fois. »')
  expect(await screen.findByTestId('class-report-review-fact-history-value')).toHaveTextContent('1 autre signalement')
  // The reported message is marked among its neighbours (oldest first).
  const ctx = await screen.findByTestId('class-report-review-ctx-m-r1')
  expect(ctx).toHaveAttribute('data-reported', 'true')
  expect(screen.getByTestId('class-report-review-ctx-m1-body')).toHaveTextContent('Avant')
  expect(screen.getByTestId('class-report-review-ctx-m3-body')).toHaveTextContent('Après')
  expect(screen.getByTestId('class-report-aside-author-name')).toHaveTextContent('Hamza Mouline')
  expect(screen.getByTestId('class-report-aside-stat-reports-value')).toHaveTextContent('3')
  expect(screen.getByTestId('class-report-aside-stat-handled-value')).toHaveTextContent('3')
  expect(screen.getByTestId('class-report-aside-history-old-decision')).toHaveTextContent('Supprimé')
})

test('the message’s date is in the org’s zone', async () => {
  const api = professor({ reports: [open('r1')] })
  inZone(api, 'Asia/Tokyo')
  renderApp(URL_)
  // 10:00 UTC is 19:00 in Tokyo.
  expect(await screen.findByTestId('class-report-review-sub')).toHaveTextContent('19:00')
})

test('"Supprimer le message" asks first, then sends the decision', async () => {
  const { st } = renderReports({ reports: [open('r1'), open('r2')] })
  await screen.findByTestId('class-report-review-form')
  expect(screen.getByTestId('class-report-review-decision-delete')).toBeChecked()
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  expect(await screen.findByTestId('class-report-review-confirm-text')).toHaveTextContent('Hamza Mouline')
  expect(st.decided).toEqual([])
  fireEvent.click(screen.getByTestId('class-report-review-confirm-cancel'))
  await waitFor(() => expect(screen.queryByTestId('class-report-review-confirm-text')).not.toBeInTheDocument())
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  fireEvent.click(await screen.findByTestId('class-report-review-confirm-apply'))
  await waitFor(() => expect(st.decided).toEqual([{ decision: 'delete' }]))
  expect(await screen.findByText('Message supprimé.')).toBeInTheDocument()
  // The report left "À traiter": the next one is under review.
  await waitFor(() => expect(screen.queryByTestId('class-reports-row-r1')).not.toBeInTheDocument())
  expect(screen.getByTestId('class-reports-row-r2')).toBeInTheDocument()
})

test('"Classer sans suite" is sent at once', async () => {
  const { st } = renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toEqual([{ decision: 'dismiss' }]))
  expect(await screen.findByText('Signalement classé sans suite.')).toBeInTheDocument()
  expect(await screen.findByTestId('class-reports-empty')).toBeInTheDocument()
})

test('"Avertir en privé": the text is pre-filled, editable, and sent as written', async () => {
  const { st } = renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-warn'))
  const text = screen.getByTestId('class-report-review-warn-text')
  expect((text as HTMLTextAreaElement).value).toContain('Bonjour Hamza')
  expect((text as HTMLTextAreaElement).value).toContain('« Texte m-r1 »')
  // The "also warn" box is only for the other decisions.
  expect(screen.queryByTestId('class-report-review-also-warn')).not.toBeInTheDocument()
  fireEvent.change(text, { target: { value: 'Merci de rester courtois.' } })
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toEqual([{ decision: 'warn', warn: { text: 'Merci de rester courtois.' } }]))
  expect(await screen.findByText('Avertissement envoyé en privé.')).toBeInTheDocument()
})

test('an empty warning cannot be sent', async () => {
  renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-warn'))
  fireEvent.change(screen.getByTestId('class-report-review-warn-text'), { target: { value: '   ' } })
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
})

test('"Lecture seule": 24 h and 7 days are instants from now; a chosen day ends with that day in the org’s zone; the applied end is told', async () => {
  const { st } = renderReports({ reports: [open('r1'), open('r2'), open('r3')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-mute'))
  expect(screen.getByTestId('class-report-review-mute-hint')).toHaveTextContent('jamais raccourcie')
  const before = Date.now()
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toHaveLength(1))
  const h24 = Date.parse(st.decided[0]!.mute_until as string) - before
  expect(h24).toBeGreaterThan(24 * 3600_000 - 5000)
  expect(h24).toBeLessThan(24 * 3600_000 + 5000)
  expect(await screen.findByText(/^Lecture seule jusqu’au /)).toBeInTheDocument()

  // The next report: 7 days.
  await waitFor(() => expect(screen.getByTestId('class-reports-row-r2')).toBeInTheDocument())
  fireEvent.click(await screen.findByTestId('class-report-review-decision-mute'))
  fireEvent.click(screen.getByTestId('class-report-review-mute-choice-d7'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toHaveLength(2))
  const d7 = Date.parse(st.decided[1]!.mute_until as string) - Date.now()
  expect(d7).toBeGreaterThan(7 * 24 * 3600_000 - 10_000)
  expect(d7).toBeLessThan(7 * 24 * 3600_000 + 10_000)

  // The third: a day, which ends at the next midnight of the org's zone (Casablanca, UTC+0 since Sep 2026).
  await waitFor(() => expect(screen.getByTestId('class-reports-row-r3')).toBeInTheDocument())
  fireEvent.click(await screen.findByTestId('class-report-review-decision-mute'))
  fireEvent.click(screen.getByTestId('class-report-review-mute-choice-date'))
  // No day yet: nothing to send.
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
  const day = new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 10)
  fireEvent.change(screen.getByTestId('class-report-review-mute-day'), { target: { value: day } })
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toHaveLength(3))
  const until = new Date(st.decided[2]!.mute_until as string)
  expect(until.getTime()).toBeGreaterThan(Date.now() + 3 * 86_400_000)
  // The next midnight of the org's zone, whatever offset it has (Morocco is on UTC+0 since 20 Sep 2026).
  expect(until.getTime()).toBe(zonedDayStart(day, 'Africa/Casablanca', 1)!.getTime())
})

test('a past day is refused before sending', async () => {
  renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-mute'))
  fireEvent.click(screen.getByTestId('class-report-review-mute-choice-date'))
  fireEvent.change(screen.getByTestId('class-report-review-mute-day'), { target: { value: '2020-01-01' } })
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
  expect(screen.getByTestId('class-report-review-mute-day-error')).toHaveTextContent('date future')
})

test('"Prévenir aussi l’auteur" goes with another decision', async () => {
  const { st } = renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-also-warn'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toHaveLength(1))
  expect(st.decided[0]).toMatchObject({ decision: 'dismiss', warn: { text: expect.stringContaining('Bonjour Hamza') } })
})

test.each([
  ['invalid_until', 400, 'Choisissez une date future'],
  ['already_handled', 409, 'Ce signalement a déjà été traité.'],
  ['chat_disabled', 403, 'Les messages privés sont désactivés'],
  ['author_unavailable', 409, 'L’auteur n’est plus membre actif'],
  ['invalid_decision', 400, 'Cette décision n’est pas possible'],
])('the refusal %s is told in the review, and the report stays open', async (code, status, text) => {
  const { st } = renderReports({ reports: [open('r1')], decide: () => apiError(status, code) })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  expect(await screen.findByTestId('class-report-review-error')).toHaveTextContent(text)
  expect(st.decided).toHaveLength(1)
  expect(screen.getByTestId('class-report-review-form')).toBeInTheDocument()
})

test('an author who is gone: mute and warn are off, delete and dismiss stay', async () => {
  renderReports({ reports: [open('r1')], author: null })
  expect(await screen.findByTestId('class-report-review-author-gone')).toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-decision-mute')).toBeDisabled()
  expect(screen.getByTestId('class-report-review-decision-warn')).toBeDisabled()
  expect(screen.getByTestId('class-report-review-decision-delete')).toBeEnabled()
  expect(screen.getByTestId('class-report-review-decision-dismiss')).toBeEnabled()
  expect(screen.queryByTestId('class-report-review-also-warn')).not.toBeInTheDocument()
  expect(await screen.findByTestId('class-report-aside-gone')).toBeInTheDocument()
})

test('a read-only class: the reports read, no decision can be taken', async () => {
  renderReports({ reports: [open('r1')], archived: true })
  expect(await screen.findByTestId('class-report-review-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
  for (const k of ['delete', 'warn', 'mute', 'dismiss']) expect(screen.getByTestId(`class-report-review-decision-${k}`)).toBeDisabled()
  expect(screen.getByTestId('class-reports-row-r1-body')).toBeInTheDocument()
})

test('an impersonation reads the same and decides nothing', async () => {
  renderReports({ reports: [open('r1')], account: { ...PROF, impersonator_id: 'admin-1' } })
  expect(await screen.findByTestId('class-report-review-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
})

test('recent decisions: the next page is asked with a URL-encoded keyset cursor', async () => {
  const row = (id: string, at: string) => ({ report_id: id, message_id: 'm', kind: 'spam', decision: DEC('delete', { at }), decided_by: 'p', author: { member_id: 'mem-o', name: 'Omar Berrada' } })
  const { calls } = renderReports({
    reports: [open('r1')],
    decisions: [
      { decisions: [row('d2', '2026-11-12T10:00:00+01:00')], more: true },
      { decisions: [{ ...row('d1', '2026-11-11T10:00:00Z'), decision: DEC('dismiss', { at: '2026-11-11T10:00:00Z' }), kind: 'other' }], more: false },
    ],
  })
  expect(await screen.findByTestId('class-report-aside-recent-d2-badge')).toHaveTextContent('Supprimé')
  expect(screen.getByTestId('class-report-aside-recent-d2-text')).toHaveTextContent('Message de Omar B. · Spam')
  fireEvent.click(screen.getByTestId('class-report-aside-recent-more'))
  expect(await screen.findByTestId('class-report-aside-recent-d1-badge')).toHaveTextContent('Sans suite')
  const asked = calls('GET /app/classes/k1/chat/decisions').map(([u]) => String(u))
  expect(asked[0]).toContain('limit=10')
  // `+` and `:` of the timestamp are encoded; the id follows.
  expect(asked[1]).toContain('before_at=2026-11-12T10%3A00%3A00%2B01%3A00')
  expect(asked[1]).toContain('before=d2')
  expect(screen.queryByTestId('class-report-aside-recent-more')).not.toBeInTheDocument()
})

test('"Plus tard" moves to the next report; "Retour" leaves the review', async () => {
  renderReports({ reports: [open('r1'), open('r2')] })
  await screen.findByTestId('class-report-review-form')
  expect(screen.getByTestId('class-reports-row-r1-open')).toHaveAttribute('aria-current', 'true')
  fireEvent.click(screen.getByTestId('class-report-review-later'))
  await waitFor(() => expect(screen.getByTestId('class-reports-row-r2-open')).toHaveAttribute('aria-current', 'true'))
  fireEvent.click(screen.getByTestId('class-reports-back'))
  expect(await screen.findByTestId('class-discussion-list')).toBeInTheDocument()
  expect(screen.queryByTestId('class-reports')).not.toBeInTheDocument()
})

test('the bell’s link opens the open reports again, whatever tab was picked', async () => {
  const { app } = renderReports({ reports: [open('r1'), open('r3', { handled_at: '2026-11-17T09:00:00Z', decision: DEC('dismiss') })] })
  await screen.findByTestId('class-reports-row-r1-body')
  fireEvent.click(screen.getByTestId('class-reports-filter-handled'))
  await screen.findByTestId('class-reports-row-r3-handled')
  await act(() => app.router.navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k1' }, search: { tab: 'discussion', chat: 'reports' }, state: { bell: 'n1:2' } }))
  await waitFor(() => expect(screen.getByTestId('class-reports-filter-open')).toHaveAttribute('aria-selected', 'true'))
  expect(await screen.findByTestId('class-reports-row-r1-body')).toBeInTheDocument()
})

test('"Examiner" in the details opens the review; "Voir dans la conversation" goes to the message', async () => {
  const api = professor({ reports: [open('r1')] })
  void api
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  expect(await screen.findByTestId('class-report-review')).toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('class-report-review-jump'))
  expect(await screen.findByTestId('class-discussion-list')).toBeInTheDocument()
  expect(screen.queryByTestId('class-report-review')).not.toBeInTheDocument()
  // The jump found no such message in the (empty) log.
  expect(await screen.findByTestId('class-chat-focus-missing')).toBeInTheDocument()
})

test('shortName writes "Salma B."', () => {
  expect(shortName('Salma Bennani')).toBe('Salma B.')
  expect(shortName('Hamza')).toBe('Hamza')
  expect(shortName('Jean de la Fontaine')).toBe('Jean F.')
  expect(within(document.body).queryByText('x')).toBeNull()
})

test('a refusal stays visible as a toast even when the re-read moves the report and remounts the form', async () => {
  const refuse = { fn: (): Response => apiError(500, 'internal') }
  const { st } = renderReports({ reports: [open('r1')], decide: () => refuse.fn() })
  refuse.fn = () => {
    st.reports = st.reports.map((r) => ({ ...r, handled_at: '2026-11-17T09:00:00Z', decision: DEC('dismiss') }))
    return apiError(409, 'already_handled')
  }
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  expect(await screen.findByText('Ce signalement a déjà été traité.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('class-report-review-form')).not.toBeInTheDocument())
  // Still there once the form is gone.
  expect(screen.getByText('Ce signalement a déjà été traité.')).toBeInTheDocument()
})

test('a mute end beyond a year, or in the past, is refused on the client', async () => {
  renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  fireEvent.click(screen.getByTestId('class-report-review-decision-mute'))
  fireEvent.click(screen.getByTestId('class-report-review-mute-choice-date'))
  const far = new Date(Date.now() + 400 * 86_400_000).toISOString().slice(0, 10)
  fireEvent.change(screen.getByTestId('class-report-review-mute-day'), { target: { value: far } })
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
  const near = new Date(Date.now() + 30 * 86_400_000).toISOString().slice(0, 10)
  fireEvent.change(screen.getByTestId('class-report-review-mute-day'), { target: { value: near } })
  expect(screen.getByTestId('class-report-review-apply')).toBeEnabled()
})

test('when the review cannot be read, delete and dismiss still work; mute and warn wait for it', async () => {
  const { st } = renderReports({ reports: [open('r1')], reviewFails: true })
  await screen.findByTestId('class-report-review-form')
  await waitFor(() => expect(screen.getByTestId('class-report-review-fact-history-value')).not.toHaveTextContent('…'))
  expect(screen.getByTestId('class-report-review-decision-delete')).toBeEnabled()
  expect(screen.getByTestId('class-report-review-decision-dismiss')).toBeEnabled()
  expect(screen.getByTestId('class-report-review-decision-mute')).toBeDisabled()
  expect(screen.getByTestId('class-report-review-decision-warn')).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  expect(screen.getByTestId('class-report-review-apply')).toBeEnabled()
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(st.decided).toEqual([{ decision: 'dismiss' }]))
})

test('a decision reads again the report lists, the members, the member’s details, and only the channels it touched', async () => {
  const { app } = renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  const spy = vi.spyOn(app.queryClient, 'invalidateQueries')
  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(spy.mock.calls.length).toBeGreaterThan(3))
  const keys = spy.mock.calls.map(([f]) => JSON.stringify((f as { queryKey: unknown }).queryKey))
  expect(keys).toContain('["classes","member","k1"]')
  expect(keys).toContain('["classes","members","k1"]')
  expect(keys).toContain('["chat","messages","ch1"]')
  // Not every channel's log.
  expect(keys).not.toContain('["chat","messages"]')
})

test('copy as drawn: the mute card says its duration, a preview is quoted, tabs are a tab panel', async () => {
  renderReports({ reports: [open('r1')] })
  await screen.findByTestId('class-report-review-form')
  expect(screen.getByTestId('class-reports-row-r1-body')).toHaveTextContent('« Texte m-r1 »')
  expect(screen.getByTestId('class-reports-hint')).toHaveTextContent('Les signaleurs restent anonymes pour la classe.')
  expect(screen.getByTestId('class-report-review-decision-mute-title')).toHaveTextContent('Lecture seule 24 h')
  fireEvent.click(screen.getByTestId('class-report-review-decision-mute'))
  fireEvent.click(screen.getByTestId('class-report-review-mute-choice-d7'))
  expect(screen.getByTestId('class-report-review-decision-mute-title')).toHaveTextContent('Lecture seule 7 jours')
  expect(screen.getByTestId('class-reports-filter-open')).toHaveAttribute('aria-controls', 'class-reports-panel')
  expect(screen.getByTestId('class-reports-body')).toHaveAttribute('role', 'tabpanel')
})

test('the author’s history in the aside leaves out the report under review', async () => {
  renderReports({
    reports: [open('r1')],
    history: [
      { id: 'r1', kind: 'disrespectful', created_at: '2026-11-16T10:30:00Z', handled_at: null, decision: null, message_id: 'm-r1' },
      { id: 'old', kind: 'spam', created_at: '2026-10-01T10:00:00Z', handled_at: '2026-10-02T10:00:00Z', decision: DEC('delete'), message_id: 'x' },
    ],
  })
  await screen.findByTestId('class-report-aside-history-old')
  expect(screen.queryByTestId('class-report-aside-history-r1')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-fact-history-value')).toHaveTextContent('1 autre signalement')
})

test('"Retour" gives the focus back to the control that opened the review', async () => {
  renderReports({ reports: [open('r1')] }, '/workspace/org-a/classes/k1?tab=discussion')
  const examine = await screen.findByTestId('class-discussion-reports-examine')
  examine.focus()
  fireEvent.click(examine)
  fireEvent.click(await screen.findByTestId('class-reports-back'))
  await waitFor(() => expect(screen.getByTestId('class-discussion-reports-examine')).toHaveFocus())
})
