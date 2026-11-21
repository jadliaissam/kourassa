import type { ReactNode } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'

interface JoinPanelProps {
  /**
   * data-testid of the panel; parts are `-head`, `-title`, `-state`, `-state-dot`, `-qr`, `-caption`,
   * `-overline`, `-code`, `-link`, `-link-text`, `-link-copy`, `-actions`, `-footer`, `-footer-text`.
   */
  testId: string
  title: string
  /** The state pill's text ("Ouvert · avec validation"). */
  state: string
  /** `open`: a green dot; `closed`: a muted one. */
  stateTone: 'open' | 'closed'
  /** The QR code (a lazy QrCode, or a button around it); drawn dark on white in both themes. */
  qr: ReactNode
  /** Under the QR code ("Scannez avec l'appareil photo du téléphone"). */
  caption: string
  /** Above the code ("OU SAISISSEZ LE CODE"). */
  overline: string
  /** The code, as CodeChars. */
  code: ReactNode
  /** The link row: the text, the copy button's name and its action. */
  link: { text: string; copyLabel: string; onCopy: () => void }
  /** The two buttons under the link (Button variants `projection` and `projection-outline`). */
  actions: ReactNode
  /** The footer line ("Code créé le 2 sept. · utilisé 51 fois") and its action ("Nouveau code"). */
  footer: ReactNode
  footerAction?: ReactNode
  className?: string
}

/**
 * Main's join card (UX2-T03): the dark `projection-surface` panel (r20, p20)
 * with the title and the state pill, the QR code on a white r18 tile, the
 * code, the link row with its copy button, two actions and a footer under a
 * divider. Dark in both themes (it is drawn once, on the projection palette);
 * the content is the caller's, so the panel holds no copy of its own.
 */
export function JoinPanel({ testId, title, state, stateTone, qr, caption, overline, code, link, actions, footer, footerAction, className }: JoinPanelProps) {
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`} className={cn('flex flex-col rounded-4xl bg-projection-surface p-5 text-projection-fg', className)}>
      <div data-testid={`${testId}-head`} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="font-display text-heading-xl">
          {title}
        </h2>
        <span data-testid={`${testId}-state`} className="inline-flex h-6.5 items-center gap-1.5 rounded-pill bg-projection-fg/10 px-2.5 text-caption font-medium text-projection-fg">
          <span data-testid={`${testId}-state-dot`} aria-hidden="true" className={cn('size-1.75 rounded-full', stateTone === 'open' ? 'bg-success' : 'bg-projection-fg-muted')} />
          {state}
        </span>
      </div>
      <div data-testid={`${testId}-qr`} className="mx-auto mt-4 w-49 rounded-3xl bg-qr-light p-3.5">
        {qr}
      </div>
      <p data-testid={`${testId}-caption`} className="mt-3 text-center text-caption text-projection-fg-muted">
        {caption}
      </p>
      <p data-testid={`${testId}-overline`} className="mt-4 text-center text-micro font-semibold tracking-[0.1em] text-projection-fg-muted">
        {overline}
      </p>
      <div data-testid={`${testId}-code`} className="mt-2.5 flex justify-center">
        {code}
      </div>
      <div data-testid={`${testId}-link`} className="mt-4 flex h-11 items-center gap-2 rounded-lg border border-projection-fg/12 bg-projection-fg/6 ps-3.5 pe-1.5">
        <Icon testId={`${testId}-link-icon`} name="link" size={15} className="text-projection-fg-muted" />
        <span data-testid={`${testId}-link-text`} dir="ltr" className="min-w-0 flex-1 truncate text-start font-mono text-body-sm text-projection-fg">
          {link.text}
        </span>
        <button
          type="button"
          data-testid={`${testId}-link-copy`}
          aria-label={link.copyLabel}
          onClick={link.onCopy}
          className="flex size-8.5 shrink-0 items-center justify-center rounded-control-sm bg-projection-fg/10 text-projection-fg transition-colors duration-150 hover:bg-projection-fg/20 focus-visible:outline-2 focus-visible:outline-projection-ring motion-reduce:transition-none"
        >
          <Icon testId={`${testId}-link-copy-icon`} name="copy" size={15} />
        </button>
      </div>
      <div data-testid={`${testId}-actions`} className="mt-2.5 mb-4 grid auto-cols-fr grid-flow-col gap-2">
        {actions}
      </div>
      <div data-testid={`${testId}-footer`} className="mt-auto flex flex-wrap items-center justify-between gap-x-2 gap-y-1 border-t border-projection-fg/10 pt-3.5 text-caption text-projection-fg-muted">
        <span data-testid={`${testId}-footer-text`}>{footer}</span>
        {footerAction}
      </div>
    </section>
  )
}
