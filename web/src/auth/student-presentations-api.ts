// A student's presentations in a class (PR-T03; server: PR-T01s,
// docs/specs/presentations.md, §2): the ones assigned to them, the status
// they may set, and the files they add or remove. The types are the
// professor's (workspace/presentations-api); a student's answer carries only
// the active group and their own published marks.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import type { MessageKey } from '../i18n/messages'
import { PRESENTATION_ERRORS, type Presentation, type PresentationStatus } from '../workspace/presentations-api'

const root = (classId: string) => `/app/me/classes/${encodeURIComponent(classId)}/presentations`
const one = (classId: string, id: string) => `${root(classId)}/${encodeURIComponent(id)}`

export const myPresentationsKey = (classId: string) => ['me', 'classes', classId, 'presentations'] as const

export const myPresentationsQuery = (classId: string) =>
  queryOptions({
    queryKey: myPresentationsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ presentations: Presentation[] }>(root(classId), { signal })).presentations,
  })

/** Puts a write's answer in the list, then reads it again (the order is the server's). */
async function answered(qc: QueryClient, classId: string, req: Promise<{ presentation: Presentation }>) {
  const { presentation: p } = await req
  qc.setQueryData<Presentation[]>(myPresentationsKey(classId), (old) => old?.map((x) => (x.id === p.id ? p : x)))
  void qc.invalidateQueries({ queryKey: myPresentationsKey(classId) })
  return p
}

export const setMyStatus = (qc: QueryClient, classId: string, id: string, status: PresentationStatus, motif: string | null) =>
  answered(qc, classId, api.put(`${one(classId, id)}/status`, { status, motif }))

export async function addMyResource(qc: QueryClient, classId: string, id: string, file: File) {
  const f = await uploadFile({ purpose: 'presentation_resource', file })
  return answered(qc, classId, api.post(`${one(classId, id)}/resources`, { file_id: f.id }))
}

export async function removeMyResource(qc: QueryClient, classId: string, id: string, resourceId: string) {
  await api.delete(`${one(classId, id)}/resources/${encodeURIComponent(resourceId)}`)
  await qc.invalidateQueries({ queryKey: myPresentationsKey(classId) })
}

export const MY_PRESENTATION_ERRORS: Partial<Record<string, MessageKey>> = {
  ...PRESENTATION_ERRORS,
  uploads_closed: 'studentPresentations.error.uploadsClosed',
  not_uploader: 'studentPresentations.error.notUploader',
}
