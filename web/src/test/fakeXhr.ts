import { vi } from 'vitest'

/**
 * A stand-in XMLHttpRequest for the uploads with progress (api/files.ts
 * sendToBucket): records the request; the test drives progress, the answer
 * and aborts.
 */
export class FakeXhr {
  static instances: FakeXhr[] = []
  method = ''
  url = ''
  headers: Record<string, string> = {}
  body: unknown = undefined
  withCredentials = true
  status = 0
  aborted = false
  upload: { onprogress: ((e: ProgressEvent) => void) | null } = { onprogress: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null

  open(method: string, url: string) {
    this.method = method
    this.url = url
  }
  setRequestHeader(k: string, v: string) {
    this.headers[k] = v
  }
  send(body: unknown) {
    this.body = body
    FakeXhr.instances.push(this)
  }
  abort() {
    this.aborted = true
    this.onabort?.()
  }

  // --- the test's side ---
  progress(loaded: number, total: number) {
    this.upload.onprogress?.({ lengthComputable: true, loaded, total } as ProgressEvent)
  }
  respond(status: number) {
    this.status = status
    this.onload?.()
  }
}

/** Installs FakeXhr as the global (unstubbed after each test by the config); returns the class. */
export function installFakeXhr() {
  FakeXhr.instances = []
  vi.stubGlobal('XMLHttpRequest', FakeXhr)
  return FakeXhr
}

/** Resolves once `n` uploads have been sent. */
export const uploadsSent = (n: number) => vi.waitFor(() => expect(FakeXhr.instances.length).toBeGreaterThanOrEqual(n))
