// The phone shell of the Discussion (UX3-T07; artboards MobileDiscussion,
// MobileChat, MobileSearch, MobileReport, MobileReportReview): below 768 px each
// screen of the flow (conversations, a thread, the search, the reports review)
// is a full-screen layer over the class page, with its own bar and a back
// button, as the artboards draw them. The layer follows the visual viewport, so
// the composer stays above the virtual keyboard.
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '../i18n/i18n-context'
import { BottomSheet } from '../ui/BottomSheet'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { lockScroll } from '../ui/useOverlay'

/** The visible part of the screen while the virtual keyboard is up (null: no keyboard, the layer fills the dynamic viewport). */
function useKeyboardBox(): { top: number; height: number } | null {
  const [box, setBox] = useState<{ top: number; height: number } | null>(null)
  useEffect(() => {
    const vv = window.visualViewport
    if (!vv) return
    // A pinch zoom changes the visual viewport too: only the keyboard (scale 1) moves the layer.
    const update = () => {
      if (vv.scale !== 1 && vv.scale !== undefined) return
      setBox(window.innerHeight - vv.height > 100 ? { top: vv.offsetTop, height: vv.height } : null)
    }
    update()
    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    return () => {
      vv.removeEventListener('resize', update)
      vv.removeEventListener('scroll', update)
    }
  }, [])
  return box
}

/**
 * A full-screen layer on the body (above the shell's header and bottom nav, below
 * the toasts and dialogs). The page behind does not scroll. The impersonation
 * banner (--banner-h) stays visible above it.
 */
export function PhoneScreen({ testId, label, children }: { testId: string; label: string; children: ReactNode }) {
  const box = useKeyboardBox()
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => lockScroll(), [])
  // The page behind is inert (focus, reading order, taps) while a screen is open; the toasts sit beside the shell and stay usable.
  useEffect(() => {
    const shell = document.querySelector('[data-app-shell]')
    shell?.setAttribute('inert', '')
    return () => shell?.removeAttribute('inert')
  }, [])
  // A new screen starts at its back button (else the layer itself).
  useEffect(() => {
    const el = ref.current
    if (!el) return
    ;(el.querySelector<HTMLElement>('button[data-testid$="-back"]') ?? el).focus({ preventScroll: true })
  }, [testId])
  return createPortal(
    <div
      ref={ref}
      tabIndex={-1}
      data-testid={testId}
      role="region"
      aria-label={label}
      style={box ? { top: `calc(var(--banner-h, 0px) + ${box.top}px)`, height: `calc(${box.height}px - var(--banner-h, 0px))`, bottom: 'auto' } : undefined}
      className="fixed inset-x-0 top-[var(--banner-h,0px)] bottom-0 z-30 flex flex-col overflow-hidden bg-surface text-fg outline-hidden"
    >
      {children}
    </div>,
    document.body,
  )
}

interface PhoneBarProps {
  /** Parts: `-back` (+ `-back-icon`), `-text`, `-title`, `-subtitle`, `-actions`. */
  testId: string
  back: { label: string; onClick: () => void }
  /** Before the title: the conversation's tile or avatar. */
  leading?: ReactNode
  title: string
  subtitle?: ReactNode
  /** The title's direction follows its text (a student's name). */
  titleDir?: 'auto'
  actions?: ReactNode
}

/** The bar of a phone thread, search result or review: 44 px back, the title over a muted line, trailing 44 px actions; the top grows with the safe area. */
export function PhoneBar({ testId, back, leading, title, subtitle, titleDir, actions }: PhoneBarProps) {
  return (
    <header data-testid={testId} className="flex shrink-0 items-center gap-2 border-b border-border bg-surface pe-2 ps-1 pb-2 pt-[max(0.5rem,env(safe-area-inset-top))]">
      <IconButton testId={`${testId}-back`} label={back.label} icon="chevronLeft" size="lg" mirror onClick={back.onClick} />
      {leading}
      <div data-testid={`${testId}-text`} className="min-w-0 flex-1">
        <h2 data-testid={`${testId}-title`} dir={titleDir} className="truncate font-display text-title-2">
          {title}
        </h2>
        {subtitle && (
          <div data-testid={`${testId}-subtitle`} className="flex items-center gap-1.5 truncate text-caption text-fg-muted">
            {subtitle}
          </div>
        )}
      </div>
      {actions && (
        <div data-testid={`${testId}-actions`} className="flex shrink-0 items-center">
          {actions}
        </div>
      )}
    </header>
  )
}

/** A conversation's tile in a bar: the class's icon (accent r12) or whatever `children` draws (an avatar). */
export function ClassTile({ testId }: { testId: string }) {
  return (
    <span data-testid={testId} className={cn('grid size-10 shrink-0 place-items-center rounded-xl bg-accent text-brand-fg')}>
      <Icon testId={`${testId}-icon`} name="users" size={20} />
    </span>
  )
}

interface PhoneThreadProps {
  testId: string
  back: () => void
  leading: ReactNode
  title: string
  subtitle: ReactNode
  /** The pinned banner and any notice between the bar and the thread. */
  banner?: ReactNode
  /** The conversation (fills the rest). */
  children: ReactNode
  /** The details sheet's content (the ⓘ button of the bar). */
  details: ReactNode
  detailsOpen: boolean
  onDetails: (open: boolean) => void
}

/** MobileChat: the bar (back, tile, title, online line, ⓘ), the banner, the thread and its composer, and the details in a sheet. */
export function PhoneThread(p: PhoneThreadProps) {
  const { t } = useI18n()
  return (
    <>
      <PhoneBar
        testId={`${p.testId}-bar`}
        back={{ label: t('discussion.phone.back'), onClick: p.back }}
        leading={p.leading}
        title={p.title}
        subtitle={p.subtitle}
        titleDir="auto"
        actions={<IconButton testId={`${p.testId}-info`} label={t('discussion.details')} icon="info" size="lg" tone="muted" onClick={() => p.onDetails(true)} />}
      />
      {p.banner}
      <div data-testid={`${p.testId}-body`} className="flex min-h-0 flex-1 flex-col">
        {p.children}
      </div>
      <BottomSheet testId={`${p.testId}-details`} open={p.detailsOpen} onClose={() => p.onDetails(false)} title={t('discussion.details')} closeLabel={t('common.close')}>
        {p.details}
      </BottomSheet>
    </>
  )
}
