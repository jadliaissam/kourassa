// Dev-only: every design token of src/index.css (UX0-T01), for the /dev/kit
// gallery. Colors and elevation are drawn twice, in a `.light` and a `.dark`
// panel, so both themes are visible whatever the page theme is. The swatches
// paint the alias variables directly (var(--name)); the type, radius and font
// samples use the utilities pages use.
import type { CSSProperties } from 'react'
import { cn } from '../ui/cn'

const COLOR_GROUPS: { id: string; title: string; names: string[] }[] = [
  {
    id: 'surfaces',
    title: 'Surfaces and lines',
    names: ['canvas', 'surface', 'surface-muted', 'surface-subtle', 'border', 'divider', 'border-strong', 'border-input-strong', 'neutral-subtle', 'border-input'],
  },
  { id: 'text', title: 'Text', names: ['fg', 'fg-secondary', 'fg-muted', 'inverse', 'inverse-fg', 'inverse-danger', 'inverse-danger-fg', 'segmented-track', 'switch-off', 'radio-ring'] },
  {
    id: 'accent',
    title: 'Accent',
    names: [
      'accent',
      'accent-hover',
      'link',
      'link-hover',
      'accent-fg-strong',
      'accent-subtle',
      'accent-soft',
      'accent-soft-strong',
      'accent-bright',
      'accent-muted',
      'switch-on',
      'brand',
      'brand-strong',
      'brand-hover',
      'brand-subtle',
      'brand-fg',
      'ring',
    ],
  },
  {
    id: 'status',
    title: 'Status',
    names: [
      'success',
      'success-fg',
      'success-subtle',
      'success-soft',
      'warning',
      'warning-bright',
      'warning-fg',
      'warning-subtle',
      'todo-fg',
      'todo-subtle',
      'danger',
      'danger-hover',
      'danger-fg',
      'danger-subtle',
      'danger-subtle-alt',
      'danger-border',
      'danger-faint',
      'warning-banner',
      'warning-banner-fg',
      'warning-banner-border',
      'danger-banner-fg',
      'mark',
      'mark-fg',
      'cyan-fg',
      'cyan-subtle',
      'draft',
      'orange',
      'count-alert',
      'teal',
      'teal-fg',
    ],
  },
  { id: 'category', title: 'Categories', names: ['category-cc', 'category-tp', 'category-exam'] },
  { id: 'data', title: 'Data display', names: ['row-selected', 'chart-low'] },
  {
    id: 'projection',
    title: 'Projection and scrim',
    names: ['projection-bg', 'projection-surface', 'projection-fg', 'projection-fg-muted', 'projection-ring', 'projection-code', 'projection-success-bg', 'projection-success', 'projection-success-fg', 'projection-warning-bg', 'projection-warning', 'scrim', 'paper'],
  },
  { id: 'live', title: 'Open-session banner', names: ['live', 'live-fg', 'live-bar', 'live-dot'] },
]

const AVATARS = ['peach', 'green', 'indigo', 'pink', 'blue', 'sand']

// [foreground, background] pairs, as contrast.test.ts checks them.
const PAIRS: [string, string][] = [
  ['fg', 'canvas'],
  ['fg-secondary', 'surface'],
  ['fg-secondary', 'neutral-subtle'],
  ['fg-muted', 'surface-muted'],
  ['accent', 'surface'],
  ['link', 'surface'],
  ['accent-fg-strong', 'accent-subtle'],
  ['brand-fg', 'brand'],
  ['inverse-fg', 'inverse'],
  ['success-fg', 'success-subtle'],
  ['warning-fg', 'warning-subtle'],
  ['todo-fg', 'todo-subtle'],
  ['danger-fg', 'danger-subtle'],
  ['fg', 'danger-faint'],
  ['warning-banner-fg', 'warning-banner'],
  ['mark-fg', 'mark'],
  ['danger-banner-fg', 'danger-subtle-alt'],
  ['inverse-danger-fg', 'inverse'],
  ['fg-muted', 'segmented-track'],
  ['cyan-fg', 'cyan-subtle'],
  ['projection-fg-muted', 'projection-bg'],
  ['projection-success', 'projection-success-bg'],
  ['projection-success-fg', 'projection-success-bg'],
  ['projection-warning', 'projection-warning-bg'],
]

const ELEVATIONS = ['xs', 'sm', 'md', 'lg', 'fab', 'glow']

const TYPE: { id: string; className: string; sample: string }[] = [
  { id: 'display', className: 'font-display text-display tabular-nums', sample: '14,6 /20' },
  { id: 'title-1', className: 'font-display text-title-1', sample: 'L3 Informatique — Algorithmique' },
  { id: 'title-1-m', className: 'font-display text-title-1-m', sample: 'Mon compte' },
  { id: 'title-root', className: 'font-display text-title-root', sample: 'Classes' },
  { id: 'title-2', className: 'font-display text-title-2', sample: 'Devoirs' },
  { id: 'title-dialog', className: 'font-display text-title-dialog', sample: 'Importer des étudiants' },
  { id: 'title-3', className: 'font-display text-title-3', sample: 'Sections épinglées' },
  { id: 'heading-lg', className: 'text-heading-lg', sample: 'Présence par séance' },
  { id: 'heading', className: 'text-heading', sample: 'À traiter' },
  { id: 'body', className: 'text-body', sample: 'Prochaine séance : jeudi 20 novembre, 10:00, salle B12.' },
  { id: 'body-sm', className: 'text-body-sm', sample: '36 rendus sur 38 · 11 à noter' },
  { id: 'caption', className: 'text-caption font-semibold text-fg-muted', sample: 'Adresse e-mail' },
  { id: 'micro', className: 'text-micro font-semibold', sample: 'En retard' },
  { id: 'overline', className: 'text-overline text-fg-muted', sample: 'MESSAGES PRIVÉS' },
  { id: 'overline-date', className: 'text-overline-date text-fg-muted', sample: 'JEU 20 NOV' },
  { id: 'initials-xs', className: 'text-initials-xs font-semibold', sample: 'SB (avatar 22)' },
  { id: 'initials-sm', className: 'text-initials-sm font-semibold', sample: 'SB (avatar 26-28)' },
  { id: 'initials', className: 'text-initials font-semibold', sample: 'SB (avatar 30)' },
  { id: 'initials-xl', className: 'font-display text-initials-xl font-semibold', sample: 'NB (avatar 72)' },
]

const RADII: { id: string; className: string }[] = [
  { id: '4xs', className: 'rounded-4xs' },
  { id: '3xs', className: 'rounded-3xs' },
  { id: '2xs', className: 'rounded-2xs' },
  { id: 'code', className: 'rounded-code' },
  { id: 'xs', className: 'rounded-xs' },
  { id: 'sm', className: 'rounded-sm' },
  { id: 'tile-sm', className: 'rounded-tile-sm' },
  { id: 'control-sm', className: 'rounded-control-sm' },
  { id: 'md', className: 'rounded-md' },
  { id: 'control', className: 'rounded-control' },
  { id: 'lg', className: 'rounded-lg' },
  { id: 'control-lg', className: 'rounded-control-lg' },
  { id: 'xl', className: 'rounded-xl' },
  { id: '2xl', className: 'rounded-2xl' },
  { id: '3xl', className: 'rounded-3xl' },
  { id: 'dialog', className: 'rounded-dialog' },
  { id: 'bubble', className: 'rounded-3xl rounded-ss-2xs' },
  { id: 'sheet', className: 'rounded-t-sheet' },
  { id: 'pill', className: 'rounded-pill' },
]

const FONTS: { id: string; className: string; sample: string }[] = [
  { id: 'inter-400', className: 'font-sans font-normal', sample: 'Inter 400 — Les étudiants ont rendu 36 devoirs.' },
  { id: 'inter-500', className: 'font-sans font-medium', sample: 'Inter 500 — Les étudiants ont rendu 36 devoirs.' },
  { id: 'inter-600', className: 'font-sans font-semibold', sample: 'Inter 600 — Les étudiants ont rendu 36 devoirs.' },
  { id: 'inter-700', className: 'font-sans font-bold', sample: 'Inter 700 — Les étudiants ont rendu 36 devoirs.' },
  { id: 'grotesk-500', className: 'font-display font-medium', sample: 'Space Grotesk 500 — 87 % de présence' },
  { id: 'grotesk-600', className: 'font-display font-semibold', sample: 'Space Grotesk 600 — 87 % de présence' },
  { id: 'grotesk-700', className: 'font-display font-bold', sample: 'Space Grotesk 700 — Kourassa' },
  { id: 'mono-500', className: 'font-mono font-medium', sample: 'JetBrains Mono 500 — ⌘K · .pdf · 0123456789' },
  { id: 'mono-700', className: 'font-mono font-bold', sample: 'JetBrains Mono 700 — M P E 8 N W M 6' },
  { id: 'arabic', className: 'font-sans', sample: 'العربية — حضر 36 طالبًا من أصل 38' },
]

const fill = (name: string): CSSProperties => ({ background: `var(--${name})` })

function ThemePanel({ theme }: { theme: 'light' | 'dark' }) {
  const id = `kit-tokens-${theme}`
  return (
    <div data-testid={id} className={cn(theme, 'flex min-w-0 flex-1 flex-col gap-4 rounded-3xl border border-border bg-canvas p-4 text-fg')}>
      <h3 data-testid={`${id}-title`} className="text-heading">
        {theme === 'light' ? 'Light' : 'Dark'}
      </h3>
      {COLOR_GROUPS.map((g) => (
        <div key={g.id} data-testid={`${id}-${g.id}`} className="flex flex-col gap-2">
          <h4 data-testid={`${id}-${g.id}-title`} className="text-overline text-fg-muted">
            {g.title.toUpperCase()}
          </h4>
          <ul data-testid={`${id}-${g.id}-list`} className="grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-2">
            {g.names.map((n) => (
              <li key={n} data-testid={`${id}-swatch-${n}`} className="flex items-center gap-2">
                <span data-testid={`${id}-swatch-${n}-chip`} aria-hidden="true" className="size-6 shrink-0 rounded-sm border border-border" style={fill(n)} />
                <code data-testid={`${id}-swatch-${n}-name`} className="truncate font-mono text-micro">
                  {n}
                </code>
              </li>
            ))}
          </ul>
        </div>
      ))}
      <div data-testid={`${id}-avatars`} className="flex flex-col gap-2">
        <h4 data-testid={`${id}-avatars-title`} className="text-overline text-fg-muted">
          AVATARS
        </h4>
        <div data-testid={`${id}-avatars-list`} className="flex flex-wrap gap-2">
          {AVATARS.map((t) => (
            <span
              key={t}
              data-testid={`${id}-avatar-${t}`}
              title={`avatar-${t}`}
              className="flex size-8 items-center justify-center rounded-full text-micro font-semibold"
              style={{ background: `var(--avatar-${t})`, color: `var(--avatar-${t}-fg)` }}
            >
              {t.slice(0, 2).toUpperCase()}
            </span>
          ))}
        </div>
      </div>
      <div data-testid={`${id}-pairs`} className="flex flex-col gap-2">
        <h4 data-testid={`${id}-pairs-title`} className="text-overline text-fg-muted">
          TEXT PAIRS
        </h4>
        <ul data-testid={`${id}-pairs-list`} className="flex flex-wrap gap-2">
          {PAIRS.map(([fg, bg]) => (
            <li
              key={`${fg}-${bg}`}
              data-testid={`${id}-pair-${fg}-on-${bg}`}
              className="rounded-sm border border-border px-2 py-1 text-body-sm"
              style={{ background: `var(--${bg})`, color: `var(--${fg})` }}
            >
              {fg} / {bg}
            </li>
          ))}
        </ul>
      </div>
      <div data-testid={`${id}-elevation`} className="flex flex-col gap-2">
        <h4 data-testid={`${id}-elevation-title`} className="text-overline text-fg-muted">
          ELEVATION
        </h4>
        <ul data-testid={`${id}-elevation-list`} className="flex flex-wrap gap-4">
          {ELEVATIONS.map((e) => (
            <li
              key={e}
              data-testid={`${id}-elevation-${e}`}
              className="flex h-14 w-24 items-center justify-center rounded-xl border border-border bg-surface font-mono text-micro"
              style={{ boxShadow: `var(--elevation-${e})` }}
            >
              {e}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}

export function KitTokens() {
  return (
    <div data-testid="kit-tokens" className="flex w-full flex-col gap-6">
      <div data-testid="kit-tokens-themes" className="flex w-full flex-col gap-4 xl:flex-row">
        <ThemePanel theme="light" />
        <ThemePanel theme="dark" />
      </div>
      <div data-testid="kit-tokens-type" className="flex flex-col gap-2">
        <h3 data-testid="kit-tokens-type-title" className="text-heading">
          Type scale
        </h3>
        {TYPE.map((t) => (
          <div key={t.id} data-testid={`kit-type-${t.id}`} className="flex flex-wrap items-baseline gap-x-4">
            <code data-testid={`kit-type-${t.id}-name`} className="w-28 shrink-0 font-mono text-micro text-fg-muted">
              text-{t.id}
            </code>
            <span data-testid={`kit-type-${t.id}-sample`} className={t.className}>
              {t.sample}
            </span>
          </div>
        ))}
      </div>
      <div data-testid="kit-tokens-fonts" className="flex flex-col gap-1">
        <h3 data-testid="kit-tokens-fonts-title" className="text-heading">
          Fonts
        </h3>
        {FONTS.map((f) => (
          <p key={f.id} data-testid={`kit-font-${f.id}`} className={cn('text-body', f.className)}>
            {f.sample}
          </p>
        ))}
      </div>
      <div data-testid="kit-tokens-radii" className="flex flex-col gap-2">
        <h3 data-testid="kit-tokens-radii-title" className="text-heading">
          Radii
        </h3>
        <ul data-testid="kit-tokens-radii-list" className="flex flex-wrap gap-3">
          {RADII.map((r) => (
            <li
              key={r.id}
              data-testid={`kit-radius-${r.id}`}
              className={cn('flex h-14 w-20 items-center justify-center border border-border-strong bg-surface-muted font-mono text-micro', r.className)}
            >
              {r.id}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}
