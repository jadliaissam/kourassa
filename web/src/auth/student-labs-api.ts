// A student's labs (M4-T02a): a class's normal labs once open, and one lab
// with its instructions, materials and exercises. Spec: docs/specs/labs.md.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import type { LabFile } from '../workspace/labs-api'

export interface MyLabSummary {
  id: string
  title: string
  state: 'open' | 'closed'
  opens_at: string | null
  closes_at: string | null
  exercises: number
}

export interface MyLabExercise {
  id: string
  position: number
  title: string
  body_md: string
  file: LabFile | null
}

export interface MyLab {
  id: string
  title: string
  body_md: string
  state: 'open' | 'closed'
  opens_at: string | null
  closes_at: string | null
  files: LabFile[]
  exercises: MyLabExercise[]
  server_time: string
}

const root = (classId: string) => `/app/me/classes/${encodeURIComponent(classId)}/labs`

export const myLabsKey = (classId: string) => ['me', 'labs', classId] as const

export const myLabsQuery = (classId: string) =>
  queryOptions({
    queryKey: myLabsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ labs: MyLabSummary[] }>(root(classId), { signal })).labs,
  })

export const myLabQuery = (classId: string, labId: string) =>
  queryOptions({
    queryKey: ['me', 'lab', classId, labId] as const,
    queryFn: async ({ signal }) => (await api.get<{ lab: MyLab }>(`${root(classId)}/${encodeURIComponent(labId)}`, { signal })).lab,
  })
