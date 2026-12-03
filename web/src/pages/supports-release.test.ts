import { effective, itemEff, quickPicks, tally } from './supports-release'
import { build, type NodeSpec } from '../test/supportsBackend'

// The pure rules of the Supports screen: which state a node shows, the filter
// counts, and the schedule popover's quick dates.

const sections = (specs: NodeSpec[]) => build(specs).sections

test('a node follows a more restrictive parent, or a later date; an item shows its parent', () => {
  const [hidden, sched, visible] = sections([
    { id: 'h', title: 'H', mode: 'hidden', chapters: [{ id: 'hc', title: 'c', mode: 'visible' }] },
    { id: 's', title: 'S', mode: 'scheduled', opens_at: '2030-02-01T08:00:00Z', chapters: [{ id: 'sc', title: 'c', mode: 'scheduled', opens_at: '2030-01-01T08:00:00Z' }, { id: 'sd', title: 'd', mode: 'scheduled', opens_at: '2030-03-01T08:00:00Z' }] },
    { id: 'v', title: 'V', mode: 'visible', chapters: [{ id: 'vc', title: 'c', mode: 'hidden' }] },
  ])
  const he = effective(hidden!, null)
  expect(effective(hidden!.chapters![0]!, he)).toMatchObject({ state: 'hidden', inherited: true })
  const se = effective(sched!, null)
  expect(effective(sched!.chapters![0]!, se)).toMatchObject({ state: 'scheduled', opensAt: '2030-02-01T08:00:00Z', inherited: true })
  expect(effective(sched!.chapters![1]!, se)).toMatchObject({ opensAt: '2030-03-01T08:00:00Z', inherited: false })
  expect(effective(visible!.chapters![0]!, effective(visible!, null))).toMatchObject({ state: 'hidden', inherited: false })
  expect(itemEff(he)).toMatchObject({ state: 'hidden', inherited: true })
  expect(itemEff(effective(visible!, null))).toMatchObject({ state: 'visible', inherited: false })
})

test('the filter counts are by effective state', () => {
  const counts = tally(
    sections([
      { id: 'a', title: 'A', mode: 'hidden', chapters: [{ id: 'a1', title: 'c', mode: 'visible' }] },
      { id: 'b', title: 'B', mode: 'scheduled', opens_at: '2030-01-01T09:00:00Z', chapters: [{ id: 'b1', title: 'c', mode: 'visible' }] },
      { id: 'c', title: 'C', mode: 'visible', chapters: [{ id: 'c1', title: 'c', mode: 'visible' }, { id: 'c2', title: 'c', mode: 'after_item' }] },
    ]),
  )
  expect(counts).toEqual({ all: 7, visible: 2, scheduled: 2, after_item: 1, hidden: 2 })
})

test('quick dates: tomorrow, next Monday and in a week, at 8:00', () => {
  // Thursday 2026-12-03.
  expect(quickPicks('2026-12-03')).toEqual([
    { key: 'tomorrow', date: '2026-12-04', time: '08:00' },
    { key: 'monday', date: '2026-12-07', time: '08:00' },
    { key: 'week', date: '2026-12-10', time: '08:00' },
  ])
  // A Sunday: Monday is tomorrow, so it is not offered twice. A Monday: "in a week" is the next Monday.
  expect(quickPicks('2026-12-06').map((q) => q.key)).toEqual(['tomorrow', 'week'])
  expect(quickPicks('2026-12-07').map((q) => q.key)).toEqual(['tomorrow', 'week'])
  // Across a month and a year.
  expect(quickPicks('2026-12-31')[0]!.date).toBe('2027-01-01')
})
