// A class's groups (cours/TD/TP) and members, for the Students tab (backend:
// internal/classes/members.go).
import { infiniteQueryOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'
import { progressKey } from './materials-api'

export const GROUP_KINDS = ['cours', 'td', 'tp'] as const
export type GroupKind = (typeof GROUP_KINDS)[number]

export interface ClassGroup {
  id: string
  kind: GroupKind
  name: string
  members: number
}

export interface Member {
  id: string
  account_id: string
  display_name: string
  email: string
  status: 'active' | 'pending' | 'removed'
  joined_at: string
  groups: { id: string; kind: GroupKind; name: string }[]
  /** Muted in the class channel since then (M8-T04a), or null; kept through a removal. */
  chat_muted_at?: string | null
  chat_muted_until?: string | null
}

/** The list's filter: every member, those in no group, or one group's id. */
export type MemberFilter = 'all' | 'unassigned' | string

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

// Under the class: switching org drops them with the rest of 'classes'.
export const memberKeys = {
  groups: (classId: string) => ['classes', 'groups', classId] as const,
  members: (classId: string) => ['classes', 'members', classId] as const,
  list: (classId: string, filter: MemberFilter) => ['classes', 'members', classId, filter] as const,
  pending: (classId: string) => ['classes', 'members', classId, 'pending'] as const,
}

export const groupsQuery = (classId: string) =>
  queryOptions({
    queryKey: memberKeys.groups(classId),
    queryFn: async ({ signal }) =>
      (
        await api.get<{ groups: ClassGroup[] }>(`${base(classId)}/groups`, {
          signal,
        })
      ).groups,
  })

export const membersQuery = (classId: string, filter: MemberFilter) =>
  infiniteQueryOptions({
    queryKey: memberKeys.list(classId, filter),
    queryFn: ({ pageParam, signal }) => {
      const q = new URLSearchParams()
      if (filter !== 'all') q.set('group', filter)
      if (pageParam) q.set('cursor', pageParam)
      const qs = q.toString()
      return api.get<{ members: Member[]; next: string }>(`${base(classId)}/members${qs ? `?${qs}` : ''}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

/** The join requests awaiting a decision (M1-T05), oldest first; the queue shows the first page. */
export const pendingQuery = (classId: string) =>
  queryOptions({
    queryKey: memberKeys.pending(classId),
    queryFn: async ({ signal }) => await api.get<{ members: Member[]; next: string }>(`${base(classId)}/members?status=pending`, { signal }),
  })

// Live: a student asked to join one of the professor's classes (join.requested
// on the professor's user: topic, data {class}).
const off = events.on('join.requested', (event, queryClient) => {
  const classId = (event.data as { class?: string } | undefined)?.class
  if (classId) void queryClient.invalidateQueries({ queryKey: memberKeys.members(classId) })
})
import.meta.hot?.dispose(off)

/** After any change: group counts and every filtered list. */
const refresh = (qc: QueryClient, classId: string) =>
  Promise.all([qc.invalidateQueries({ queryKey: memberKeys.groups(classId) }), qc.invalidateQueries({ queryKey: memberKeys.members(classId) })])

export async function createGroup(qc: QueryClient, classId: string, kind: GroupKind, name: string) {
  const { group } = await api.post<{ group: ClassGroup }>(`${base(classId)}/groups`, { kind, name })
  await refresh(qc, classId)
  return group
}

export async function renameGroup(qc: QueryClient, classId: string, groupId: string, name: string) {
  await api.put(`${base(classId)}/groups/${encodeURIComponent(groupId)}`, {
    name,
  })
  await refresh(qc, classId)
}

export async function deleteGroup(qc: QueryClient, classId: string, groupId: string) {
  await api.delete(`${base(classId)}/groups/${encodeURIComponent(groupId)}`)
  await refresh(qc, classId)
}

/** One request for the whole selection: into group (leaving its kind's other group), or out of kind's group. */
export async function moveMembers(qc: QueryClient, classId: string, memberIds: string[], to: { group: ClassGroup } | { leave: GroupKind }) {
  const body = 'group' in to ? { member_ids: memberIds, group_id: to.group.id } : { member_ids: memberIds, kind: to.leave }
  await api.post(`${base(classId)}/members/move`, body)
  await refresh(qc, classId)
}

export async function removeMember(qc: QueryClient, classId: string, memberId: string) {
  await api.post(`${base(classId)}/members/${encodeURIComponent(memberId)}/remove`)
  void qc.invalidateQueries({ queryKey: progressKey(classId) }) // the done counts count active students only
  await refresh(qc, classId)
}

/** Approves or rejects pending join requests at once; resolves to how many were still pending. */
export async function decideJoins(qc: QueryClient, classId: string, memberIds: string[], decision: 'approve' | 'reject') {
  const { decided } = await api.post<{ decided: number }>(`${base(classId)}/members/${decision}`, { member_ids: memberIds })
  await refresh(qc, classId)
  return decided
}
