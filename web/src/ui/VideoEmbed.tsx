// A course video (M2-T05): the provider's embed URL (YouTube through
// youtube-nocookie.com, Vimeo's player, a Drive preview; the API builds it)
// in a sandboxed iframe, 16:9, inline on a phone. The sandbox allows what
// the players need (their scripts and origin, fullscreen, popups to the
// provider's own page) and nothing else: no top navigation, no forms. The
// CSP frame-src lists these hosts only (VIDEO_FRAME_SRC).
import { cn } from './cn'

export function VideoEmbed({ testId, src, title, className }: { testId: string; src: string; title: string; className?: string }) {
  return (
    <div data-testid={testId} className={cn('relative aspect-video w-full overflow-hidden rounded-xl border border-border bg-surface-muted', className)}>
      <iframe
        data-testid={`${testId}-frame`}
        src={src}
        title={title}
        loading="lazy"
        referrerPolicy="strict-origin-when-cross-origin"
        sandbox="allow-scripts allow-same-origin allow-presentation allow-popups allow-popups-to-escape-sandbox"
        allow="encrypted-media; fullscreen; picture-in-picture"
        allowFullScreen
        className="absolute inset-0 size-full border-0"
      />
    </div>
  )
}
