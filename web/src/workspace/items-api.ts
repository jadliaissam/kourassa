// A section's items (M2-T03): pages (Markdown) and links (backend:
// internal/courses/items.go, docs/specs/courses.md).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { sendToBucket, type FileView, type Presigned } from '../api/files'
import type { MessageKey } from '../i18n/messages'
import { sectionsKey } from './sections-api'

export type ItemKind = 'page' | 'link' | 'file' | 'video'

/** A file item's file (M2-T04); url is the download route. */
export interface ItemFile {
  id: string
  name: string
  mime: string
  size: number
  url: string
}

export interface Item {
  id: string
  section_id: string
  kind: ItemKind
  title: string
  url: string | null
  position: number
  updated_at: string
  /** A page's Markdown: on one item's answers, not in the list. */
  body_md?: string
  file?: ItemFile
}

/** The longest page, in characters (the server's limit). */
export const PAGE_MAX = 100000

const course = (courseId: string) => `/app/courses/${encodeURIComponent(courseId)}`

export const itemsKey = (courseId: string, sectionId: string) => ['courses', 'items', courseId, sectionId] as const
export const itemKey = (courseId: string, itemId: string) => ['courses', 'item', courseId, itemId] as const

export const itemsQuery = (courseId: string, sectionId: string) =>
  queryOptions({
    queryKey: itemsKey(courseId, sectionId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Item[] }>(`${course(courseId)}/sections/${encodeURIComponent(sectionId)}/items`, { signal })).items,
  })

export const itemQuery = (courseId: string, itemId: string) =>
  queryOptions({
    queryKey: itemKey(courseId, itemId),
    queryFn: async ({ signal }) => (await api.get<{ item: Item }>(`${course(courseId)}/items/${encodeURIComponent(itemId)}`, { signal })).item,
  })

async function refresh(qc: QueryClient, courseId: string, sectionId: string) {
  await Promise.all([qc.invalidateQueries({ queryKey: itemsKey(courseId, sectionId) }), qc.invalidateQueries({ queryKey: sectionsKey(courseId) })])
}

export async function createItem(qc: QueryClient, courseId: string, sectionId: string, input: { kind: ItemKind; title: string; url?: string }) {
  const { item } = await api.post<{ item: Item }>(`${course(courseId)}/sections/${encodeURIComponent(sectionId)}/items`, input)
  await refresh(qc, courseId, sectionId)
  return item
}

export async function updateItem(qc: QueryClient, courseId: string, item: Item, input: { title: string; body_md?: string; url?: string }) {
  const { item: saved } = await api.put<{ item: Item }>(`${course(courseId)}/items/${encodeURIComponent(item.id)}`, input)
  qc.setQueryData(itemKey(courseId, item.id), saved)
  await qc.invalidateQueries({ queryKey: itemsKey(courseId, item.section_id) })
  return saved
}

/** Moves one item up or down: the whole order is sent, as the server wants exactly the section's items. */
export async function moveItem(qc: QueryClient, courseId: string, items: Item[], id: string, by: -1 | 1) {
  const ids = items.map((i) => i.id)
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  const sectionId = items[0]!.section_id
  const { items: next } = await api.put<{ items: Item[] }>(`${course(courseId)}/sections/${encodeURIComponent(sectionId)}/items/order`, { ids })
  qc.setQueryData(itemsKey(courseId, sectionId), next)
}

export async function deleteItem(qc: QueryClient, courseId: string, item: Item) {
  await api.delete(`${course(courseId)}/items/${encodeURIComponent(item.id)}`)
  await refresh(qc, courseId, item.section_id)
}

/** The messages for the item routes' error codes. */
export const ITEM_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'items.error.title',
  invalid_url: 'items.error.url',
  invalid_body: 'items.error.body',
  too_many: 'items.error.tooMany',
  invalid_order: 'items.error.order',
  not_found: 'items.error.gone',
  used_by_classes: 'items.error.usedByClasses',
  forbidden: 'items.error.forbidden',
  invalid_file: 'items.error.file',
  invalid_video: 'items.error.video',
  file_too_large: 'items.error.fileTooLarge',
  type_not_allowed: 'items.error.fileType',
  upload_refused: 'items.error.upload',
  upload_missing: 'items.error.upload',
  files_not_configured: 'items.error.noStorage',
}

/**
 * Uploads a course file (M2-T04): signs it for the course, sends the bytes to
 * the bucket, confirms it (checked, linked to the course). An image (for a
 * page) takes the raster types and 10 MB.
 */
export async function uploadCourseFile(courseId: string, file: File, image = false): Promise<FileView> {
  const { file: created, upload } = await api.post<{ file: FileView; upload: Presigned }>(`${course(courseId)}/files`, { name: file.name, size: file.size, image })
  await sendToBucket(upload, file)
  return (await api.post<{ file: FileView }>(`${course(courseId)}/files/${encodeURIComponent(created.id)}/confirm`)).file
}

/** A file item: the file uploaded and confirmed, then the item. */
export async function createFileItem(qc: QueryClient, courseId: string, sectionId: string, title: string, file: File) {
  const uploaded = await uploadCourseFile(courseId, file)
  const { item } = await api.post<{ item: Item }>(`${course(courseId)}/sections/${encodeURIComponent(sectionId)}/items`, {
    kind: 'file',
    title,
    file_id: uploaded.id,
  })
  await refresh(qc, courseId, sectionId)
  return item
}
