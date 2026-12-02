// A professor deletes a student from their class permanently (M10-T07c2; spec
// docs/specs/class-members.md "Deleting a student from a class permanently").
// Server side: backend/internal/classes/member_delete.go.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { reauthenticate } from '../auth/impersonation-api'
import type { MessageKey } from '../i18n/messages'

export const DELETE_COUNT_KINDS = ['attendance', 'participation', 'justifications', 'attempts', 'grades', 'submissions', 'lab_answers', 'chat_messages', 'files'] as const
export type DeleteCountKind = (typeof DELETE_COUNT_KINDS)[number]
export type DeleteCounts = Record<DeleteCountKind, number>

export interface DeletionPreview {
  member: { id: string; account_id: string; display_name: string; alt_name?: string | null; email: string; status: 'pending' | 'active' | 'removed' | 'rejected' }
  counts: DeleteCounts
  read_only: boolean
}

const path = (classId: string, memberId: string) => `/app/classes/${encodeURIComponent(classId)}/members/${encodeURIComponent(memberId)}`

/** Never cached: the counts must be the ones at the moment the dialog opens. */
export const deletionPreviewQuery = (classId: string, memberId: string) =>
  queryOptions({
    queryKey: ['classes', 'member-deletion-preview', classId, memberId] as const,
    queryFn: ({ signal }) => api.get<DeletionPreview>(`${path(classId, memberId)}/deletion-preview`, { signal }),
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })

/**
 * The name as the server compares it: trimmed, Unicode NFC, then case-folded
 * (the server uses simple case folding; `toLowerCase` agrees for real names).
 */
export const normalizeName = (s: string) => s.normalize('NFC').trim().toLowerCase()

export const nameMatches = (typed: string, name: string) => typed.trim() !== '' && normalizeName(typed) === normalizeName(name)

/**
 * Confirms the professor's password (re-authentication, spent by the delete; a
 * refused delete does not spend it), then deletes. Irreversible. The class's
 * lists, the gradebook and the attendance figures are read again.
 */
export async function deleteMember(qc: QueryClient, classId: string, memberId: string, name: string, password: string | null): Promise<{ counts: DeleteCounts }> {
  // null: no password on the account, the session was confirmed with Google.
  if (password !== null) await reauthenticate(password)
  const res = await api.post<{ counts: DeleteCounts }>(`${path(classId, memberId)}/delete`, { confirm: name })
  // Not awaited: the caller leaves the student's page at once, which must not read its own 404 first.
  qc.removeQueries({ queryKey: ['classes', 'member', classId, memberId] })
  void qc.invalidateQueries({ queryKey: ['classes'] })
  return res
}

const ERRORS: Record<string, MessageKey> = {
  wrong_password: 'memberDelete.error.wrongPassword',
  reauth_required: 'memberDelete.error.reauth',
  confirm_mismatch: 'memberDelete.error.mismatch',
  member_busy: 'memberDelete.error.busy',
  class_read_only: 'class.error.readOnly',
  not_found: 'memberDelete.error.gone',
}

/** The message for a failed preview or delete. */
export const memberDeleteErrorKey = (err: unknown): MessageKey => errorMessageKey(err, ERRORS)
