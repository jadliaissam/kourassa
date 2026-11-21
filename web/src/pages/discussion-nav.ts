// Where the phone flow of the Discussion is (UX3-T07): the conversation list, a
// thread, the search or the reports review. The class page keeps it in the URL
// (?tab=discussion&thread=class|<member id>, &chat=search|reports, &report=<id>),
// so the browser's back button and a reload work; without a router (a component
// test) it is plain state. Desktop keeps its own state: the columns need no URL.
import { useCallback, useState } from 'react'

/** The three addresses of the flow; none set: the conversation list. */
export interface DiscussionPlace {
  /** `reports`: the reports review; `search`: the message search. */
  chat?: 'reports' | 'search'
  /** `class`, or a student's member id: the open thread. */
  thread?: string
  /** The report under review (the first open one when absent). */
  report?: string
  /** `1`: the search's result preview is open (its own history entry, so back returns to the results). */
  preview?: '1'
}

export interface DiscussionNav extends DiscussionPlace {
  /** Moves to `next`; `push` adds a history entry (a step into the flow), else the entry is replaced. */
  go: (next: DiscussionPlace, how: 'push' | 'replace') => void
  /** The bar's back arrow: history back when the previous entry is the flow's own, else a replace to `fallback`. */
  back: (fallback: DiscussionPlace) => void
}

/** The flow as state, for a tab that is not given the URL's. */
export function useLocalNav(initial: DiscussionPlace): DiscussionNav {
  const [stack, setStack] = useState<DiscussionPlace[]>([initial])
  const place = stack[stack.length - 1]!
  const go = useCallback((next: DiscussionPlace, how: 'push' | 'replace') => {
    setStack((s) => (how === 'push' ? [...s, next] : [...s.slice(0, -1), next]))
  }, [])
  const back = useCallback((fallback: DiscussionPlace) => {
    setStack((s) => (s.length > 1 ? s.slice(0, -1) : [fallback]))
  }, [])
  return { ...place, go, back }
}
