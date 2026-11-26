// A full class overview read (UX2-T01s) for tests: an empty class unless the
// test overrides a part. `counts` and `join` merge over their defaults.
import type { ClassOverview } from '../workspace/overview-api'

export function overviewFixture(over: Partial<Omit<ClassOverview, 'counts' | 'join'>> & { counts?: Partial<ClassOverview['counts']>; join?: Partial<ClassOverview['join']> } = {}): ClassOverview {
  const { counts, join, ...rest } = over
  return {
    server_time: '2026-11-21T09:00:00Z',
    read_only: '',
    room: null,
    counts: { unread: 0, students: 0, pending_requests: 0, to_grade: 0, materials: 0, quizzes: 0, assignments: 0, labs: 0, drafts: 0, ...counts },
    next_session: null,
    kpis: { attendance: { rate: null, sessions: 0 }, to_grade: { count: 0, assessment: null }, last_quiz: null },
    attendance: { sessions: [], late_last: 0, under_rate: 0, threshold: 70 },
    todo: [],
    hours: [{ type: 'cours', allocated_minutes: null, done_minutes: 0, remaining_minutes: null, over_minutes: null, sessions: 0, to_verify: 0, to_verify_minutes: 0, cancelled: 0 }],
    join: { code: 'ABCD2345', enabled: true, auto_approve: false, created_at: '2026-09-02T08:00:00Z', uses: 0, ...join },
    ...rest,
  }
}
