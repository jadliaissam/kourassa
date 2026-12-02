import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage } from '../app/chat-api'
import type { ChatFileHit, ChatMessageHit, ChatPersonHit, ChatSearchChannel, ChatSearchResult } from '../app/chat-search-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The columns of the Discussion are the desktop layout; the phone flow has its own tests (DiscussionPhone.test.tsx).
stubDesktopViewport()

// The Discussion's message search (UX3-T06): opens from the header button or
// the list's field, scopes with counts, highlights from the server's spans
// (accents, Arabic), filters (the period in the org's zone), coverage (partial,
// capped), the thread around a result with "Résultat N sur M", "Voir plus"
// with the keyset cursor, a person's DM and a file's download.

const PROF: Account = { ...PROFESSOR, id: 'acc-p', active_org_id: 'org-a' }
const CH = 'ch1'
const DM = 'dm1'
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
  archived_at: null,
  purge_at: null,
  created_at: '',
  updated_at: '',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
  chat_class_enabled: true,
}

const text = (t: string, term: string) => {
  const start = t.toLowerCase().indexOf(term)
  return { text: t, cut_start: false, cut_end: false, matches: start < 0 ? [] : [{ start, end: start + term.length }] }
}

const hit = (id: string, body: string, over: Partial<ChatMessageHit> = {}, term = 'tri'): ChatMessageHit => ({
  id,
  channel_id: CH,
  channel_kind: 'class',
  sender: { id: 'acc-y', name: 'Youssef Amrani', role: 'student' },
  mine: false,
  created_at: '2026-11-16T10:00:00Z',
  excerpt: text(body, term),
  file: null,
  ...over,
})

const msg = (id: string, body: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: CH,
  sender: { id: 'acc-y', name: 'Youssef Amrani', role: 'student' },
  mine: false,
  body,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

const classChannel = (over: Partial<ChatSearchChannel> = {}): ChatSearchChannel => ({ id: CH, kind: 'class', matches: 3, partial: false, searched_from: '2026-09-01T00:00:00Z', ...over })
const dmChannel = (over: Partial<ChatSearchChannel> = {}): ChatSearchChannel => ({ id: DM, kind: 'dm', member_id: 'mem-o', member_name: 'Omar Berrada', matches: 1, partial: false, searched_from: '2026-09-01T00:00:00Z', ...over })

interface Setup {
  search?: (url: URL) => Response
  window?: (channel: string, id: string) => Response
}

function professor({ search, window: win }: Setup = {}) {
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/classes/k1/chat': () =>
        json(200, { chat: { class_enabled: true, dm_enabled: true, read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: true }] } }),
      'GET /app/classes/k1/chat/dms': () =>
        json(200, { dms: [{ channel_id: DM, member_id: 'mem-o', name: 'Omar Berrada', last_message_id: 'd1', last_message_at: '2026-11-16T10:00:00Z' }], more: false }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [], more: false }),
      'GET /app/chat/channels/dm1/messages': () => json(200, { messages: [], more: false }),
      'GET /app/classes/k1/members': () =>
        json(200, { members: [{ id: 'mem-o', account_id: 'acc-o', display_name: 'Omar Berrada', email: 'o@etu.test', status: 'active', joined_at: '', groups: [] }], next: '' }),
      'GET /app/classes/k1/chat/reports': () => json(200, { reports: [], more: false, counts: { open: 0, handled: 0 } }),
      'GET /app/classes/k1/chat/search': (_init, url) => (search ?? (() => json(200, base()) ))(url),
      'GET /app/chat/channels/*/around/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts.at(-1)!
        const channel = parts.at(-3)!
        return win ? win(channel, id) : json(200, { messages: [msg(id, 'Bonjour le tri fusion')], more: false, more_after: false, target: id })
      },
    },
  })
  return api
}

function base(over: Partial<ChatSearchResult> = {}): ChatSearchResult {
  return {
    query: 'tri',
    scope: 'all',
    totals: { all: 1, messages: 1, people: 0, files: 0, capped: false },
    channels: [classChannel({ matches: 1 })],
    messages: { hits: [hit('h1', 'Bonjour, pour le tri fusion')], more: false, next_cursor: '' },
    files: { hits: [], more: false, next_cursor: '' },
    people: [],
    ...over,
  }
}

const searchOf = (calls: (k: string) => unknown[][]) => calls('GET /app/classes/k1/chat/search').map(([u]) => new URL(String(u), 'http://x').searchParams)

async function openSearch(text = 'tri') {
  fireEvent.click(await screen.findByTestId('class-chat-search-open'))
  fireEvent.change(await screen.findByTestId('discussion-search-input'), { target: { value: text } })
}

test('the header button opens the search; a text of one character asks nothing; every element has a testid', async () => {
  const { calls } = professor()
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-chat-search-open'))
  expect(await screen.findByTestId('discussion-search-title')).toHaveTextContent('Recherche')
  fireEvent.change(screen.getByTestId('discussion-search-input'), { target: { value: 't' } })
  expect(screen.getByTestId('discussion-search-hint')).toHaveTextContent('au moins 2 caractères')
  await new Promise((r) => setTimeout(r, 450))
  expect(calls('GET /app/classes/k1/chat/search')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('discussion-search-input'), { target: { value: 'tri' } })
  expect(await screen.findByTestId('discussion-search-hit-h1')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('discussion-search-cancel'))
  expect(await screen.findByTestId('class-discussion-list')).toBeInTheDocument()
})

test('the list’s field opens it with its text: Entrée, or the row "Rechercher … dans les messages"', async () => {
  const { calls } = professor()
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const field = await screen.findByTestId('class-discussion-search')
  fireEvent.change(field, { target: { value: 'tri fusion' } })
  expect(screen.getByTestId('class-discussion-search-messages-text')).toHaveTextContent('Rechercher « tri fusion » dans les messages')
  fireEvent.click(screen.getByTestId('class-discussion-search-messages'))
  expect(await screen.findByTestId('discussion-search-hit-h1')).toBeInTheDocument()
  expect(screen.getByTestId('discussion-search-input')).toHaveValue('tri fusion')
  await waitFor(() => expect(searchOf(calls)[0]!.get('q')).toBe('tri fusion'))
  fireEvent.click(screen.getByTestId('discussion-search-cancel'))
  fireEvent.change(await screen.findByTestId('class-discussion-search'), { target: { value: 'omar' } })
  fireEvent.keyDown(screen.getByTestId('class-discussion-search'), { key: 'Enter' })
  expect(await screen.findByTestId('discussion-search-input')).toHaveValue('omar')
})

test('results: highlights from the spans (accents, Arabic), counts per scope, per conversation, a person, a file', async () => {
  const arabic = 'شرح الخَوارزمية الآن'
  const aStart = arabic.indexOf('الخَوارزمية')
  const person: ChatPersonHit = { id: 'acc-o', name: text('Omar Berrada', 'omar'), alt_name: null, role: 'student', dm_channel_id: DM }
  const file: ChatFileHit = {
    message_id: 'f1',
    channel_id: CH,
    channel_kind: 'class',
    sender: { id: 'acc-p', name: 'Nadia', role: 'professor' },
    created_at: '2026-11-15T10:00:00Z',
    file: { id: 'file-1', name: 'tri_fusion.c', mime: 'text/x-c', size: 4096 },
    name: text('tri_fusion.c', 'tri_fusion'),
  }
  professor({
    search: () =>
      json(
        200,
        base({
          totals: { all: 7, messages: 5, people: 1, files: 1, capped: false },
          channels: [classChannel({ matches: 3 }), dmChannel()],
          messages: {
            hits: [
              hit('h1', 'Où est le théâtre ?', { excerpt: { text: 'Où est le théâtre ?', cut_start: true, cut_end: true, matches: [{ start: 10, end: 17 }] } }),
              hit('h2', arabic, { excerpt: { text: arabic, cut_start: false, cut_end: false, matches: [{ start: aStart, end: aStart + 'الخَوارزمية'.length }] } }),
              hit('h3', 'Dans le TP 5', { channel_id: DM, channel_kind: 'dm', mine: true, sender: { id: 'acc-p', name: 'Nadia', role: 'professor' } }),
            ],
            more: false,
            next_cursor: '',
          },
          files: { hits: [file], more: false, next_cursor: '' },
          people: [person],
        }),
      ),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  expect(await screen.findByTestId('discussion-search-scope-all-count')).toHaveTextContent('7')
  expect(screen.getByTestId('discussion-search-scope-messages-count')).toHaveTextContent('5')
  expect(screen.getByTestId('discussion-search-scope-people-count')).toHaveTextContent('1')
  expect(screen.getByTestId('discussion-search-scope-files-count')).toHaveTextContent('1')
  expect(screen.getByTestId('discussion-search-section-conversations')).toHaveTextContent('CONVERSATIONS · 2')
  expect(screen.getByTestId('discussion-search-section-messages')).toHaveTextContent('MESSAGES · 5')
  expect(screen.getByTestId('discussion-search-conversation-ch1-matches')).toHaveTextContent('3 messages correspondants')
  expect(screen.getByTestId('discussion-search-conversation-dm1-name')).toHaveTextContent('Omar Berrada')
  // Accents: the marked part is the span, the ellipses show the cut.
  const ex1 = screen.getByTestId('discussion-search-hit-h1-excerpt')
  expect(within(ex1).getByTestId('discussion-search-hit-h1-excerpt-mark-1')).toHaveTextContent('théâtre')
  expect(ex1).toHaveTextContent('… Où est le théâtre ? …')
  // Arabic keeps its marks.
  expect(screen.getByTestId('discussion-search-hit-h2-excerpt-mark-1')).toHaveTextContent('الخَوارزمية')
  // Mine, in a private conversation.
  expect(screen.getByTestId('discussion-search-hit-h3-name')).toHaveTextContent('Vous')
  expect(screen.getByTestId('discussion-search-hit-h3-channel')).toHaveTextContent('Privé · Omar Berrada')
  expect(screen.getByTestId('discussion-search-person-acc-o-name')).toHaveTextContent('Omar Berrada')
  expect(screen.getByTestId('discussion-search-file-f1-name')).toHaveTextContent('tri_fusion.c')
  const dl = screen.getByTestId('discussion-search-file-f1-download')
  expect(dl).toHaveAttribute('href', '/app/files/file-1')
  expect(dl).toHaveAttribute('aria-label', 'Télécharger tri_fusion.c')
  expect(screen.getByTestId('discussion-search-file-f1-meta')).toHaveTextContent('4 Ko')
})

test('coverage is told as the server says it: partial with its start date, capped as 1000+', async () => {
  professor({
    search: () =>
      json(200, base({ totals: { all: 1000, messages: 1000, people: 0, files: 0, capped: true }, channels: [classChannel({ matches: 1000, partial: true, searched_from: '2026-10-05T08:00:00Z' })] })),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  expect(await screen.findByTestId('discussion-search-partial')).toHaveTextContent('Les messages avant le 5 oct. 2026 ne sont pas inclus.')
  expect(screen.getByTestId('discussion-search-capped')).toHaveTextContent('Plus de 1000 résultats')
  expect(screen.getByTestId('discussion-search-scope-messages-count')).toHaveTextContent('1000+')
  expect(screen.getByTestId('discussion-search-banner-position')).toHaveTextContent('1 sur 1000+')
  expect(screen.getByTestId('discussion-search-conversation-ch1-matches')).toHaveTextContent('résultats récents seulement')
})

test('a complete search says nothing about coverage; no result is told with the query', async () => {
  professor({ search: () => json(200, base({ totals: { all: 0, messages: 0, people: 0, files: 0, capped: false }, channels: [classChannel({ matches: 0 })], messages: { hits: [], more: false, next_cursor: '' } })) })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch('zzz')
  expect(await screen.findByTestId('discussion-search-empty')).toHaveTextContent('Aucun résultat pour « zzz ».')
  expect(screen.queryByTestId('discussion-search-partial')).not.toBeInTheDocument()
  expect(screen.queryByTestId('discussion-search-capped')).not.toBeInTheDocument()
})

test('a failed search says so and offers a retry', async () => {
  let fail = true
  professor({ search: () => (fail ? apiError(500, 'internal') : json(200, base())) })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  expect(await screen.findByTestId('discussion-search-error')).toBeInTheDocument()
  fail = false
  fireEvent.click(screen.getByTestId('discussion-search-retry'))
  expect(await screen.findByTestId('discussion-search-hit-h1')).toBeInTheDocument()
})

test('scope and filters are sent: the author, and the period as instants of the org’s zone', async () => {
  const api = professor()
  inZone(api, 'Asia/Tokyo')
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  await screen.findByTestId('discussion-search-hit-h1')
  fireEvent.click(screen.getByTestId('discussion-search-scope-messages'))
  await waitFor(() => expect(searchOf(api.calls).some((p) => p.get('scope') === 'messages')).toBe(true))
  fireEvent.change(screen.getByTestId('discussion-search-from'), { target: { value: 'acc-o' } })
  await waitFor(() => expect(searchOf(api.calls).some((p) => p.get('from') === 'acc-o')).toBe(true))
  fireEvent.change(screen.getByTestId('discussion-search-period'), { target: { value: 'custom' } })
  fireEvent.change(screen.getByTestId('discussion-search-since'), { target: { value: '2026-11-05' } })
  fireEvent.change(screen.getByTestId('discussion-search-until'), { target: { value: '2026-11-06' } })
  // Tokyo is UTC+9: its midnight is 15:00 UTC the day before; the end is the next midnight.
  await waitFor(() => {
    const p = searchOf(api.calls).at(-1)!
    expect(p.get('since')).toBe('2026-11-04T15:00:00.000Z')
    expect(p.get('until')).toBe('2026-11-06T15:00:00.000Z')
    expect(p.get('from')).toBe('acc-o')
  })
  // An end before the start asks nothing and says why.
  fireEvent.change(screen.getByTestId('discussion-search-until'), { target: { value: '2026-11-01' } })
  expect(await screen.findByTestId('discussion-search-period-invalid')).toBeInTheDocument()
})

test('the thread around the picked result: the window is read, the hit is marked and highlighted in its text', async () => {
  const { calls } = professor({
    window: (_c, id) =>
      json(200, {
        messages: [msg('h9', 'Merci !'), msg(id, 'Bonjour, pour le Tri fusion', { sender: { id: 'acc-p', name: 'Nadia', role: 'professor' }, mine: true }), msg('h0', 'Avant', {})],
        more: true,
        more_after: false,
        target: id,
      }),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  await screen.findByTestId('discussion-search-msg-h1')
  expect(calls('GET /app/chat/channels/ch1/around/h1')).toHaveLength(1)
  expect(screen.getByTestId('discussion-search-msg-h1')).toHaveAttribute('data-highlighted', 'true')
  expect(screen.getByTestId('discussion-search-msg-h1-body-mark-1')).toHaveTextContent('Tri')
  // Oldest first in the thread.
  const ids = [...document.querySelectorAll('[data-testid^="discussion-search-msg-"][data-message-id]')].map((e) => e.getAttribute('data-message-id'))
  expect(ids).toEqual(['h0', 'h1', 'h9'])
  expect(screen.getByTestId('discussion-search-window-older')).toBeInTheDocument()
  expect(screen.getByTestId('discussion-search-banner')).toHaveTextContent('Résultat 1 sur 1 pour « tri »')
  expect(screen.getByTestId('discussion-search-prev')).toBeDisabled()
  expect(screen.getByTestId('discussion-search-next')).toBeDisabled()
})

test('"Résultat N sur M": next and previous jump between the hits; past the loaded ones the next page is read with the cursor', async () => {
  const asked: URLSearchParams[] = []
  const api = professor({
    search: (url) => {
      asked.push(url.searchParams)
      if (url.searchParams.get('cursor')) {
        return json(200, { query: 'tri', scope: 'messages', totals: null, channels: [], messages: { hits: [hit('h3', 'Troisième tri', {}, 'tri')], more: false, next_cursor: '' }, files: null, people: null })
      }
      return json(200, base({ scope: 'messages', totals: { all: 3, messages: 3, people: 0, files: 0, capped: false }, messages: { hits: [hit('h1', 'Un tri'), hit('h2', 'Deux tri')], more: true, next_cursor: '1.2026+11:h2' }, files: null, people: null }))
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  fireEvent.click(await screen.findByTestId('discussion-search-scope-messages'))
  await screen.findByTestId('discussion-search-msg-h1')
  const banner = () => screen.getByTestId('discussion-search-banner-position')
  expect(banner()).toHaveTextContent('1 sur 3')
  fireEvent.click(screen.getByTestId('discussion-search-next'))
  await waitFor(() => expect(banner()).toHaveTextContent('2 sur 3'))
  expect(await screen.findByTestId('discussion-search-msg-h2')).toHaveAttribute('data-highlighted', 'true')
  expect(api.calls('GET /app/chat/channels/ch1/around/h2')).toHaveLength(1)
  // The third is on the next page: read with the cursor, URL-encoded, with no totals back.
  fireEvent.click(screen.getByTestId('discussion-search-next'))
  await waitFor(() => expect(banner()).toHaveTextContent('3 sur 3'))
  const withCursor = asked.find((p) => p.get('cursor'))!
  expect(withCursor.get('cursor')).toBe('1.2026+11:h2')
  expect(api.fetchMock.mock.calls.map(([u]) => String(u)).find((u) => u.includes('cursor='))).toContain('cursor=1.2026%2B11%3Ah2')
  expect(screen.getByTestId('discussion-search-next')).toBeDisabled()
  fireEvent.click(screen.getByTestId('discussion-search-prev'))
  await waitFor(() => expect(banner()).toHaveTextContent('2 sur 3'))
  // The counts stay those of the first page.
  expect(screen.getByTestId('discussion-search-scope-messages-count')).toHaveTextContent('3')
})

test('"Voir plus" appends the next page of the scope; "Voir tous les messages" from Tout switches to it', async () => {
  professor({
    search: (url) => {
      if (url.searchParams.get('cursor')) return json(200, { query: 'tri', scope: 'messages', totals: null, channels: [], messages: { hits: [hit('h3', 'Trois tri')], more: false, next_cursor: '' }, files: null, people: null })
      const scope = url.searchParams.get('scope')
      return json(200, base({ scope: scope as 'all' | 'messages', totals: { all: 3, messages: 3, people: 0, files: 0, capped: false }, messages: { hits: [hit('h1', 'Un tri'), hit('h2', 'Deux tri')], more: true, next_cursor: 'c1' } }))
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  fireEvent.click(await screen.findByTestId('discussion-search-see-messages'))
  fireEvent.click(await screen.findByTestId('discussion-search-more'))
  expect(await screen.findByTestId('discussion-search-hit-h3')).toBeInTheDocument()
  expect(screen.queryByTestId('discussion-search-more')).not.toBeInTheDocument()
  expect(screen.getByTestId('discussion-search-hit-h1')).toBeInTheDocument()
})

test('picking another hit reads its own window; a hit in a private conversation names it and "Voir dans la conversation" opens the DM', async () => {
  const api = professor({
    search: () =>
      json(
        200,
        base({
          totals: { all: 2, messages: 2, people: 0, files: 0, capped: false },
          channels: [classChannel({ matches: 1 }), dmChannel()],
          messages: { hits: [hit('h1', 'Un tri'), hit('h2', 'Dans le tri', { channel_id: DM, channel_kind: 'dm' })], more: false, next_cursor: '' },
        }),
      ),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  await screen.findByTestId('discussion-search-msg-h1')
  expect(screen.getByTestId('discussion-search-thread-title')).toHaveTextContent('Toute la classe')
  fireEvent.click(screen.getByTestId('discussion-search-hit-h2'))
  await screen.findByTestId('discussion-search-msg-h2')
  expect(api.calls('GET /app/chat/channels/dm1/around/h2')).toHaveLength(1)
  expect(screen.getByTestId('discussion-search-thread-title')).toHaveTextContent('Omar Berrada')
  fireEvent.click(screen.getByTestId('discussion-search-open'))
  expect(await screen.findByTestId('class-dm-open-title')).toHaveTextContent('Omar Berrada')
  expect(screen.queryByTestId('discussion-search')).not.toBeInTheDocument()
})

test('a person found by the other name version shows it under the name with its own highlight', async () => {
  const ar = 'عمر برادة'
  professor({
    search: () =>
      json(
        200,
        base({
          scope: 'people',
          totals: { all: 2, messages: 0, people: 2, files: 0, capped: false },
          channels: [dmChannel()],
          messages: null,
          files: null,
          people: [
            { id: 'acc-o', name: text('Omar Berrada', 'omar'), alt_name: { text: ar, cut_start: false, cut_end: false, matches: [{ start: 0, end: 3 }] }, role: 'student', dm_channel_id: DM },
            { id: 'acc-z', name: text('Omar Zniber', 'omar'), alt_name: null, role: 'student', dm_channel_id: null },
          ],
        }),
      ),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch('عمر')
  fireEvent.click(await screen.findByTestId('discussion-search-scope-people'))
  const alt = await screen.findByTestId('discussion-search-person-acc-o-alt-name')
  expect(alt.tagName).toBe('BDI')
  expect(alt).toHaveTextContent(ar)
  expect(screen.getByTestId('discussion-search-person-acc-o-alt-name-mark-0')).toHaveTextContent('عمر')
  expect(screen.queryByTestId('discussion-search-person-acc-z-alt-name')).toBeNull()
})

test('a person with a readable DM opens it; one without is not a button', async () => {
  professor({
    search: () =>
      json(
        200,
        base({
          scope: 'people',
          totals: { all: 2, messages: 0, people: 2, files: 0, capped: false },
          channels: [dmChannel()],
          messages: null,
          files: null,
          people: [
            { id: 'acc-o', name: text('Omar Berrada', 'omar'), alt_name: null, role: 'student', dm_channel_id: DM },
            { id: 'acc-z', name: text('Omar Zniber', 'omar'), alt_name: null, role: 'student', dm_channel_id: null },
          ],
        }),
      ),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch('omar')
  fireEvent.click(await screen.findByTestId('discussion-search-scope-people'))
  expect(await screen.findByTestId('discussion-search-person-acc-z-hint')).toHaveTextContent('Aucune conversation privée')
  expect(screen.getByTestId('discussion-search-person-acc-z').tagName).toBe('DIV')
  fireEvent.click(screen.getByTestId('discussion-search-person-acc-o'))
  expect(await screen.findByTestId('class-dm-open-title')).toHaveTextContent('Omar Berrada')
})

test('"Voir dans la conversation" on a class hit goes back to the thread at that message', async () => {
  const api = professor()
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  await screen.findByTestId('discussion-search-msg-h1')
  fireEvent.click(screen.getByTestId('discussion-search-open'))
  expect(await screen.findByTestId('class-chat-title')).toBeInTheDocument()
  // The (empty) channel does not hold it: told, not silent.
  expect(await screen.findByTestId('class-chat-focus-missing')).toBeInTheDocument()
  expect(api.calls('GET /app/chat/channels/ch1/messages').length).toBeGreaterThan(0)
})

test('"Suivant" past the hits of Tout switches to Messages (which pages), then steps; the position stays reachable', async () => {
  const asked: URLSearchParams[] = []
  const api = professor({
    search: (url) => {
      asked.push(url.searchParams)
      const totals = { all: 3, messages: 3, people: 0, files: 0, capped: false }
      if (url.searchParams.get('scope') === 'messages') {
        return json(200, base({ scope: 'messages', totals, messages: { hits: [hit('h1', 'Un tri'), hit('h2', 'Deux tri'), hit('h3', 'Trois tri')], more: false, next_cursor: '' }, files: null, people: null }))
      }
      return json(200, base({ totals, messages: { hits: [hit('h1', 'Un tri'), hit('h2', 'Deux tri')], more: true, next_cursor: 'c1' } }))
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch()
  await screen.findByTestId('discussion-search-msg-h1')
  fireEvent.click(screen.getByTestId('discussion-search-next'))
  await waitFor(() => expect(screen.getByTestId('discussion-search-banner-position')).toHaveTextContent('2 sur 3'))
  // Past the loaded two: the scope switches and the step is taken.
  expect(screen.getByTestId('discussion-search-next')).toBeEnabled()
  fireEvent.click(screen.getByTestId('discussion-search-next'))
  await waitFor(() => expect(screen.getByTestId('discussion-search-banner-position')).toHaveTextContent('3 sur 3'))
  expect(screen.getByTestId('discussion-search-scope-messages')).toHaveAttribute('aria-pressed', 'true')
  expect(await screen.findByTestId('discussion-search-msg-h3')).toHaveAttribute('data-highlighted', 'true')
  expect(screen.getByTestId('discussion-search-next')).toBeDisabled()
  expect(asked.some((p) => p.get('scope') === 'messages')).toBe(true)
  expect(api.calls('GET /app/chat/channels/ch1/around/h3')).toHaveLength(1)
})

test('the thread highlights what the server matched: ligatures and runs of white space', async () => {
  professor({
    search: () => json(200, base({ query: 'coeur', messages: { hits: [hit('h1', 'Mon cœur  bat', {}, 'c')], more: false, next_cursor: '' } })),
    window: (_c, id) => json(200, { messages: [msg(id, 'Mon cœur  bat'), msg('h2', 'Le tri   fusion')], more: false, more_after: false, target: id }),
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await openSearch('coeur')
  expect(await screen.findByTestId('discussion-search-msg-h1-body-mark-1')).toHaveTextContent('cœur')
})

test('the totals are announced politely; Esc leaves the search and gives the focus back to the button that opened it', async () => {
  professor({ search: () => json(200, base({ totals: { all: 2, messages: 2, people: 0, files: 0, capped: false } })) })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const open = await screen.findByTestId('class-chat-search-open')
  open.focus()
  fireEvent.click(open)
  fireEvent.change(await screen.findByTestId('discussion-search-input'), { target: { value: 'tri' } })
  await screen.findByTestId('discussion-search-hit-h1')
  const live = screen.getByTestId('discussion-search-live')
  expect(live).toHaveAttribute('aria-live', 'polite')
  await waitFor(() => expect(live).toHaveTextContent('2 résultats'))
  // A first Esc clears the field; the next leaves.
  fireEvent.keyDown(screen.getByTestId('discussion-search-input'), { key: 'Escape' })
  expect(screen.getByTestId('discussion-search-input')).toHaveValue('')
  fireEvent.keyDown(screen.getByTestId('discussion-search-input'), { key: 'Escape' })
  expect(await screen.findByTestId('class-discussion-list')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('class-chat-search-open')).toHaveFocus())
})

test('"Annuler" gives the focus back too', async () => {
  professor()
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const open = await screen.findByTestId('class-chat-search-open')
  open.focus()
  fireEvent.click(open)
  fireEvent.click(await screen.findByTestId('discussion-search-cancel'))
  await waitFor(() => expect(screen.getByTestId('class-chat-search-open')).toHaveFocus())
})
