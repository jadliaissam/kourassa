// Typography for rendered Markdown (M2-T01), shared by the renderer and the editor's preview.
import { cn } from '../ui/cn'

/** Typography for rendered Markdown: theme tokens only, logical properties. */
export const PROSE = cn(
  'min-w-0 break-words text-sm leading-relaxed text-pretty text-fg',
  '[&>*+*]:mt-3',
  '[&_h1]:text-xl [&_h1]:font-semibold [&_h2]:text-lg [&_h2]:font-semibold [&_h3]:font-semibold [&_h4]:font-semibold',
  '[&_ul]:list-disc [&_ul]:ps-6 [&_ol]:list-decimal [&_ol]:ps-6 [&_li+li]:mt-1',
  '[&_a]:text-accent [&_a]:underline [&_a]:underline-offset-2',
  '[&_blockquote]:border-s-4 [&_blockquote]:border-border [&_blockquote]:ps-3 [&_blockquote]:text-fg-muted',
  '[&_hr]:border-border',
  '[&_:not(pre)>code]:rounded [&_:not(pre)>code]:bg-surface-muted [&_:not(pre)>code]:px-1 [&_:not(pre)>code]:font-mono [&_:not(pre)>code]:text-[0.9em]',
  '[&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:border [&_pre]:border-border [&_pre]:bg-surface-muted [&_pre]:p-3 [&_pre]:font-mono [&_pre]:text-xs [&_pre]:leading-relaxed',
  '[&_pre]:[direction:ltr] [&_pre]:text-start',
  '[&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_table]:border-collapse',
  '[&_th]:border [&_th]:border-border [&_th]:bg-surface-muted [&_th]:px-2 [&_th]:py-1 [&_th]:text-start [&_th]:font-semibold',
  '[&_td]:border [&_td]:border-border [&_td]:px-2 [&_td]:py-1',
  // h-auto: an image narrower than its declared width keeps its ratio.
  '[&_img]:h-auto [&_img]:max-w-full [&_img]:rounded-lg',
  // highlight.js tokens, in the theme's colors.
  '[&_.hljs-keyword]:text-accent [&_.hljs-built_in]:text-accent [&_.hljs-type]:text-accent',
  '[&_.hljs-string]:text-success-fg [&_.hljs-number]:text-warning-fg [&_.hljs-literal]:text-warning-fg',
  '[&_.hljs-comment]:text-fg-muted [&_.hljs-comment]:italic [&_.hljs-title]:font-semibold [&_.hljs-meta]:text-fg-muted',
)
