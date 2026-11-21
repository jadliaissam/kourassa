// Dev-only: /dev/shell (UX0-T06), a desktop page and a phone page built
// only from the layout pieces (PageContainer, Breadcrumb, PageHeader,
// Dialog; MobileAppHeader, StickyActionBar, MobileBottomNav, BottomSheet)
// and the kit. Below 768px (useIsPhone) the phone page fills the screen;
// from 768px the desktop page shows, with the phone page in a 390px frame
// under it. `?open=dialog` or `?open=sheet` opens the overlay on load (for
// screenshots). The rail and header come with UX1-T01.
import { useState, type ReactNode } from 'react'
import { PageContainer } from '../layouts/PageContainer'
import { PageHeader } from '../layouts/PageHeader'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { BackLink, Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { ListRow } from '../ui/ListRow'
import { MobileAppHeader } from '../ui/MobileAppHeader'
import { MobileBottomNav } from '../ui/MobileBottomNav'
import { StatCard, StatGrid } from '../ui/StatCard'
import { StickyActionBar } from '../ui/StickyActionBar'
import { useIsPhone } from '../ui/useIsPhone'
import { PHONE_NAV } from './kit-nav-samples'

const SUBMISSIONS = [
  { id: 'ib', name: 'Imane Bennani', meta: 'Rendu le 05/11 · v2', value: '16,5' },
  { id: 'ya', name: 'Youssef Amrani', meta: 'Rendu le 06/11 · en retard', value: 'À noter' },
  { id: 'sk', name: 'Salma Kettani', meta: 'Rendu le 04/11 · v1', value: '8,25' },
]

function initialOpen(): string | null {
  try {
    return new URLSearchParams(window.location.search).get('open')
  } catch {
    return null
  }
}

function Submissions({ p }: { p: string }) {
  return (
    <Card testId={`${p}-card`} variant="section" as="section" padding="none">
      <CardHeader testId={`${p}-card-header`} title="Rendus à noter" className="px-4 py-3.5 md:px-4.5" />
      {SUBMISSIONS.map((s) => (
        <ListRow
          key={s.id}
          testId={`${p}-row-${s.id}`}
          className="px-4 md:px-4.5"
          leading={<Avatar testId={`${p}-row-${s.id}-avatar`} name={s.name} size={30} />}
          title={s.name}
          meta={s.meta}
          trailing={<span className="font-semibold" data-testid={`${p}-row-${s.id}-value`}>{s.value}</span>}
          chevron
        />
      ))}
    </Card>
  )
}

function Stats({ p }: { p: string }) {
  return (
    <StatGrid testId={`${p}-stats`} label="Rendus du devoir">
      <StatCard testId={`${p}-stat-handed`} label="Rendus" value="28" unit="/38" note="10 non rendus" />
      <StatCard testId={`${p}-stat-mean`} label="Moyenne" value="14,6" unit="/20" note="17 notés" />
      <StatCard testId={`${p}-stat-late`} label="En retard" value="3" tone="warning" note="1 prolongation expirée" />
    </StatGrid>
  )
}

function DesktopPage({ open, setOpen }: { open: string | null; setOpen: (v: string | null) => void }) {
  const close = () => setOpen(null)
  return (
    <PageContainer testId="shell-desktop" as="main">
      <PageHeader
        testId="shell-desktop-header"
        breadcrumb={
          <Breadcrumb
            testId="shell-desktop-crumbs"
            label="Fil d’Ariane"
            items={[
              { id: 'classes', label: 'Classes', href: '#' },
              { id: 'class', label: 'Administration et optimisation des bases de données — GI2', href: '#' },
              { id: 'here', label: 'Devoirs' },
            ]}
          />
        }
        title="Devoir 1 — Plan de sauvegarde et de restauration"
        titleAside={
          <Badge testId="shell-desktop-status" tone="warning">
            Date passée
          </Badge>
        }
        meta={['20 pts · Contrôle continu', 'visible depuis le 23/10/2026 08:00', 'à rendre le 06/11/2026 23:59']}
        actions={
          <>
            <Button testId="shell-desktop-add" variant="secondary" icon="plus" onClick={() => setOpen('dialog')}>
              Nouvelle colonne
            </Button>
            <Button testId="shell-desktop-publish" icon="send">
              Publier les notes
            </Button>
          </>
        }
      />
      <div data-testid="shell-desktop-content" className="flex flex-col gap-4">
        <BackLink testId="shell-desktop-up" href="#" label="Devoirs · Administration et optimisation des bases de données — GI2" />
        <Stats p="shell-desktop" />
        <Submissions p="shell-desktop" />
      </div>
      <Dialog
        testId="shell-dialog"
        open={open === 'dialog'}
        onClose={close}
        title="Nouvelle colonne"
        closeLabel="Fermer"
        footer={
          <>
            <Button testId="shell-dialog-cancel" variant="secondary" onClick={close}>
              Annuler
            </Button>
            <Button testId="shell-dialog-add" icon="plus" onClick={close}>
              Ajouter la colonne
            </Button>
          </>
        }
      >
        <div data-testid="shell-dialog-form" className="flex flex-col gap-4">
          <Input testId="shell-dialog-name" label="Nom de la colonne" placeholder="Examen final" />
          <Input testId="shell-dialog-max" label="Noté sur" defaultValue="20" inputMode="decimal" />
        </div>
      </Dialog>
    </PageContainer>
  )
}

function PhonePage({ open, setOpen, frame }: { open: string | null; setOpen: (v: string | null) => void; frame?: boolean }) {
  const [nav, setNav] = useState('classes')
  const close = () => setOpen(null)
  // In the desktop preview the page already has its <main> and <h1>.
  const Tag = frame ? 'div' : 'main'
  const body: ReactNode = (
    <>
      <MobileAppHeader
        testId="shell-phone-header"
        title="Devoir 1 — Plan de sauvegarde"
        context="Date passée · 06/11 23:59 · 20 pts"
        headingLevel={frame ? 2 : 1}
        back={{ label: 'Retour', href: '#' }}
        actions={<IconButton testId="shell-phone-more" label="Plus" icon="more" size="lg" onClick={() => setOpen('sheet')} />}
      />
      <Tag data-testid="shell-phone-main" className="flex flex-1 flex-col gap-3 px-4 py-4">
        <Stats p="shell-phone" />
        <Submissions p="shell-phone" />
      </Tag>
      <StickyActionBar testId="shell-phone-actions">
        <Button testId="shell-phone-grade" size="lg">
          Noter les 11 rendus
        </Button>
      </StickyActionBar>
      <MobileBottomNav testId="shell-phone-nav" label="Navigation principale" items={PHONE_NAV} activeId={nav} onNavigate={(i) => setNav(i.id)} />
      <BottomSheet testId="shell-sheet" open={open === 'sheet'} onClose={close} title="Devoir 1" closeLabel="Fermer">
        <div data-testid="shell-sheet-actions" className="grid grid-cols-3 gap-2">
          {(
            [
              ['grade', 'pencil', 'Noter'],
              ['export', 'download', 'Exporter'],
              ['extend', 'clock', 'Prolonger'],
            ] as const
          ).map(([id, icon, label]) => (
            <button
              key={id}
              data-testid={`shell-sheet-${id}`}
              type="button"
              onClick={close}
              className="flex min-h-18 flex-col items-center justify-center gap-1.5 rounded-xl bg-canvas text-caption font-semibold text-fg"
            >
              <Icon testId={`shell-sheet-${id}-icon`} name={icon} size={20} />
              {label}
            </button>
          ))}
        </div>
      </BottomSheet>
    </>
  )
  return (
    <div
      data-testid="shell-phone"
      className={frame ? 'flex h-211 w-97.5 flex-col overflow-y-auto rounded-3xl border border-border bg-canvas' : 'flex min-h-dvh flex-col bg-canvas'}
    >
      {body}
    </div>
  )
}

export function ProfessorShellDemoPage() {
  const phone = useIsPhone()
  const [open, setOpen] = useState(initialOpen)
  if (phone) return <PhonePage open={open} setOpen={setOpen} />
  return (
    <div data-testid="shell-demo" className="min-h-dvh bg-canvas text-fg">
      <DesktopPage open={open} setOpen={setOpen} />
      <section data-testid="shell-demo-phone" aria-label="Page téléphone" className="flex justify-center px-4 pb-10">
        <PhonePage open={open} setOpen={setOpen} frame />
      </section>
    </div>
  )
}
