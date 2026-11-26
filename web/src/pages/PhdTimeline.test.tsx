import { QueryClient } from '@tanstack/react-query'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import * as phd from '../workspace/phd-api'
import type { PhdRecord } from '../workspace/phd-api'
import type { PhdTimelineEvent } from './PhdTimeline'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = {
  ...PROFESSOR,
  id: 'stu-1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina Bennani',
  active_org_id: 'org-a',
  email_verified: true,
}

const RECORD: PhdRecord = {
  id: 'phd-1',
  org_id: 'org-a',
  supervisor_id: PROF.id,
  supervisor_name: 'Nadia Prof',
  role: 'supervisor',
  student: { id: 'stu-1', display_name: 'Amina Bennani' },
  title: 'Apprentissage profond appliqué',
  abstract_md: '',
  laboratory: '',
  specialty: '',
  enrollment_year: 2025,
  state: 'active',
  started_on: null,
  defended_on: null,
  read_only: false,
  created_at: '2026-11-10T10:00:00Z',
  updated_at: '2026-11-10T10:00:00Z',
  cosupervisors: [],
}

function event(type: string, id: string, over: Partial<PhdTimelineEvent> = {}): PhdTimelineEvent {
  return {
    type,
    at: '2026-11-20T10:00:00Z',
    source_id: id,
    title: '',
    kind: '',
    status: '',
    target_id: null,
    excerpt: '',
    actor_name: '',
    actor_role: 'supervisor',
    ...over,
  }
}

const FIRST = [
  event('comment_posted', 'c-1', { kind: 'record', excerpt: 'x'.repeat(280), actor_name: 'Karim Co', actor_role: 'cosupervisor' }),
  event('committee_formed', 'u-1', { title: 'Type inconnu' }),
  event('report_reviewed', 'r-1', { title: '2025-2026', actor_name: 'Nadia Prof' }),
  event('stage_completed', 's-1', { title: 'État de l’art' }),
]
const SECOND = [
  event('deliverable_added', 'd-1', { title: 'Mon article', kind: 'journal', status: 'accepted', actor_role: 'student' }),
  event('report_submitted', 'r-1', { title: '2025-2026', actor_role: 'student' }),
  event('record_created', 'phd-1', { title: RECORD.title }),
]

type Side = 'supervisor' | 'student'
type Page = () => Response

const page = (events: PhdTimelineEvent[], next = ''): Page => () => json(200, { events, next })

function setup(side: Side, timeline: (cursor: string) => Response) {
  const student = side === 'student'
  const base = student ? '/app/me/phd/phd-1' : '/app/phd/phd-1'
  const api = inZone(
    fakeApi({
      account: student ? STUDENT : PROF,
      routes: {
        [`GET ${base}`]: () => json(200, { phd: RECORD }),
        [`GET ${base}/stages`]: () => json(200, { stages: [] }),
        [`GET ${base}/reports`]: () => json(200, { reports: [] }),
        [`GET ${base}/deliverables`]: () => json(200, { deliverables: [] }),
        [`GET ${base}/comments`]: () => json(200, { comments: [], next: '' }),
        [`POST ${base}/comments`]: () => json(201, { comment: {} }),
        'GET /app/phd/professors': () => json(200, { professors: [] }),
        [`GET ${base}/timeline`]: (_init, url) => timeline(url.searchParams.get('cursor') ?? ''),
      },
    }),
    'Asia/Tokyo',
  )
  const view = renderApp(student ? '/home/phd/phd-1' : '/workspace/org-a/phd/phd-1')
  const prefix = student ? 'student-phd-timeline' : 'phd-timeline'
  return { ...api, ...view, base, prefix }
}

const shownIds = (prefix: string) =>
  [...screen.getByTestId(`${prefix}-list`).children].map((li) => li.getAttribute('data-testid')!.slice(`${prefix}-event-`.length))

test.each(['supervisor', 'student'] as const)('%s: shows every event in server order, pages, and skips unknown types', async (side) => {
  const { container, prefix } = setup(side, (cursor) => (cursor === 'c2' ? page(SECOND)() : page(FIRST, 'c2')()))

  expect(await screen.findByTestId(`${prefix}-list`)).toBeInTheDocument()
  expect(shownIds(prefix)).toEqual(['comment_posted-c-1', 'report_reviewed-r-1', 'stage_completed-s-1'])
  expect(screen.queryByText('Type inconnu')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId(`${prefix}-load-more`))
  expect(await screen.findByTestId(`${prefix}-event-record_created-phd-1`)).toBeInTheDocument()
  expect(shownIds(prefix)).toEqual([
    'comment_posted-c-1',
    'report_reviewed-r-1',
    'stage_completed-s-1',
    'deliverable_added-d-1',
    'report_submitted-r-1',
    'record_created-phd-1',
  ])
  expect(screen.queryByTestId(`${prefix}-load-more`)).not.toBeInTheDocument()

  const at = (part: string) => screen.getByTestId(`${prefix}-${part}`)
  for (const [id, label] of [
    ['comment_posted-c-1', 'Commentaire publié'],
    ['report_reviewed-r-1', 'Rapport annuel évalué'],
    ['stage_completed-s-1', 'Étape terminée'],
    ['deliverable_added-d-1', 'Publication ou conférence ajoutée'],
    ['report_submitted-r-1', 'Rapport annuel déposé'],
    ['record_created-phd-1', 'Dossier de thèse créé'],
  ]) {
    expect(at(`type-${id}`)).toHaveTextContent(label!)
  }
  expect(at('target-comment_posted-c-1')).toHaveTextContent('Sur le dossier')
  expect(at('excerpt-comment_posted-c-1').textContent).toBe(`${'x'.repeat(280)}…`)
  expect(at('actor-name-comment_posted-c-1').tagName).toBe('BDI')
  expect(at('actor-role-comment_posted-c-1')).toHaveTextContent('Co-encadrant')
  expect(at('actor-role-report_submitted-r-1')).toHaveTextContent('Doctorant')
  expect(at('kind-deliverable_added-d-1')).toHaveTextContent('Article de revue')
  expect(at('status-deliverable_added-d-1')).toHaveTextContent('Accepté')
  expect(at('title-stage_completed-s-1')).toHaveAttribute('dir', 'auto')
  // The org's zone (Tokyo), not the browser's.
  await waitFor(() => expect(at('time-stage_completed-s-1')).toHaveTextContent('19:00'))

  const card = screen.getByTestId(`${prefix}-card`)
  expect(within(card).queryByTestId(`${prefix}-error`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test.each(['supervisor', 'student'] as const)('%s: loading, then empty; a comment of the viewer refreshes it', async (side) => {
  let events: PhdTimelineEvent[] = []
  const { calls, base, prefix } = setup(side, () => page(events)())

  expect(await screen.findByTestId(`${prefix}-empty`)).toHaveTextContent('Aucun événement')
  expect(calls(`GET ${base}/timeline`)).toHaveLength(1)

  events = [event('comment_posted', 'c-9', { kind: 'record', excerpt: 'Bravo' })]
  const input = side === 'student' ? 'student-phd-comments' : 'phd-comments'
  fireEvent.change(screen.getByTestId(`${input}-input`), { target: { value: 'Bravo' } })
  fireEvent.click(screen.getByTestId(`${input}-submit`))
  expect(await screen.findByTestId(`${prefix}-excerpt-comment_posted-c-9`)).toHaveTextContent('Bravo')
  expect(calls(`GET ${base}/timeline`)).toHaveLength(2)
})

test.each(['supervisor', 'student'] as const)('%s: a failed load is shown, a failed later page keeps the events', async (side) => {
  const first = setup(side, () => apiError(404, 'not_found'))
  expect(await screen.findByTestId(`${first.prefix}-error`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${first.prefix}-empty`)).not.toBeInTheDocument()
  first.unmount()

  const second = setup(side, (cursor) => (cursor ? apiError(400, 'bad_cursor') : page(FIRST, 'c2')()))
  fireEvent.click(await screen.findByTestId(`${second.prefix}-load-more`))
  expect(await screen.findByTestId(`${second.prefix}-error`)).toBeInTheDocument()
  expect(screen.getByTestId(`${second.prefix}-event-stage_completed-s-1`)).toBeInTheDocument()
  expect(screen.getByTestId(`${second.prefix}-load-more`)).toBeInTheDocument()
})

test('a page of only unknown types is not called empty while more pages remain', async () => {
  const { prefix } = setup('student', (cursor) => (cursor ? page([])() : page([event('committee_formed', 'u-1')], 'c2')()))

  const more = await screen.findByTestId(`${prefix}-load-more`)
  expect(screen.queryByTestId(`${prefix}-empty`)).not.toBeInTheDocument()
  fireEvent.click(more)
  expect(await screen.findByTestId(`${prefix}-empty`)).toBeInTheDocument()
})

test('every write that changes an event marks the writer’s timeline stale', async () => {
  fakeApi({ account: PROF, routes: {} })
  const record = { phd: RECORD, stage: {}, report: {}, comment: {} }
  vi.stubGlobal('fetch', vi.fn<typeof fetch>(async (_input, init) => (init?.method === 'DELETE' ? new Response(null, { status: 204 }) : json(200, record))))
  const writes: [Side, (qc: QueryClient) => Promise<unknown>][] = [
    ['supervisor', (qc) => phd.updatePhdRecord(qc, 'phd-1', { title: 'T' })],
    ['supervisor', (qc) => phd.createPhdStage(qc, 'phd-1', { title: 'T' })],
    ['supervisor', (qc) => phd.updatePhdStage(qc, 'phd-1', 's-1', { status: 'done' })],
    ['supervisor', (qc) => phd.deletePhdStage(qc, 'phd-1', 's-1')],
    ['supervisor', (qc) => phd.reviewPhdReport(qc, 'phd-1', 'r-1', 'ok')],
    ['supervisor', (qc) => phd.postPhdComment(qc, 'phd-1', { body_md: 'c' })],
    ['student', (qc) => phd.postMyPhdComment(qc, 'phd-1', { body_md: 'c' })],
    ['student', (qc) => phd.submitPhdReport(qc, 'phd-1', { year_label: '2025-2026', summary_md: 's', file_ids: [] })],
    ['student', (qc) => phd.updatePhdReport(qc, 'phd-1', 'r-1', {})],
    ...(['supervisor', 'student'] as const).flatMap((side): [Side, (qc: QueryClient) => Promise<unknown>][] => [
      [side, (qc) => phd.createPhdDeliverable(qc, side, 'phd-1', {} as phd.PhdDeliverableInput)],
      [side, (qc) => phd.updatePhdDeliverable(qc, side, 'phd-1', 'd-1', {})],
      [side, (qc) => phd.deletePhdDeliverable(qc, side, 'phd-1', 'd-1')],
    ]),
  ]
  for (const [side, write] of writes) {
    const qc = new QueryClient()
    const key = side === 'student' ? phd.myPhdKeys.timeline('phd-1') : phd.phdKeys.timeline('phd-1')
    qc.setQueryData(key, {})
    await write(qc)
    expect(qc.getQueryState(key)?.isInvalidated, write.toString()).toBe(true)
  }
})
