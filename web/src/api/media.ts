// A course's and a class's logo and banner (MD-T02; server: docs/specs/files.md
// "Logos and banners"). The org's own go through admin/orgs-api. Lazy pages only.
import type { QueryClient } from '@tanstack/react-query'
import { classKeys, type SchoolClass } from '../workspace/classes-api'
import { courseKeys, type Course } from '../workspace/courses-api'
import { api } from './client'
import { sendToBucket, type FileView, type Presigned } from './files'
import type { MediaSlot } from './media-image'

const coursePath = (id: string) => `/app/courses/${encodeURIComponent(id)}/media`
const classPath = (id: string) => `/app/classes/${encodeURIComponent(id)}/media`

/** Signs and sends `file` for a slot; resolves to the file id the PUT takes. */
async function upload(base: string, slot: MediaSlot, file: File): Promise<string> {
  const signed = await api.post<{ file: FileView; upload: Presigned }>(`${base}/${slot}/upload`, { name: file.name, size: file.size })
  await sendToBucket(signed.upload, file)
  return signed.file.id
}

async function savedCourse(qc: QueryClient, course: Course) {
  // The answer has no counters: merged over what is cached.
  qc.setQueryData<Course>(courseKeys.detail(course.id), (old) => ({ ...old, ...course }))
  await Promise.all([
    qc.invalidateQueries({ queryKey: courseKeys.list }),
    qc.invalidateQueries({ queryKey: courseKeys.shared }),
    // Classes show the course's media when they have none of their own.
    qc.invalidateQueries({ queryKey: classKeys.all }),
  ])
}

async function savedClass(qc: QueryClient, cls: SchoolClass) {
  qc.setQueryData(classKeys.detail(cls.id), cls)
  await qc.invalidateQueries({ queryKey: classKeys.list })
}

export async function setCourseMedia(qc: QueryClient, id: string, slot: MediaSlot, file: File) {
  const fileId = await upload(coursePath(id), slot, file)
  await savedCourse(qc, (await api.put<{ course: Course }>(`${coursePath(id)}/${slot}`, { file_id: fileId })).course)
}

export const removeCourseMedia = async (qc: QueryClient, id: string, slot: MediaSlot) =>
  savedCourse(qc, (await api.delete<{ course: Course }>(`${coursePath(id)}/${slot}`)).course)

export async function setClassMedia(qc: QueryClient, id: string, slot: MediaSlot, file: File) {
  const fileId = await upload(classPath(id), slot, file)
  await savedClass(qc, (await api.put<{ class: SchoolClass }>(`${classPath(id)}/${slot}`, { file_id: fileId })).class)
}

export const removeClassMedia = async (qc: QueryClient, id: string, slot: MediaSlot) =>
  savedClass(qc, (await api.delete<{ class: SchoolClass }>(`${classPath(id)}/${slot}`)).class)
