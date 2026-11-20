// The courses a professor can copy from into one of their own (M10-T04c2):
// their other courses, and the courses shared with them at `copy` or `edit`
// (a `read` share is refused by the server, so it is not offered).
import { useInfiniteQuery } from '@tanstack/react-query'
import { coursesListQuery, type Course } from './courses-api'

export const sourceLabel = (c: Course): string => (c.owner ? `${c.title} — ${c.owner.display_name}` : c.title)

export function useCopySources(targetId: string, open: boolean) {
  const own = useInfiniteQuery({ ...coursesListQuery(false), enabled: open })
  // Not fatal when it fails: the professor's own courses stay offered.
  const shared = useInfiniteQuery({ ...coursesListQuery(true), enabled: open })
  const ownRows = own.data?.pages.flatMap((p) => p.courses) ?? []
  const sharedRows = (shared.data?.pages.flatMap((p) => p.courses) ?? []).filter((c) => c.access === 'copy' || c.access === 'edit')
  return {
    sources: [...ownRows, ...sharedRows].filter((c) => c.id !== targetId),
    pending: own.isPending,
    error: own.isError ? own.error : null,
    hasMore: Boolean(own.hasNextPage || shared.hasNextPage),
    fetchingMore: own.isFetchingNextPage || shared.isFetchingNextPage,
    fetchMore: () => {
      if (own.hasNextPage) void own.fetchNextPage()
      if (shared.hasNextPage) void shared.fetchNextPage()
    },
  }
}
