// Rendered Markdown (M2-T01). A lazy chunk: import it with React.lazy. The
// container carries the testid; the nodes inside come from the professor's
// text and carry none (ROADMAP issue 19).
import { useMemo } from 'react'
import { cn } from '../ui/cn'
import { PROSE } from './prose'
import { renderMarkdown } from './render'

export default function Markdown({ testId, source, className }: { testId: string; source: string; className?: string }) {
  const html = useMemo(() => renderMarkdown(source), [source])
  return <div data-testid={testId} data-user-content="" className={cn(PROSE, className)} dangerouslySetInnerHTML={{ __html: html }} />
}
