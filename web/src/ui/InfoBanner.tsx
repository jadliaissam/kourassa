import type { ReactNode } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'

export type InfoBannerTone = 'warning' | 'danger' | 'info' | 'success'

const TONES: Record<InfoBannerTone, { box: string; icon: string; name: IconName; size: 18 | 20 }> = {
  // Gradebook, GradebookPublish, GradebookAddColumn: FFFBEB, F3E3B3 border, 6B3A04 text, a C2410C icon.
  warning: { box: 'border-warning-banner-border bg-warning-banner text-warning-banner-fg', icon: 'text-orange', name: 'alertTriangle', size: 18 },
  // StudentProfile, MobileStudentProfile: FEF3F2, FBD5D1 border, 7A271A text, a B42318 icon.
  danger: { box: 'border-danger-border bg-danger-subtle-alt text-danger-banner-fg', icon: 'text-danger-fg', name: 'alertTriangle', size: 20 },
  // Not drawn as a banner: the accent family of the info pills.
  info: { box: 'border-accent-soft-strong bg-accent-subtle text-accent-fg-strong', icon: 'text-accent', name: 'info', size: 18 },
  success: { box: 'border-success-soft bg-success-subtle text-success-fg', icon: 'text-success-fg', name: 'check', size: 18 },
}

interface InfoBannerProps {
  /** data-testid of the banner; parts are `${testId}-icon`, `-body`, `-title`, `-text`, `-actions`. */
  testId: string
  tone?: InfoBannerTone
  /** Bold, before the text ("Contrôle continu 2 :", "6 absences consécutives"). */
  title?: string
  children: ReactNode
  /** Links and small buttons; after the text, wrapping under it when narrow. */
  actions?: ReactNode
  /** Overrides the tone's icon. */
  icon?: IconName
  /**
   * `alert` (default for warning and danger, as drawn) announces the banner
   * when it appears; `status` politely (default for info and success); `none`
   * for a banner that is part of the page from the start and must not be read out.
   * Page-level banners present at load (a page's standing warning, a
   * profile's absence alert) pass `live="none"`: an alert role there is read
   * out on every visit. Keep the defaults for banners that appear after an
   * action or a live event.
   */
  live?: 'alert' | 'status' | 'none'
  className?: string
}

/**
 * The artboards' callout banner (UX0-T05): 1px tone border, r14, padding
 * 12px 16px (12px 14px on phones), gap 12 (10), 13px text with a bold
 * lead-in, the tone's icon, and actions that wrap under the text (the text
 * takes 360px before they do).
 */
export function InfoBanner({ testId, tone = 'warning', title, children, actions, icon, live, className }: InfoBannerProps) {
  const t = TONES[tone]
  const role = live ?? (tone === 'warning' || tone === 'danger' ? 'alert' : 'status')
  return (
    <div
      data-testid={testId}
      role={role === 'none' ? undefined : role}
      className={cn('flex items-start gap-2.5 rounded-xl md:items-center border px-3.5 py-3 text-body-sm md:gap-3 md:px-4', t.box, className)}
    >
      <Icon testId={`${testId}-icon`} name={icon ?? t.name} size={t.size} className={cn('max-md:mt-px', t.icon)} />
      <div data-testid={`${testId}-body`} className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2">
        <p data-testid={`${testId}-text`} className="min-w-0 flex-[1_1_22.5rem]">
          {title && (
            <strong data-testid={`${testId}-title`} className="font-bold">
              {title}{' '}
            </strong>
          )}
          {children}
        </p>
        {actions && (
          <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center gap-2 font-semibold">
            {actions}
          </div>
        )}
      </div>
    </div>
  )
}
