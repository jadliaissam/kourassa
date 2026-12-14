import { cleanPath, MAX_BATCH, MAX_PER_PAGE, Reporter } from './client-log'

function setup(status = 204) {
  const bodies: { events: Record<string, unknown>[] }[] = []
  let clock = 1_000
  const scheduled: (() => void)[] = []
  const r = new Reporter({
    send: (body) => {
      bodies.push(JSON.parse(body))
      return Promise.resolve(new Response(null, { status }))
    },
    now: () => clock,
    page: () => '/classes/0b6f2a8e-1c1d-4c55-9b0e-3f6a1d2c4e5f/grades?tab=2',
    schedule: (fn) => scheduled.push(fn),
  })
  return { r, bodies, scheduled, tick: (ms: number) => (clock += ms) }
}

test('cleanPath drops the query and hides ids and tokens', () => {
  expect(cleanPath('/app/classes/0b6f2a8e-1c1d-4c55-9b0e-3f6a1d2c4e5f/items/42?x=1#top')).toBe('/app/classes/:id/items/:n')
  expect(cleanPath('/reset/AbCdEfGhIjKlMnOpQrSt')).toBe('/reset/:token')
  expect(cleanPath('/login')).toBe('/login')
})

test('the same event is sent once with a count, after the flush delay', async () => {
  const { r, bodies, scheduled } = setup()
  r.add({ level: 'error', kind: 'js', message: 'boom' })
  r.add({ level: 'error', kind: 'js', message: 'boom' })
  r.add({ level: 'warn', kind: 'network', message: 'offline', method: 'GET', path: '/app/me?x=1' })
  expect(scheduled).toHaveLength(1)
  expect(bodies).toHaveLength(0)
  scheduled[0]!()
  await Promise.resolve()
  expect(bodies).toHaveLength(1)
  const [boom, net] = bodies[0]!.events
  expect(boom).toMatchObject({ message: 'boom', count: 2, page: '/classes/:id/grades' })
  expect(net).toMatchObject({ kind: 'network', path: '/app/me', count: 1 })
  expect(typeof boom!.version).toBe('string')
})

test('a page sends at most MAX_PER_PAGE events, MAX_BATCH per request', async () => {
  const { r, bodies } = setup()
  for (let i = 0; i < MAX_PER_PAGE + 5; i++) r.add({ level: 'error', kind: 'js', message: `e${i}` })
  await r.flush()
  expect(bodies.map((b) => b.events.length)).toEqual(Array(MAX_PER_PAGE / MAX_BATCH).fill(MAX_BATCH))
  r.add({ level: 'error', kind: 'js', message: 'one more' })
  await r.flush()
  expect(bodies).toHaveLength(MAX_PER_PAGE / MAX_BATCH)
})

test('a 429 mutes reporting for a minute', async () => {
  const { r, bodies, tick } = setup(429)
  r.add({ level: 'error', kind: 'js', message: 'a' })
  await r.flush()
  r.add({ level: 'error', kind: 'js', message: 'b' })
  await r.flush()
  expect(bodies).toHaveLength(1)
  tick(61_000)
  r.add({ level: 'error', kind: 'js', message: 'c' })
  await r.flush()
  expect(bodies).toHaveLength(2)
})

test('long messages and stacks are cut', async () => {
  const { r, bodies } = setup()
  r.add({ level: 'error', kind: 'js', message: 'x'.repeat(500), stack: 'y'.repeat(5000) })
  await r.flush()
  const e = bodies[0]!.events[0]!
  expect((e.message as string).length).toBe(301)
  expect((e.stack as string).length).toBe(2001)
})
