// Dev-only: the overlays, phone patterns and page layout pieces (UX0-T06)
// for the /dev/kit gallery, every variant in a `.light` and a `.dark` panel
// (ThemePanels). A modal opens from its panel, so it takes that panel's
// theme. Strings are the artboards' French samples.
import { useState, type ComponentType, type ReactNode } from 'react'
import { PageHeader } from '../layouts/PageHeader'
import { Avatar } from '../ui/Avatar'
import { Badge, StatusPill } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { BackLink, Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { Dialog, type DialogSize } from '../ui/Dialog'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { MobileAppHeader } from '../ui/MobileAppHeader'
import { MobileBottomNav } from '../ui/MobileBottomNav'
import { RadioCardGroup } from '../ui/RadioCard'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Tooltip } from '../ui/Tooltip'
import { PHONE_NAV, SECTIONS_NAV } from './kit-nav-samples'
import { Row, ThemePanels } from './KitComponents'

const KINDS = [
  { value: 'exam', title: 'Examen sur table', description: 'Notes saisies à la main' },
  { value: 'oral', title: 'Oral', description: 'Une note par étudiant' },
  { value: 'bonus', title: 'Bonus', description: 'Hors moyenne' },
]

function Dialogs({ p }: { p: string }) {
  const [open, setOpen] = useState<string | null>(null)
  const [kind, setKind] = useState('exam')
  const close = () => setOpen(null)
  const variants: { id: string; label: string; size: DialogSize }[] = [
    { id: 'column', label: 'Simple · 600', size: 'md' },
    { id: 'publish', label: 'Icône, description, note de pied · 640', size: 'lg' },
    { id: 'import', label: 'Large · 860', size: 'xl' },
    { id: 'busy', label: 'Occupé (Échap et fond inactifs)', size: 'md' },
  ]
  return (
    <Row testId={`${p}-open`} label="Dialogues (desktop) : ouvrir">
      {variants.map((v) => (
        <Button key={v.id} testId={`${p}-open-${v.id}`} variant="secondary" size="sm" onClick={() => setOpen(v.id)}>
          {v.label}
        </Button>
      ))}
      <Dialog
        testId={`${p}-column`}
        open={open === 'column'}
        onClose={close}
        title="Nouvelle colonne"
        closeLabel="Fermer"
        footer={
          <>
            <Button testId={`${p}-column-cancel`} variant="secondary" onClick={close}>
              Annuler
            </Button>
            <Button testId={`${p}-column-add`} icon="plus" onClick={close}>
              Ajouter la colonne
            </Button>
          </>
        }
      >
        <div data-testid={`${p}-column-form`} className="flex flex-col gap-4">
          <RadioCardGroup testId={`${p}-column-kind`} legend="Type" hideLegend name={`${p}-column-kind`} value={kind} onChange={setKind} options={KINDS} layout="wrap" />
          <Input testId={`${p}-column-name`} label="Nom de la colonne" placeholder="Examen final" />
        </div>
      </Dialog>
      <Dialog
        testId={`${p}-publish`}
        open={open === 'publish'}
        onClose={close}
        size="lg"
        icon="send"
        title="Publier les notes"
        description="Chaque étudiant concerné reçoit un seul e-mail, sans note dedans. Retirable à tout moment."
        closeLabel="Fermer"
        footerNote="32 étudiants recevront un e-mail"
        footer={
          <>
            <Button testId={`${p}-publish-cancel`} variant="secondary" onClick={close}>
              Annuler
            </Button>
            <Button testId={`${p}-publish-ok`} icon="send" onClick={close}>
              Publier 3 colonnes
            </Button>
          </>
        }
      >
        <p data-testid={`${p}-publish-text`} className="text-body-sm text-fg-secondary">
          DS1, DS1 — rattrapage et Quiz d’entraînement sont prêts à publier.
        </p>
      </Dialog>
      <Dialog
        testId={`${p}-import`}
        open={open === 'import'}
        onClose={close}
        size="xl"
        icon="upload"
        title="Importer une liste d’étudiants"
        description="Excel ou CSV · export Apogée accepté tel quel"
        closeLabel="Fermer"
        footerNote="Rien n’est modifié avant de cliquer sur Importer."
        footer={
          <>
            <Button testId={`${p}-import-back`} variant="secondary" icon="chevronLeft" onClick={close}>
              Retour
            </Button>
            <Button testId={`${p}-import-ok`} onClick={close}>
              Importer 36 étudiants
            </Button>
          </>
        }
      >
        <div data-testid={`${p}-import-rows`} className="flex flex-col gap-2">
          {Array.from({ length: 24 }, (_, i) => (
            <p key={i} data-testid={`${p}-import-row-${i}`} className="border-b border-divider py-2 text-body-sm">
              Étudiant {i + 1} — le corps défile, l’en-tête et le pied restent.
            </p>
          ))}
        </div>
      </Dialog>
      <Dialog
        testId={`${p}-busy`}
        open={open === 'busy'}
        onClose={close}
        busy
        title="Enregistrement…"
        closeLabel="Fermer"
        footer={
          <Button testId={`${p}-busy-stop`} variant="secondary" onClick={close}>
            Arrêter la démo
          </Button>
        }
      >
        <p data-testid={`${p}-busy-text`} className="text-body-sm text-fg-muted">
          Échap, le fond et la croix ne ferment pas pendant une requête.
        </p>
      </Dialog>
    </Row>
  )
}

function Sheets({ p }: { p: string }) {
  const [open, setOpen] = useState<string | null>(null)
  const close = () => setOpen(null)
  return (
    <Row testId={`${p}-open`} label="Feuilles (téléphone) : ouvrir">
      <Button testId={`${p}-open-sections`} variant="secondary" size="sm" onClick={() => setOpen('sections')}>
        Titre seul
      </Button>
      <Button testId={`${p}-open-student`} variant="secondary" size="sm" onClick={() => setOpen('student')}>
        Avatar en tête
      </Button>
      <Button testId={`${p}-open-report`} variant="secondary" size="sm" onClick={() => setOpen('report')}>
        Icône, description, actions
      </Button>
      <BottomSheet testId={`${p}-sections`} open={open === 'sections'} onClose={close} title="Sections de la classe" closeLabel="Fermer">
        <div data-testid={`${p}-sections-grid`} className="grid grid-cols-3 gap-2">
          {SECTIONS_NAV.map((s) => (
            <a
              key={s.id}
              data-testid={`${p}-sections-${s.id}`}
              href={s.href}
              className="flex min-h-23 flex-col items-start gap-2 rounded-xl bg-canvas p-3 text-body-sm font-semibold text-fg"
            >
              <Icon testId={`${p}-sections-${s.id}-icon`} name={s.icon} size={22} />
              <span data-testid={`${p}-sections-${s.id}-label`} className="mt-auto">
                {s.label}
              </span>
            </a>
          ))}
        </div>
      </BottomSheet>
      <BottomSheet
        testId={`${p}-student`}
        open={open === 'student'}
        onClose={close}
        title="Ayoub Alaoui"
        closeLabel="Fermer"
        leading={<Avatar testId={`${p}-student-avatar`} name="Ayoub Alaoui" size={40} />}
      >
        <div data-testid={`${p}-student-tags`} className="flex gap-1">
          <Badge testId={`${p}-student-td`} tone="blue" shape="tag">
            TD2
          </Badge>
          <StatusPill testId={`${p}-student-rate`} tone="danger">
            61 %
          </StatusPill>
        </div>
      </BottomSheet>
      <BottomSheet
        testId={`${p}-report`}
        open={open === 'report'}
        onClose={close}
        title="Signaler ce message"
        closeLabel="Fermer"
        leading={
          <span data-testid={`${p}-report-tile`} className="flex size-9 items-center justify-center rounded-md bg-todo-subtle text-todo-fg">
            <Icon testId={`${p}-report-tile-icon`} name="flag" size={18} />
          </span>
        }
        description="Seul l’enseignant reçoit votre signalement. L’auteur et la classe ne sauront pas qui l’a envoyé."
        footer={
          <>
            <Button testId={`${p}-report-cancel`} variant="secondary" size="lg" onClick={close}>
              Annuler
            </Button>
            <Button testId={`${p}-report-send`} size="lg" onClick={close}>
              Envoyer
            </Button>
          </>
        }
      >
        <p data-testid={`${p}-report-text`} className="py-2 text-body">
          Propos irrespectueux ou harcèlement
        </p>
      </BottomSheet>
    </Row>
  )
}

/** A 390px phone screen, so the phone bars show at their drawn width. */
function Phone({ testId, children }: { testId: string; children: ReactNode }) {
  return (
    <div data-testid={testId} className="w-full max-w-97.5 overflow-hidden rounded-2xl border border-border bg-canvas">
      {children}
    </div>
  )
}

function AppHeaders({ p }: { p: string }) {
  return (
    <>
      <Row testId={`${p}-back`} label="Retour, contexte, titre, actions (MAssignment)">
        <Phone testId={`${p}-back-phone`}>
          <MobileAppHeader
            testId={`${p}-back-header`}
            sticky={false}
            title="Devoir 1 — Plan de sauvegarde"
            context="Date passée · 06/11 23:59 · 20 pts"
            back={{ label: 'Retour', href: '#' }}
            actions={<IconButton testId={`${p}-back-more`} label="Plus" icon="more" size="lg" />}
          />
        </Phone>
      </Row>
      <Row testId={`${p}-root`} label="Page racine (MClasses)">
        <Phone testId={`${p}-root-phone`}>
          <MobileAppHeader
            testId={`${p}-root-header`}
            sticky={false}
            title="Classes"
            context="Université Hassan II — FS"
            actions={<IconButton testId={`${p}-root-search`} label="Rechercher" icon="search" size="lg" />}
          />
        </Phone>
      </Row>
    </>
  )
}

function Bars({ p }: { p: string }) {
  return (
    <>
      <Row testId={`${p}-one`} label="Une action (MAssignment)">
        <Phone testId={`${p}-one-phone`}>
          <StickyActionBar testId={`${p}-one-bar`} className="static">
            <Button testId={`${p}-one-grade`} size="lg">
              Noter les 11 rendus
            </Button>
          </StickyActionBar>
        </Phone>
      </Row>
      <Row testId={`${p}-two`} label="Deux actions (MQuizDetail)">
        <Phone testId={`${p}-two-phone`}>
          <StickyActionBar testId={`${p}-two-bar`} className="static">
            <Button testId={`${p}-two-preview`} variant="secondary" size="lg">
              Aperçu
            </Button>
            <Button testId={`${p}-two-publish`} size="lg">
              Publier
            </Button>
          </StickyActionBar>
        </Phone>
      </Row>
    </>
  )
}

function Navs({ p }: { p: string }) {
  const [app, setApp] = useState('classes')
  const [section, setSection] = useState('overview')
  return (
    <>
      <Row testId={`${p}-app`} label="Barre du bas (Mobile), point sur Calendrier">
        <Phone testId={`${p}-app-phone`}>
          <MobileBottomNav testId={`${p}-app-nav`} label="Navigation principale" items={PHONE_NAV} activeId={app} onNavigate={(i) => setApp(i.id)} />
        </Phone>
      </Row>
      <Row testId={`${p}-sections`} label="Sections de la classe (Mobile), compteurs">
        <Phone testId={`${p}-sections-phone`}>
          <MobileBottomNav
            testId={`${p}-sections-nav`}
            label="Sections de la classe"
            variant="sections"
            items={SECTIONS_NAV}
            activeId={section}
            onNavigate={(i) => setSection(i.id)}
          />
        </Phone>
      </Row>
    </>
  )
}

function Crumbs({ p }: { p: string }) {
  return (
    <>
      <Row testId={`${p}-trail`} label="Fil (Discussion, Session)">
        <Breadcrumb
          testId={`${p}-trail-nav`}
          label="Fil d’Ariane"
          items={[
            { id: 'classes', label: 'Classes', href: '#' },
            { id: 'class', label: 'L3 Informatique — Algorithmique', href: '#' },
            { id: 'here', label: 'Discussion' },
          ]}
        />
      </Row>
      <Row testId={`${p}-back`} label="Fil avec retour (QuestionDrafts)">
        <Breadcrumb
          testId={`${p}-back-nav`}
          label="Fil d’Ariane"
          items={[
            { id: 'bank', label: 'Banque de questions', href: '#', back: true },
            { id: 'here', label: 'Brouillons IA' },
          ]}
        />
      </Row>
      <Row testId={`${p}-up`} label="Lien de retour (Assignment, Lab, QuizDetail)">
        <BackLink testId={`${p}-up-link`} href="#" label="Devoirs · Administration et optimisation des bases de données — GI2" />
      </Row>
    </>
  )
}

function Headers({ p }: { p: string }) {
  return (
    <>
      <Row testId={`${p}-plain`} label="Titre, sous-titre, actions (Classes, Calendar)">
        <div data-testid={`${p}-plain-wrap`} className="w-full">
          <PageHeader
            testId={`${p}-plain-header`}
            title="Classes"
            description="Université Hassan II — FS"
            actions={
              <Button testId={`${p}-plain-create`} icon="plus">
                Nouvelle classe
              </Button>
            }
          />
        </div>
      </Row>
      <Row testId={`${p}-detail`} label="Retour, pastille, faits, actions (Assignment)">
        <div data-testid={`${p}-detail-wrap`} className="w-full">
          <PageHeader
            testId={`${p}-detail-header`}
            breadcrumb={<BackLink testId={`${p}-detail-up`} href="#" label="Devoirs · Administration et optimisation des bases de données — GI2" />}
            title="Devoir 1 — Plan de sauvegarde et de restauration"
            titleAside={
              <Badge testId={`${p}-detail-status`} tone="warning">
                Date passée
              </Badge>
            }
            meta={['20 pts · Contrôle continu', 'visible depuis le 23/10/2026 08:00', 'à rendre le 06/11/2026 23:59']}
            actions={
              <>
                <Button testId={`${p}-detail-export`} variant="secondary" icon="download">
                  Exporter les rendus
                </Button>
                <Button testId={`${p}-detail-publish`} icon="send">
                  Publier les notes
                </Button>
              </>
            }
          />
        </div>
      </Row>
    </>
  )
}

function Tooltips({ p }: { p: string }) {
  return (
    <Row testId={`${p}-samples`} label="Info-bulle : survol, focus clavier, toucher ; Échap ou toucher ailleurs ferme">
      <Tooltip
        testId={`${p}-warning`}
        label="Absences. Absences non justifiées : 4 (seuil : 2)"
        triggerClassName="size-7 rounded-lg border border-warning/40 bg-warning-subtle text-warning-fg"
        content={
          <div data-testid={`${p}-warning-text`} className="flex flex-col gap-1">
            <span data-testid={`${p}-warning-title`} className="font-semibold">
              Absences
            </span>
            <span data-testid={`${p}-warning-reason`}>Absences non justifiées : 4 (seuil : 2)</span>
          </div>
        }
      >
        <Icon testId={`${p}-warning-icon`} name="calendar" size={16} />
      </Tooltip>
      <Tooltip
        testId={`${p}-neutral`}
        label="Séance en pause"
        triggerClassName="size-7 rounded-lg border border-dashed border-border-strong bg-surface-muted text-fg-muted"
        content={<span data-testid={`${p}-neutral-text`}>Séance en pause</span>}
      >
        <Icon testId={`${p}-neutral-icon`} name="clock" size={16} />
      </Tooltip>
    </Row>
  )
}

const KIT_OVERLAYS = [
  { id: 'tooltips', title: 'Tooltip', render: (p: string) => <Tooltips p={p} /> },
  { id: 'dialogs', title: 'Dialog (Modal)', render: (p: string) => <Dialogs p={p} /> },
  { id: 'sheets', title: 'Bottom sheet', render: (p: string) => <Sheets p={p} /> },
  { id: 'app-headers', title: 'Mobile app header', render: (p: string) => <AppHeaders p={p} /> },
  { id: 'action-bars', title: 'Sticky action bar', render: (p: string) => <Bars p={p} /> },
  { id: 'bottom-navs', title: 'Mobile bottom nav', render: (p: string) => <Navs p={p} /> },
  { id: 'breadcrumbs', title: 'Breadcrumb and back link', render: (p: string) => <Crumbs p={p} /> },
  { id: 'page-headers', title: 'Page header', render: (p: string) => <Headers p={p} /> },
] as const

/** The UX0-T06 gallery sections, each drawn by the page's own Section. */
export function KitOverlaySections({ Section }: { Section: ComponentType<{ id: string; title: string; children: ReactNode }> }) {
  return (
    <>
      {KIT_OVERLAYS.map((o) => (
        <Section key={o.id} id={o.id} title={o.title}>
          <ThemePanels id={o.id}>{(p) => o.render(p)}</ThemePanels>
        </Section>
      ))}
    </>
  )
}
