// A class list read from a photo of a printed list (docs/specs/roster.md
// "From a photo"); loaded with the photo step only.
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import { base, type RosterImport } from './roster-api'

/** The server's rules for a photo of a printed list (files.RosterPhotoTypes, RosterPhotoMaxBytes). */
export const ROSTER_PHOTO_TYPES = ['png', 'jpg', 'jpeg', 'webp']
export const ROSTER_PHOTO_MAX_BYTES = 10 << 20

/** One student read from a photo of a printed list; every field may be empty. */
export interface PhotoStudent {
  institutional_id: string
  last_name: string
  first_name: string
  name_ar: string
  email: string
  group: string
}

/** The longest side of the photo sent: enough to read a page, well under the size cap. */
const MAX_SIDE = 2400

/** The photo as a JPEG at most MAX_SIDE wide or high; the original when the browser cannot draw it. */
export async function shrinkPhoto(file: File): Promise<File> {
  try {
    const img = await createImageBitmap(file)
    const scale = Math.min(1, MAX_SIDE / Math.max(img.width, img.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(img.width * scale)
    canvas.height = Math.round(img.height * scale)
    const g = canvas.getContext('2d')
    if (!g) return file
    g.drawImage(img, 0, 0, canvas.width, canvas.height)
    img.close()
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, 'image/jpeg', 0.85))
    return blob ? new File([blob], 'liste.jpg', { type: 'image/jpeg' }) : file
  } catch {
    return file
  }
}

/** Uploads the photo and starts the AI reading; resolves to the request to follow. */
export async function startPhotoRead(classId: string, provider: string, photo: File): Promise<{ id: string }> {
  const f = await uploadFile({ purpose: 'roster_photo', file: photo })
  return api.post<{ id: string }>(`${base(classId)}/ai/roster-photo`, { provider, file_id: f.id })
}

/** A cell, quoted when it holds a separator, a quote or a line break. */
const cell = (v: string) => (/[",\r\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v)

/**
 * The checked rows as the CSV the import reads, with headers its column
 * guess knows (Code, Nom, Prénom, the Arabic name, Email, Groupe); a column
 * nobody filled is left out, and so is a row left empty.
 */
export function photoCsv(rows: PhotoStudent[]): string {
  const cols: [keyof PhotoStudent, string][] = [
    ['institutional_id', 'Code'],
    ['last_name', 'Nom'],
    ['first_name', 'Prénom'],
    ['name_ar', 'الاسم الكامل'],
    ['email', 'Email'],
    ['group', 'Groupe'],
  ]
  const kept = rows
    .map((r) => Object.fromEntries(cols.map(([k]) => [k, r[k].replace(/\s+/g, ' ').trim()])) as unknown as PhotoStudent)
    .filter((r) => cols.some(([k]) => r[k] !== ''))
  const used = cols.filter(([k]) => kept.some((r) => r[k] !== ''))
  return [used.map(([, h]) => h), ...kept.map((r) => used.map(([k]) => r[k]))].map((l) => l.map(cell).join(',')).join('\r\n') + '\r\n'
}

/** The same draft as an uploaded file makes, from a CSV built here. */
export const startInlineImport = async (classId: string, csv: string, fileName: string) =>
  (await api.post<{ import: RosterImport }>(`${base(classId)}/roster-imports/inline`, { csv, file_name: fileName })).import

