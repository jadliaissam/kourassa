// What the Discussion screen's list shares (UX3-T05): its filters and the text folding of its search.

export type DiscussionFilter = 'all' | 'unread' | 'private' | 'reported'
export const FILTERS: DiscussionFilter[] = ['all', 'unread', 'private', 'reported']

/** Lowercase, accent-free text, to narrow a list by what the professor types. */
export const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

export interface ClassRow {
  channelId: string
  unread: number
  /** The preview line and the time of its last message, when the log is held. */
  preview: string
  at: string | null
}
