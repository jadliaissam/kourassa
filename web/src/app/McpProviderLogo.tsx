import { useState } from 'react'
import { cn } from '../ui/cn'
import type { McpProviderRef } from './mcp-api'

/**
 * An accepted AI provider's logo as the admin set it (never the client's
 * own), else, or when it does not load (the page's CSP allows images from
 * Kourassa only), the provider's initial on a tile.
 */
export function McpProviderLogo({ testId, provider, size = 'md' }: { testId: string; provider: Pick<McpProviderRef, 'name' | 'logo_url'>; size?: 'sm' | 'md' | 'lg' }) {
  const [failed, setFailed] = useState(false)
  const box = size === 'lg' ? 'size-12 rounded-xl text-lg' : size === 'sm' ? 'size-7 rounded-md text-xs' : 'size-9 rounded-lg text-sm'
  if (provider.logo_url && !failed) {
    return (
      <img
        data-testid={testId}
        src={provider.logo_url}
        alt=""
        referrerPolicy="no-referrer"
        className={cn(box, 'shrink-0 border border-border bg-surface object-contain')}
        onError={() => setFailed(true)}
      />
    )
  }
  return (
    <span data-testid={testId} aria-hidden="true" className={cn(box, 'flex shrink-0 items-center justify-center bg-accent-soft font-semibold text-accent')}>
      {[...provider.name.trim()][0]?.toUpperCase() ?? '?'}
    </span>
  )
}
