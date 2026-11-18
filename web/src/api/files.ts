// Files service (backend/internal/files, docs/specs/files.md). The API signs
// an upload; the browser sends the bytes straight to the bucket (R2, MinIO in
// development), which refuses any other size or type than the signed ones.
import { queryOptions } from '@tanstack/react-query'
import { api, ApiError, NETWORK_ERROR } from './client'

export interface FileView {
  id: string
  purpose: string
  name: string
  mime: string
  size: number
  /** The download route: a short-lived redirect to the bucket. */
  url: string
  created_at: string
}

export interface Presigned {
  method: 'PUT'
  url: string
  /** Sent verbatim; the browser adds Content-Length from the body. */
  headers: Record<string, string>
  expires_at: string
}

/** Error code of an upload the bucket refused (a size or type other than signed). */
export const UPLOAD_REFUSED = 'upload_refused'

export interface UploadInput {
  purpose: string
  /** For org files (an org logo). */
  org_id?: string
  /** For a chat attachment (M8-T03b): a channel the caller may send in now. */
  channel_id?: string
  file: File
}

/** The share of the bytes sent so far (0 to 1). */
export type UploadProgress = (sent: number) => void

/**
 * Signs and uploads `file`; resolves to the recorded file, which a consumer
 * route (the org logo) then takes. Rejects with ApiError: the API's checks
 * (`file_too_large`, `type_not_allowed`, `files_not_configured`…), or
 * `upload_refused` when the bucket says no.
 */
export async function uploadFile({ purpose, org_id, channel_id, file }: UploadInput, signal?: AbortSignal, onProgress?: UploadProgress): Promise<FileView> {
  const { file: created, upload } = await api.post<{ file: FileView; upload: Presigned }>(
    '/app/files',
    { purpose, org_id, channel_id, name: file.name, size: file.size },
    { signal },
  )
  await sendToBucket(upload, file, signal, onProgress)
  return created
}

/**
 * Sends file's bytes with a presigned PUT; rejects with `upload_refused` or a
 * network error (an abort rejects with the signal's reason). With
 * `onProgress`, over XMLHttpRequest: fetch reports no upload progress.
 */
export async function sendToBucket(upload: Presigned, file: File, signal?: AbortSignal, onProgress?: UploadProgress): Promise<void> {
  if (onProgress) return putWithProgress(upload, file, onProgress, signal)
  let res: Response
  try {
    // Cross-origin, without cookies: the URL is the credential.
    res = await fetch(upload.url, { method: upload.method, headers: upload.headers, body: file, credentials: 'omit', signal })
  } catch (err) {
    if (signal?.aborted) throw err
    throw new ApiError(0, NETWORK_ERROR, err instanceof Error ? err.message : 'network error')
  }
  if (!res.ok) throw new ApiError(res.status, UPLOAD_REFUSED, `the storage refused the upload (HTTP ${res.status})`)
}

function putWithProgress(upload: Presigned, file: File, onProgress: UploadProgress, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const abortError = () => signal?.reason ?? new DOMException('The upload was cancelled.', 'AbortError')
    if (signal?.aborted) return reject(abortError())
    const xhr = new XMLHttpRequest()
    xhr.open(upload.method, upload.url)
    // Cross-origin, without cookies: the URL is the credential.
    xhr.withCredentials = false
    for (const [k, v] of Object.entries(upload.headers)) xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    }
    const onAbort = () => xhr.abort()
    signal?.addEventListener('abort', onAbort, { once: true })
    const done = () => signal?.removeEventListener('abort', onAbort)
    xhr.onload = () => {
      done()
      if (xhr.status >= 200 && xhr.status < 300) resolve()
      else reject(new ApiError(xhr.status, UPLOAD_REFUSED, `the storage refused the upload (HTTP ${xhr.status})`))
    }
    xhr.onerror = () => {
      done()
      reject(new ApiError(0, NETWORK_ERROR, 'network error'))
    }
    xhr.onabort = () => {
      done()
      reject(abortError())
    }
    xhr.send(file)
  })
}

/** Where a file is shown or downloaded from (`<img src>`, a link). */
export const fileUrl = (id: string) => `/app/files/${encodeURIComponent(id)}`

/** Storage taken by one org or one professor (GET /app/admin/files/usage). */
export interface Usage {
  org_id?: string
  account_id?: string
  files: number
  bytes: number
}

export const usageQuery = queryOptions({
  queryKey: ['admin', 'files', 'usage'] as const,
  queryFn: ({ signal }) => api.get<{ orgs: Usage[]; professors: Usage[] }>('/app/admin/files/usage', { signal }),
})
