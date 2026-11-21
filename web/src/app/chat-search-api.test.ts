import { describe, expect, it } from 'vitest'
import { chatSearchPath } from './chat-search-api'

describe('chatSearchPath', () => {
  it('encodes the query and sends only the filters that are set', () => {
    expect(chatSearchPath('c 1', { q: 'tri fusion' })).toBe('/app/classes/c%201/chat/search?q=tri+fusion')
    expect(chatSearchPath('c', { q: 'a&b', scope: 'files', from: 'u', since: '2026-01-01T00:00:00Z', limit: 5 })).toBe(
      '/app/classes/c/chat/search?q=a%26b&scope=files&from=u&since=2026-01-01T00%3A00%3A00Z&limit=5',
    )
  })
})
