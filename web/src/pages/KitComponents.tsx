// Dev-only: the restyled kit primitives (UX0-T04) for the /dev/kit gallery,
// every variant drawn twice, in a `.light` and a `.dark` panel, so both
// themes are visible whatever the page theme is. Test ids carry the theme
// (`kit-light-…`, `kit-dark-…`) so the two copies never collide. Strings are
// the artboards' French samples; the real app translates them.
import { useState, type ReactNode } from 'react'
import { Avatar, AvatarStack, type AvatarSize } from '../ui/Avatar'
import { AVATAR_TONES } from '../ui/avatar-tone'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import type { ButtonVariant } from '../ui/button-styles'
import { Card, CardHeader } from '../ui/Card'
import { Checkbox, RadioGroup } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { Icon, type IconSize } from '../ui/Icon'
import { ICON_NAMES } from '../ui/icon-paths'
import { IconButton, type IconButtonSize, type IconButtonTone, type IconButtonVariant } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Kbd } from '../ui/Kbd'
import { MarkdownToolbar, type MarkdownTool } from '../ui/MarkdownToolbar'
import { Menu, MenuItem, MenuSeparator } from '../ui/Menu'
import { Highlight } from '../ui/Highlight'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { Tabs } from '../ui/Tabs'
import { Textarea } from '../ui/Textarea'

type Theme = 'light' | 'dark'

/** Draws `children` once per theme, side by side on wide screens. */
export function ThemePanels({ id, children }: { id: string; children: (p: string, theme: Theme) => ReactNode }) {
  return (
    <div data-testid={`kit-${id}-themes`} className="grid w-full gap-4 xl:grid-cols-2">
      {(['light', 'dark'] as const).map((theme) => (
        <div
          key={theme}
          data-testid={`kit-${theme}-${id}`}
          className={cn(theme, 'flex min-w-0 flex-col gap-4 rounded-3xl border border-border bg-canvas p-4 text-fg')}
        >
          <p data-testid={`kit-${theme}-${id}-theme`} className="text-overline text-fg-muted">
            {theme === 'light' ? 'CLAIR' : 'SOMBRE'}
          </p>
          {children(`kit-${theme}-${id}`, theme)}
        </div>
      ))}
    </div>
  )
}

export function Row({ testId, label, children }: { testId: string; label: string; children: ReactNode }) {
  return (
    <div data-testid={testId} className="flex flex-col gap-2">
      <p data-testid={`${testId}-label`} className="text-caption font-semibold text-fg-muted">
        {label}
      </p>
      <div data-testid={`${testId}-items`} className="flex flex-wrap items-center gap-2">
        {children}
      </div>
    </div>
  )
}

const BUTTON_VARIANTS: ButtonVariant[] = ['primary', 'dark', 'secondary', 'soft', 'ghost', 'danger-text', 'danger-outline', 'danger']

export function KitButtons() {
  return (
    <ThemePanels id="buttons">
      {(p) => (
        <>
          {(['md', 'sm'] as const).map((size) => (
            <Row key={size} testId={`${p}-${size}`} label={size === 'md' ? 'md · 40px' : 'sm · 34px'}>
              {BUTTON_VARIANTS.map((v) => (
                <Button key={v} testId={`${p}-${size}-${v}`} variant={v} size={size} icon={v === 'primary' ? 'play' : v === 'dark' ? 'plus' : undefined}>
                  {v === 'primary' ? 'Démarrer une séance' : v === 'dark' ? 'Créer' : v === 'danger-text' || v === 'danger-outline' ? 'Retirer' : v === 'soft' ? 'Valider' : v}
                </Button>
              ))}
            </Row>
          ))}
          <Row testId={`${p}-states`} label="États">
            <Button testId={`${p}-loading`} loading>
              Enregistrer
            </Button>
            <Button testId={`${p}-disabled`} variant="secondary" disabled>
              Désactivé
            </Button>
            <Button testId={`${p}-hero`} size="hero" icon="play">
              Démarrer une séance
            </Button>
            <Button testId={`${p}-chevron`} variant="secondary" iconEnd="chevronDown">
              Exporter
            </Button>
          </Row>
          <Row testId={`${p}-on-dark`} label="on-dark (barre de sélection)">
            <div data-testid={`${p}-selection-bar`} className="flex w-full flex-wrap items-center gap-2 rounded-lg bg-inverse px-3 py-2 text-inverse-fg">
              <span data-testid={`${p}-selection-count`} className="me-2 text-body-sm font-semibold">
                2 sélectionnés
              </span>
              <Button testId={`${p}-on-dark-group`} variant="on-dark" size="sm" icon="users">
                Ajouter au groupe
              </Button>
              <Button testId={`${p}-on-dark-message`} variant="on-dark" size="sm" icon="message">
                Message
              </Button>
              <IconButton testId={`${p}-on-dark-clear`} label="Effacer la sélection" icon="close" variant="on-dark" size="sm" className="ms-auto" />
            </div>
          </Row>
          <Row testId={`${p}-lg`} label="lg · 48px (téléphone, pleine largeur)">
            <div data-testid={`${p}-lg-bar`} className="flex w-full max-w-sm gap-2">
              <Button testId={`${p}-lg-secondary`} variant="secondary" size="lg">
                Annuler
              </Button>
              <Button testId={`${p}-lg-primary`} size="lg">
                Publier
              </Button>
            </div>
          </Row>
        </>
      )}
    </ThemePanels>
  )
}

const ICON_BUTTONS: { size: IconButtonSize; variant: IconButtonVariant; tone: IconButtonTone; icon: 'more' | 'bell' | 'minus' | 'plus' | 'send' | 'chevronLeft' | 'trash' }[] = [
  { size: 'md', variant: 'ghost', tone: 'default', icon: 'bell' },
  { size: 'lg', variant: 'ghost', tone: 'default', icon: 'chevronLeft' },
  { size: 'sm', variant: 'ghost', tone: 'muted', icon: 'more' },
  { size: 'sm', variant: 'ghost', tone: 'danger', icon: 'trash' },
  { size: 'xs', variant: 'secondary', tone: 'danger', icon: 'minus' },
  { size: 'xs', variant: 'secondary', tone: 'success', icon: 'plus' },
  { size: 'lg', variant: 'primary', tone: 'default', icon: 'send' },
]

export function KitIconButtons() {
  return (
    <ThemePanels id="icon-buttons">
      {(p) => (
        <Row testId={`${p}-all`} label="xs 30 · sm 34 · md 36 · lg 44">
          {ICON_BUTTONS.map((b, i) => (
            <IconButton
              key={i}
              testId={`${p}-${i}`}
              label={`${b.icon} ${b.size}`}
              icon={b.icon}
              size={b.size}
              variant={b.variant}
              tone={b.tone}
              round={b.variant === 'primary'}
              mirror={b.icon === 'chevronLeft'}
            />
          ))}
          <IconButton testId={`${p}-disabled`} label="Désactivé" icon="pencil" variant="secondary" disabled />
        </Row>
      )}
    </ThemePanels>
  )
}

function FieldsDemo({ p }: { p: string }) {
  const [title, setTitle] = useState('Examen final')
  const [body, setBody] = useState('Quelle structure utilise-t-on pour un parcours en profondeur **itératif** ?')
  const [group, setGroup] = useState('all')
  const [mode, setMode] = useState('best')
  const tools: { tool: MarkdownTool; label: string }[] = [
    { tool: 'bold', label: 'Gras' },
    { tool: 'list', label: 'Liste' },
    { tool: 'link', label: 'Lien' },
    { tool: 'code', label: 'Code' },
    { tool: 'formula', label: 'Formule' },
    { tool: 'image', label: 'Image' },
  ]
  return (
    <div data-testid={`${p}-grid`} className="grid gap-4 sm:grid-cols-2">
      <Input testId={`${p}-title`} label="Titre" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={120} counter />
      <Input testId={`${p}-error`} label="Barème" defaultValue="25" error="Entre 1 et 20." />
      <Select
        testId={`${p}-select`}
        label="Catégorie"
        defaultValue="cc"
        options={[
          { value: 'cc', label: 'Contrôle continu' },
          { value: 'tp', label: 'Travaux pratiques' },
          { value: 'exam', label: 'Examen' },
        ]}
      />
      <Input testId={`${p}-disabled`} label="Code" defaultValue="MPE8NWM6" disabled hint="Généré automatiquement." />
      <div data-testid={`${p}-wide`} className="sm:col-span-2">
        <Textarea
          testId={`${p}-textarea`}
          label="Énoncé"
          value={body}
          onChange={(e) => setBody(e.target.value)}
          maxLength={2000}
          counter
          rows={4}
          className="font-mono text-body-sm"
          toolbar={<MarkdownToolbar testId={`${p}-toolbar`} label="Mise en forme" tools={tools} onTool={() => {}} />}
        />
      </div>
      <div data-testid={`${p}-chips`} className="flex flex-wrap items-center gap-2">
        <Select
          testId={`${p}-chip`}
          variant="chip"
          label="Groupe"
          value={group}
          onChange={(e) => setGroup(e.target.value)}
          options={[
            { value: 'all', label: 'Groupe : tous' },
            { value: 'td1', label: 'Groupe : TD1' },
          ]}
        />
        <Select testId={`${p}-chip-month`} variant="chip" label="Mois" defaultValue="11" options={[{ value: '11', label: 'Novembre' }]} />
      </div>
      <div data-testid={`${p}-choices`} className="flex flex-col gap-3">
        <Checkbox testId={`${p}-check`} label="Prévenir les étudiants" hint="Un e-mail aux étudiants qui l’ont activé." defaultChecked />
        <Checkbox testId={`${p}-check-off`} label="Exclure des moyennes" />
      </div>
      <RadioGroup
        testId={`${p}-radios`}
        legend="Note retenue"
        name={`${p}-mode`}
        value={mode}
        onChange={setMode}
        options={[
          { value: 'best', label: 'La meilleure', hint: 'Entre la session normale et le rattrapage.' },
          { value: 'avg', label: 'La moyenne des deux' },
          { value: 'last', label: 'La dernière', disabled: true },
        ]}
      />
    </div>
  )
}

export function KitFields() {
  return <ThemePanels id="fields">{(p) => <FieldsDemo p={p} />}</ThemePanels>
}

function SearchDemo({ p }: { p: string }) {
  const [q, setQ] = useState('')
  const [q2, setQ2] = useState('Salma')
  return (
    <div data-testid={`${p}-list`} className="flex flex-col gap-3">
      <SearchField testId={`${p}-header`} label="Rechercher" placeholder="Rechercher un étudiant, un devoir, un support…" value={q} onChange={setQ} shortcut="⌘K" clearLabel="Effacer la recherche" className="max-w-111" />
      <SearchField testId={`${p}-bordered`} label="Rechercher un étudiant" placeholder="Nom, e-mail ou Apogée" variant="bordered" size="lg" value={q2} onChange={setQ2} clearLabel="Effacer la recherche" className="max-w-75" />
      <SearchField testId={`${p}-md`} label="Rechercher un quiz" placeholder="Rechercher un quiz" size="md" value="" onChange={() => {}} className="max-w-65" />
      <SearchField testId={`${p}-pill`} label="Rechercher dans la conversation" placeholder="Rechercher dans la conversation" pill size="md" value="" onChange={() => {}} className="max-w-75" />
      <p data-testid={`${p}-highlight`} className="text-body-sm">
        <Highlight testId={`${p}-highlight-text`} parts={[{ text: 'Le ', mark: false }, { text: 'tri fusion', mark: true }, { text: ' est stable.', mark: false }]} />
      </p>
      <p data-testid={`${p}-kbd`} className="flex items-center gap-2 text-body-sm text-fg-muted">
        Raccourci <Kbd testId={`${p}-kbd-k`}>⌘K</Kbd> <Kbd testId={`${p}-kbd-esc`}>Échap</Kbd>
      </p>
    </div>
  )
}

export function KitSearch() {
  return <ThemePanels id="search">{(p) => <SearchDemo p={p} />}</ThemePanels>
}

export function KitMenus() {
  return (
    <ThemePanels id="menus">
      {(p) => (
        <div data-testid={`${p}-row`} className="flex min-h-72 items-start gap-4">
          <Menu testId={`${p}-row-menu`} label="Actions pour Salma Bennani" trigger={<Icon testId={`${p}-row-menu-icon`} name="more" size={18} />} triggerClassName="size-8.5 rounded-sm text-fg-muted hover:bg-surface-muted" align="start">
            {(close) => (
              <>
                <MenuItem testId={`${p}-profile`} icon="users" onSelect={() => {}} close={close}>
                  Voir le profil
                </MenuItem>
                <MenuItem testId={`${p}-dm`} icon="lock" onSelect={() => {}} close={close}>
                  Message privé
                </MenuItem>
                <MenuItem testId={`${p}-group`} icon="swap" onSelect={() => {}} close={close}>
                  Changer de groupe
                </MenuItem>
                <MenuSeparator testId={`${p}-sep`} />
                <MenuItem testId={`${p}-remove`} icon="trash" tone="danger" onSelect={() => {}} close={close}>
                  Retirer de la classe
                </MenuItem>
              </>
            )}
          </Menu>
          <p data-testid={`${p}-hint`} className="text-caption text-fg-muted">
            Ouvrir le menu : clic, Entrée ou ↓ ; Échap le ferme.
          </p>
        </div>
      )}
    </ThemePanels>
  )
}

const BADGE_TONES: BadgeTone[] = ['neutral', 'accent', 'success', 'warning', 'todo', 'danger', 'dark', 'pink', 'blue', 'cyan']
const BADGE_SAMPLES: Record<BadgeTone, string> = {
  neutral: 'Brouillon',
  accent: 'Prolongé',
  brand: 'Prolongé',
  success: 'Ouvert',
  warning: 'En retard',
  todo: '11 à noter',
  danger: 'Non rendu',
  dark: 'Examen',
  pink: 'TD1',
  blue: 'TP2',
  cyan: 'QCM',
}

export function KitBadges() {
  return (
    <ThemePanels id="badges">
      {(p) => (
        <>
          <Row testId={`${p}-pills`} label="Pastilles (22px, r999, 11px)">
            {BADGE_TONES.map((t) => (
              <Badge key={t} testId={`${p}-pill-${t}`} tone={t}>
                {BADGE_SAMPLES[t]}
              </Badge>
            ))}
          </Row>
          <Row testId={`${p}-dots`} label="StatusPill (point 6px) et icône">
            <StatusPill testId={`${p}-status-open`} tone="success">
              Ouvert
            </StatusPill>
            <StatusPill testId={`${p}-status-live`} tone="accent">
              En cours
            </StatusPill>
            <StatusPill testId={`${p}-status-late`} tone="warning">
              Retard · à noter
            </StatusPill>
            <Badge testId={`${p}-icon-lock`} icon="lock">
              Verrouillé
            </Badge>
            <Badge testId={`${p}-icon-check`} icon="check" tone="success">
              Validé
            </Badge>
          </Row>
          <Row testId={`${p}-tags`} label="Étiquettes (22px, r6, 12px)">
            {(['pink', 'blue', 'accent', 'success', 'warning'] as const).map((t) => (
              <Badge key={t} testId={`${p}-tag-${t}`} tone={t} shape="tag">
                {t === 'pink' ? 'TD1' : t === 'blue' ? 'TP2' : t === 'accent' ? 'Amphi' : t === 'success' ? 'Validé' : 'Rattrapage'}
              </Badge>
            ))}
          </Row>
        </>
      )}
    </ThemePanels>
  )
}

const AVATAR_SIZES: AvatarSize[] = [22, 26, 28, 30, 32, 34, 36, 40, 72]
const PEOPLE = [
  { key: 'm-salma', name: 'Salma Bennani' },
  { key: 'm-yasmine', name: 'Yasmine Lahlou' },
  { key: 'm-youssef', name: 'Youssef Alaoui' },
  { key: 'm-omar', name: 'Omar Berrada' },
  { key: 'm-imane', name: 'Imane Kettani' },
  { key: 'm-hamza', name: 'Hamza Mouline' },
  ...Array.from({ length: 6 }, (_, i) => ({ key: `m-extra-${i}`, name: `Étudiant ${i}` })),
]

export function KitAvatars() {
  return (
    <ThemePanels id="avatars">
      {(p) => (
        <>
          <Row testId={`${p}-sizes`} label="Tailles 22 à 72">
            {AVATAR_SIZES.map((s) => (
              <Avatar key={s} testId={`${p}-size-${s}`} name="Salma Bennani" toneKey="m-salma" size={s} />
            ))}
            <Avatar testId={`${p}-self`} name="Nadia B." size={34} self label="Nadia B." />
          </Row>
          <Row testId={`${p}-tones`} label="Tons (hash stable de l’identifiant)">
            {PEOPLE.slice(0, 6).map((m) => (
              <Avatar key={m.key} testId={`${p}-tone-${m.key}`} name={m.name} toneKey={m.key} />
            ))}
            <span data-testid={`${p}-tone-names`} className="text-caption text-fg-muted">
              {AVATAR_TONES.join(' · ')}
            </span>
          </Row>
          <Row testId={`${p}-stack`} label="Pile">
            <AvatarStack testId={`${p}-online`} people={PEOPLE} label="12 en ligne" more={(n) => `+${n} en ligne`} />
          </Row>
        </>
      )}
    </ThemePanels>
  )
}

function TabsDemo({ p }: { p: string }) {
  const [tab, setTab] = useState('overview')
  const tabs = [
    { id: 'overview', label: 'Aperçu', content: <p data-testid={`${p}-overview`}>Tableau de bord de la classe.</p> },
    { id: 'news', label: 'Annonces' },
    { id: 'discussion', label: 'Discussion', badge: { text: '4', label: '4 messages non lus' } },
    { id: 'students', label: 'Étudiants', badge: { text: '48', label: '48 étudiants', tone: 'muted' as const } },
    { id: 'attendance', label: 'Présence' },
    { id: 'supports', label: 'Supports' },
    { id: 'quiz', label: 'Quiz' },
    { id: 'assignments', label: 'Devoirs', badge: { text: '12', label: '12 à noter', tone: 'warning' as const } },
    { id: 'labs', label: 'TP' },
    { id: 'grades', label: 'Notes' },
    { id: 'settings', label: 'Réglages', end: true, icon: 'settings' as const },
  ]
  return (
    <Tabs
      testId={`${p}-class`}
      label="Sections de la classe"
      value={tab}
      onChange={setTab}
      tabs={tabs.map((t) => ({ ...t, content: t.content ?? <p data-testid={`${p}-panel-${t.id}`}>{t.label}</p> }))}
    />
  )
}

export function KitTabs() {
  return <ThemePanels id="tabs">{(p) => <TabsDemo p={p} />}</ThemePanels>
}

export function KitCards() {
  return (
    <ThemePanels id="cards">
      {(p) => (
        <div data-testid={`${p}-grid`} className="grid gap-3 sm:grid-cols-2">
          <Card testId={`${p}-panel`} variant="panel" as="section" aria-labelledby={`${p}-panel-h`}>
            <CardHeader
              testId={`${p}-panel-header`}
              titleId={`${p}-panel-h`}
              size="lg"
              title="À traiter"
              action={
                <a data-testid={`${p}-panel-link`} href="#cards" className="text-link hover:text-link-hover">
                  Tout voir
                </a>
              }
            />
            <p data-testid={`${p}-panel-text`} className="mt-2 text-body-sm text-fg-muted">
              panel · r18 · p18
            </p>
          </Card>
          <Card testId={`${p}-section`} variant="section">
            <CardHeader testId={`${p}-section-header`} title="Présence par séance" />
            <p data-testid={`${p}-section-text`} className="mt-2 text-body-sm text-fg-muted">
              section · r16 · p18
            </p>
          </Card>
          <Card testId={`${p}-kpi`} variant="kpi">
            <p data-testid={`${p}-kpi-label`} className="text-body-sm font-medium text-fg-muted">
              Présence moyenne
            </p>
            <p data-testid={`${p}-kpi-value`} className="mt-1 font-display text-display tabular-nums">
              87 %
            </p>
          </Card>
          <Card testId={`${p}-dashed`} variant="panel" dashed className="flex items-center justify-center gap-2 text-body-sm font-semibold">
            <Icon testId={`${p}-dashed-icon`} name="plus" size={16} />
            Nouvelle classe
          </Card>
        </div>
      )}
    </ThemePanels>
  )
}

const ICON_SIZES: IconSize[] = [13, 14, 15, 16, 18, 20, 22]

export function KitIcons() {
  return (
    <ThemePanels id="icons">
      {(p) => (
        <>
          <div data-testid={`${p}-grid`} className="grid grid-cols-3 gap-1 sm:grid-cols-5 lg:grid-cols-7">
            {ICON_NAMES.map((name) => (
              <div data-testid={`${p}-${name}`} key={name} className="flex flex-col items-center gap-1 rounded-sm p-2 text-fg hover:bg-surface">
                <Icon testId={`${p}-${name}-icon`} name={name} size={20} />
                <span data-testid={`${p}-${name}-name`} className="text-micro text-fg-muted">
                  {name}
                </span>
              </div>
            ))}
          </div>
          <Row testId={`${p}-sizes`} label="Tailles 13 à 22">
            {ICON_SIZES.map((s) => (
              <Icon key={s} testId={`${p}-size-${s}`} name="users" size={s} />
            ))}
          </Row>
        </>
      )}
    </ThemePanels>
  )
}
