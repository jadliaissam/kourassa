// An org's, course's or class's logo or banner (MD-T03, docs/plans/MEDIA.md
// decisions 8 and 9). Decorative: the name is always written next to it. In the
// app shell, so it stays small.
import { useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { cn } from './cn'

interface MediaImageProps {
  testId: string
  /** The presigned URL of the entity's answer; null or absent: the fallback. */
  url: string | null | undefined
  /** The query that answered the URL: read again, once, when the image fails. */
  queryKey: QueryKey
  banner?: boolean
  /** In lists. */
  lazy?: boolean
  /** The size (a logo has none of its own). */
  className?: string
  /** The empty state, where there is one (the header's building icon). */
  fallback?: ReactNode
}

export function MediaImage({ testId, url, queryKey, banner, lazy, className, fallback = null }: MediaImageProps) {
  const qc = useQueryClient()
  const [failed, setFailed] = useState<string>()
  const [retried, setRetried] = useState(false)
  if (!url || url === failed) return fallback
  return (
    <img
      data-testid={testId}
      src={url}
      alt=""
      width={banner ? 1500 : 40}
      height={banner ? 500 : 40}
      loading={lazy ? 'lazy' : undefined}
      decoding="async"
      onError={() => {
        setFailed(url)
        if (!retried) {
          setRetried(true)
          void qc.invalidateQueries({ queryKey }, { cancelRefetch: false })
        }
      }}
      className={cn(
        banner
          ? 'aspect-[3/1] h-auto max-h-40 w-full rounded-xl object-cover md:max-h-56'
          : // A white tile in both themes: a dark logo would vanish.
            'shrink-0 rounded-lg border border-border bg-qr-light object-contain',
        className,
      )}
    />
  )
}
