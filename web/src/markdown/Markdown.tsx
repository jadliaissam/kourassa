// Rendered Markdown (M2-T01). A lazy chunk: import it with React.lazy. The
// container carries the testid; the nodes inside come from the professor's
// text and carry none (ROADMAP issue 19).
import { useMemo } from 'react'
import { cn } from '../ui/cn'
import { PROSE } from './prose'
import { markdownHTML } from './trusted'

export default function Markdown({ testId, source, className }: { testId: string; source: string; className?: string }) {
  // TrustedHTML from the sanitize-html policy (M8-T09).
  const html = useMemo(() => markdownHTML(source), [source])
  return <div data-testid={testId} data-user-content="" className={cn(PROSE, className)} dangerouslySetInnerHTML={{ __html: html }} />
}
