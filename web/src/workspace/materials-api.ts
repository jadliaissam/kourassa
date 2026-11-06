// A class's release settings (M2-T06; backend: internal/materials,
// docs/specs/materials.md): for each section and chapter of its course,
// hidden, visible now, or opening on a date in the org's time zone.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export type ReleaseMode = 'hidden' | 'visible' | 'scheduled'

export interface Release {
  mode: ReleaseMode
  opens_at: string | null
  released_at: string | null
}

export interface MaterialNode {
  id: string
  title: string
  items: number
  release: Release
  /** Whether the students see it now (a chapter needs its section). */
  visible: boolean
  chapters?: MaterialNode[]
}

export const materialsKey = (classId: string) => ['classes', 'materials', classId] as const

export const materialsQuery = (classId: string) =>
  queryOptions({
    queryKey: materialsKey(classId),
    queryFn: async ({ signal }) =>
      await api.get<{ course_id: string; sections: MaterialNode[] }>(`/app/classes/${encodeURIComponent(classId)}/materials`, { signal }),
  })

/** Sets a section's release; opensAt is a local "YYYY-MM-DDTHH:MM" in the org's zone. */
export async function setRelease(qc: QueryClient, classId: string, sectionId: string, mode: ReleaseMode, opensAt?: string) {
  await api.put(`/app/classes/${encodeURIComponent(classId)}/materials/${encodeURIComponent(sectionId)}`, {
    mode,
    opens_at: mode === 'scheduled' ? opensAt : undefined,
  })
  await qc.invalidateQueries({ queryKey: materialsKey(classId) })
}
