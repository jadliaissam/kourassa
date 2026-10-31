// A student's classes and the join itself (M1-T05; backend:
// internal/classes/join.go, docs/specs/class-members.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'

export interface MyClass {
  member_id: string
  class_id: string
  title: string
  professor_name: string
  status: 'pending' | 'active'
  joined_at: string
}

export const myClassesKey = ['me', 'classes'] as const

export const myClassesQuery = queryOptions({
  queryKey: myClassesKey,
  queryFn: async ({ signal }) => (await api.get<{ classes: MyClass[] }>('/app/me/classes', { signal })).classes,
})

/** Asks to join the class the code opens: pending, or active when the class approves automatically. */
export async function joinClass(qc: QueryClient, code: string): Promise<MyClass> {
  const { class: cls } = await api.post<{ class: MyClass }>('/app/join', { code })
  await qc.invalidateQueries({ queryKey: myClassesKey })
  return cls
}

// Live: the professor approved, rejected or removed the student, or an
// auto-approved join landed (membership.changed on the student's user: topic).
const off = events.on('membership.changed', (_event, queryClient) => {
  void queryClient.invalidateQueries({ queryKey: myClassesKey })
})
import.meta.hot?.dispose(off)
