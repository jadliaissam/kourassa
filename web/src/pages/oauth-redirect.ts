// The server only returns https redirects or http to a loopback host; the
// page checks it again before leaving.
export function safeClientRedirect(to: string): boolean {
  try {
    const u = new URL(to)
    if (u.protocol === 'https:') return true
    return u.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(u.hostname)
  } catch {
    return false
  }
}
