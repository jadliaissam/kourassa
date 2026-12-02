// Dev-only: the kit additions (UX0-T05) for the /dev/kit gallery, every
// variant in a `.light` and a `.dark` panel (ThemePanels), with the
// artboards' French samples. Test ids carry the theme (`kit-light-…`).
import { useState, type ComponentType, type ReactNode } from 'react'
import { AnswerChip, AnswerTile } from '../ui/AnswerTile'
import { Avatar } from '../ui/Avatar'
import { RoomCard, RoomCell } from '../ui/RoomCard'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { CodeChars } from '../ui/CodeChars'
import { DayBadge } from '../ui/DayBadge'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { JoinPanel } from '../ui/JoinPanel'
import { ListRow } from '../ui/ListRow'
import { Pagination, ShowAllFooter } from '../ui/Pagination'
import { ProgressBar, StackedProgressBar } from '../ui/ProgressBar'
import { RadioCardGroup } from '../ui/RadioCard'
import { SegmentedControl } from '../ui/SegmentedControl'
import { SelectionBar } from '../ui/SelectionBar'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Stepper } from '../ui/Stepper'
import { Switch } from '../ui/Switch'
import { Row, ThemePanels } from './KitComponents'

function Switches({ p }: { p: string }) {
  const [on, setOn] = useState({ requests: false, absences: true, reports: true })
  return (
    <>
      <Row testId={`${p}-rows`} label="Lignes (titre, description, interrupteur)">
        <div data-testid={`${p}-rows-card`} className="w-full max-w-lg rounded-2xl border border-border bg-surface px-4">
          <Switch
            testId={`${p}-requests`}
            label="Demandes d’inscription"
            hint="Un étudiant demande à rejoindre"
            checked={on.requests}
            onChange={(e) => setOn({ ...on, requests: e.target.checked })}
          />
          <Switch
            testId={`${p}-absences`}
            label="Absences"
            hint="Alertes d’absences et décisions sur les justificatifs"
            divider
            checked={on.absences}
            onChange={(e) => setOn({ ...on, absences: e.target.checked })}
          />
          <Switch testId={`${p}-disabled`} label="Signalements dans la discussion" hint="Désactivé (classe archivée)" divider checked disabled readOnly />
        </div>
      </Row>
      <Row testId={`${p}-bare`} label="Seul (nom pour les lecteurs d’écran)">
        <Switch testId={`${p}-bare-on`} label="Publier au fil des séances" hideLabel checked={on.reports} onChange={(e) => setOn({ ...on, reports: e.target.checked })} />
        <Switch testId={`${p}-bare-off`} label="Créer les séances" hideLabel checked={false} readOnly />
      </Row>
    </>
  )
}

function Segmented({ p }: { p: string }) {
  const [view, setView] = useState('sessions')
  const [cal, setCal] = useState('month')
  const [tab, setTab] = useState('enrolled')
  const [lang, setLang] = useState('fr')
  return (
    <>
      <Row testId={`${p}-views`} label="Vues (onglets) · 34px">
        <SegmentedControl
          testId={`${p}-presence`}
          label="Vue"
          semantics="tabs"
          value={view}
          onChange={setView}
          options={[
            { value: 'sessions', label: 'Séances' },
            { value: 'grid', label: 'Grille' },
            { value: 'stats', label: 'Statistiques' },
          ]}
        />
        <SegmentedControl
          testId={`${p}-calendar`}
          label="Affichage du calendrier"
          semantics="tabs"
          size="sm"
          value={cal}
          onChange={setCal}
          options={[
            { value: 'month', label: 'Mois' },
            { value: 'week', label: 'Semaine' },
            { value: 'agenda', label: 'Agenda' },
          ]}
        />
      </Row>
      <Row testId={`${p}-counts`} label="Avec compteurs">
        <SegmentedControl
          testId={`${p}-students`}
          label="Étudiants"
          semantics="tabs"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'enrolled', label: 'Inscrits', count: { text: '36', label: '36 inscrits' } },
            { value: 'requests', label: 'Demandes', count: { text: '3', label: '3 en attente', tone: 'alert' } },
            { value: 'official', label: 'Liste officielle' },
          ]}
        />
      </Row>
      <Row testId={`${p}-fill`} label="Choix, pleine largeur (radios)">
        <div data-testid={`${p}-fill-wrap`} className="w-full max-w-xs">
          <SegmentedControl
            testId={`${p}-language`}
            label="Langue"
            fill
            value={lang}
            onChange={setLang}
            options={[
              { value: 'fr', label: 'Français' },
              { value: 'ar', label: 'العربية', lang: 'ar' },
            ]}
          />
        </div>
      </Row>
    </>
  )
}

const FILTERS = [
  { id: 'all', label: 'Tous', count: 38 },
  { id: 'to-grade', label: 'À noter', count: 11 },
  { id: 'late', label: 'En retard', count: 3 },
  { id: 'missing', label: 'Non rendus', count: 10 },
  { id: 'graded', label: 'Notés', count: 17 },
  { id: 'extended', label: 'Prolongés', count: 1 },
]

function Chips({ p }: { p: string }) {
  const [filter, setFilter] = useState('all')
  const [classes, setClasses] = useState({ gi2: true, tp: true, l3: false })
  return (
    <>
      <Row testId={`${p}-filters`} label="Filtres (défilent sur téléphone)">
        <div data-testid={`${p}-filters-wrap`} className="w-full min-w-0 rounded-2xl border border-border bg-surface md:p-4">
          <ChipRow testId={`${p}-row`} label="Filtrer les rendus">
            {FILTERS.map((f) => (
              <FilterChip key={f.id} testId={`${p}-${f.id}`} pressed={filter === f.id} count={f.count} onClick={() => setFilter(f.id)}>
                {f.label}
              </FilterChip>
            ))}
          </ChipRow>
        </div>
      </Row>
      <Row testId={`${p}-swatches`} label="Avec pastille (calendrier)">
        <FilterChip testId={`${p}-gi2`} pressed={classes.gi2} swatch="bg-category-cc" onClick={() => setClasses({ ...classes, gi2: !classes.gi2 })}>
          GI2 · Admin. BD
        </FilterChip>
        <FilterChip testId={`${p}-tp`} pressed={classes.tp} swatch="bg-category-tp" onClick={() => setClasses({ ...classes, tp: !classes.tp })}>
          GI1-A · BD relationnelles
        </FilterChip>
        <FilterChip testId={`${p}-l3`} pressed={classes.l3} swatch="bg-warning-bright" onClick={() => setClasses({ ...classes, l3: !classes.l3 })}>
          L3 · Algorithmique
        </FilterChip>
      </Row>
    </>
  )
}

function RadioCards({ p }: { p: string }) {
  const [ratt, setRatt] = useState('replace')
  const [see, setSee] = useState('grade')
  const [decision, setDecision] = useState('delete')
  const [reason, setReason] = useState('abuse')
  return (
    <>
      <RadioCardGroup
        testId={`${p}-ratt`}
        legend="Rattrapage"
        name={`${p}-ratt`}
        layout="wrap"
        value={ratt}
        onChange={setRatt}
        options={[
          { value: 'replace', title: 'Remplace l’examen', description: 'Même si la note est plus basse' },
          { value: 'best', title: 'Garde la meilleure', description: 'La plus haute des deux' },
          { value: 'mean', title: 'Moyenne des deux', description: 'Examen et rattrapage' },
        ]}
      />
      <RadioCardGroup
        testId={`${p}-see`}
        legend="Ce que voient les étudiants"
        name={`${p}-see`}
        value={see}
        onChange={setSee}
        options={[
          { value: 'grade', title: 'Note seulement', description: 'Aucune réponse affichée' },
          { value: 'answers', title: 'Note et réponses de l’étudiant', description: 'Sans les bonnes réponses' },
          { value: 'full', title: 'Correction complète', description: 'Bonnes réponses et explications', disabled: true },
        ]}
      />
      <RadioCardGroup
        testId={`${p}-decision`}
        legend="Votre décision"
        name={`${p}-decision`}
        layout="wrap"
        value={decision}
        onChange={setDecision}
        options={[
          { value: 'delete', title: 'Supprimer le message', description: 'Remplacé par « Supprimé par l’enseignant »', icon: 'trash', danger: true },
          { value: 'keep', title: 'Aucune infraction, le message reste', description: 'Le signalement est classé', icon: 'check' },
        ]}
      />
      <div data-testid={`${p}-rows-wrap`} className="w-full max-w-sm rounded-2xl border border-border bg-surface px-4 py-2">
        <RadioCardGroup
          testId={`${p}-reason`}
          legend="Motif du signalement"
          name={`${p}-reason`}
          variant="row"
          value={reason}
          onChange={setReason}
          options={[
            { value: 'abuse', title: 'Propos irrespectueux ou harcèlement' },
            { value: 'spam', title: 'Spam ou hors sujet' },
            { value: 'cheating', title: 'Triche : partage de réponses' },
          ]}
        />
      </div>
    </>
  )
}

function Sparkline({ testId }: { testId: string }) {
  return (
    <svg data-testid={testId} width="72" height="28" viewBox="0 0 72 28" role="img" aria-label="Tendance de présence sur 8 séances" className="text-accent">
      <polyline
        data-testid={`${testId}-line`}
        points="2,6 11,11 21,8 31,14 41,20 51,9 61,15 70,11"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle data-testid={`${testId}-dot`} cx="70" cy="11" r="2.6" fill="currentColor" />
    </svg>
  )
}

function Stats({ p }: { p: string }) {
  return (
    <StatGrid testId={`${p}-grid`} label="Indicateurs">
      <StatCard
        testId={`${p}-students`}
        label="Étudiants inscrits"
        value="48"
        noteTone="warning"
        note={
          <a data-testid={`${p}-students-link`} href="#kit-section-stats" className="hover:underline">
            3 demandes en attente
          </a>
        }
      />
      <StatCard testId={`${p}-attendance`} label="Présence moyenne" value="87" unit=" %" note="8 dernières séances" aside={<Sparkline testId={`${p}-spark`} />} />
      <StatCard testId={`${p}-to-grade`} label="Copies à corriger" value="12" note="Devoir 3 · Tri par tas" />
      <StatCard testId={`${p}-quiz`} label="Moyenne dernier quiz" value="13,4" unit="/20" note="Quiz 4 · 41 / 48 rendus" />
      <StatCard testId={`${p}-under`} label="Sous 10" value="12" tone="danger" note="étudiants" />
      <StatCard testId={`${p}-todo`} label="À corriger" value="6" tone="todo" note="réponses de rédaction" />
    </StatGrid>
  )
}

function Progress({ p }: { p: string }) {
  return (
    <div data-testid={`${p}-list`} className="flex w-full max-w-md flex-col gap-3 text-caption text-fg-muted">
      {(
        [
          ['accent', 75, '36/48'],
          ['success', 88, '29 / 33'],
          ['danger', 44, '44 %'],
          ['warning', 30, '30 %'],
        ] as const
      ).map(([tone, v, text]) => (
        <div key={tone} data-testid={`${p}-${tone}-row`} className="flex items-center gap-2.5">
          <ProgressBar testId={`${p}-${tone}`} label={`Progression ${tone}`} value={v} tone={tone} className="flex-1" />
          <span data-testid={`${p}-${tone}-text`}>{text}</span>
        </div>
      ))}
      <div data-testid={`${p}-lg-row`} className="flex items-center gap-2.5">
        <ProgressBar testId={`${p}-lg`} label="Réussite à la question 3" value={42} tone="warning-bright" size="lg" className="flex-1" />
        <strong data-testid={`${p}-lg-text`} className="text-body-sm text-fg">
          42 %
        </strong>
      </div>
      <div data-testid={`${p}-stacked-row`} className="flex items-center gap-2 text-body-sm text-fg">
        <StackedProgressBar
          testId={`${p}-stacked`}
          label="Rendus"
          valueText="17 notés, 11 rendus sur 38"
          className="w-20"
          segments={[
            { value: 45, tone: 'success' },
            { value: 29, tone: 'accent' },
          ]}
        />
        <strong data-testid={`${p}-stacked-count`}>28</strong>
        <span data-testid={`${p}-stacked-total`} className="text-fg-muted">
          / 38 rendus
        </span>
      </div>
      <div data-testid={`${p}-labs-row`} className="flex items-center gap-2 text-body-sm text-fg">
        <StackedProgressBar
          testId={`${p}-labs`}
          label="Avancement du TP"
          className="w-20"
          segments={[
            { value: 24, tone: 'success' },
            { value: 37, tone: 'accent-muted' },
          ]}
        />
        <span data-testid={`${p}-labs-text`} className="text-fg-muted">
          9 terminés · 14 en cours
        </span>
      </div>
    </div>
  )
}

function Answers({ p }: { p: string }) {
  const [sel, setSel] = useState('a')
  return (
    <div data-testid={`${p}-answers`} className="flex w-full max-w-2xl flex-col gap-4">
      <div data-testid={`${p}-tiles`} className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <AnswerTile testId={`${p}-tile-a`} tone="done" selected={sel === 'a'} label="Brahim Fikri, exercice 1 : version 1" onClick={() => setSel('a')}>
          <span data-testid={`${p}-tile-a-rev`} className="font-semibold">
            v1
          </span>{' '}
          · 12/11
        </AnswerTile>
        <AnswerTile testId={`${p}-tile-b`} tone="done" selected={sel === 'b'} label="Brahim Fikri, exercice 2 : version 2" onClick={() => setSel('b')}>
          <span data-testid={`${p}-tile-b-rev`} className="font-semibold">
            v2
          </span>{' '}
          · 14/11
        </AnswerTile>
        <AnswerTile testId={`${p}-tile-typing`} tone="typing">
          en cours d’écriture
        </AnswerTile>
        <AnswerTile testId={`${p}-tile-none`} tone="none">
          —
        </AnswerTile>
      </div>
      <div data-testid={`${p}-chips`} className="flex items-center gap-1.5">
        <AnswerChip testId={`${p}-chip-1`} tone="done" label="Exercice 1 : rendu">
          1
        </AnswerChip>
        <AnswerChip testId={`${p}-chip-2`} tone="typing" label="Exercice 2 : en cours d’écriture">
          2
        </AnswerChip>
        <AnswerChip testId={`${p}-chip-3`} tone="none" label="Exercice 3 : rien">
          3
        </AnswerChip>
      </div>
    </div>
  )
}

function Room({ p }: { p: string }) {
  const [sel, setSel] = useState('a')
  return (
    <div data-testid={`${p}-room`} className="grid w-full max-w-2xl grid-cols-2 gap-2.5 sm:grid-cols-3">
      <RoomCard testId={`${p}-card-a`} avatar={<Avatar testId={`${p}-card-a-avatar`} name="Brahim Fikri" toneKey="bf" size={26} />} name="Brahim Fikri">
        <RoomCell testId={`${p}-cell-a1`} tone="done" label="Exercice 1 : rendu" selected={sel === 'a'} onClick={() => setSel('a')} />
        <RoomCell testId={`${p}-cell-a2`} tone="done" label="Exercice 2 : rendu" selected={sel === 'b'} onClick={() => setSel('b')} />
        <RoomCell testId={`${p}-cell-a3`} tone="typing" label="Exercice 3 : en cours d’écriture" />
      </RoomCard>
      <RoomCard
        testId={`${p}-card-b`}
        attention
        avatar={<Avatar testId={`${p}-card-b-avatar`} name="Hasnae Bouhaddou" toneKey="hb" size={26} />}
        name="Hasnae Bouhaddou"
        flags={
          <span data-testid={`${p}-card-b-asking`} role="img" aria-label="Demande de l’aide" className="text-todo-fg">
            <Icon testId={`${p}-card-b-asking-icon`} name="hand" size={13} />
          </span>
        }
      >
        <RoomCell testId={`${p}-cell-b1`} tone="done" label="Exercice 1 : rendu" />
        <RoomCell testId={`${p}-cell-b2`} tone="none" label="Exercice 2 : pas de réponse" />
        <RoomCell testId={`${p}-cell-b3`} tone="locked" label="Exercice 3 : verrouillé" />
      </RoomCard>
    </div>
  )
}

function Rows({ p }: { p: string }) {
  const [open, setOpen] = useState('ar')
  return (
    <div data-testid={`${p}-cards`} className="grid w-full gap-4 lg:grid-cols-2">
      <Card testId={`${p}-entity-card`} variant="panel" padding="none" className="overflow-hidden">
        {[
          { id: 'ar', name: 'Amina Raji', meta: 'Rendu le 24/10 19:04 · v1', grade: '17,75' },
          { id: 'an', name: 'Aya Nouri', meta: 'Rendu le 24/10 09:24 · v1', grade: '17,25' },
        ].map((r, i) => (
          <ListRow
            key={r.id}
            testId={`${p}-entity-${r.id}`}
            className={i === 0 ? 'border-t-0' : undefined}
            leading={<Avatar testId={`${p}-entity-${r.id}-avatar`} name={r.name} toneKey={r.id} size={30} />}
            title={r.name}
            meta={r.meta}
            trailing={r.grade}
            chevron
            selected={open === r.id}
            onClick={() => setOpen(r.id)}
          />
        ))}
        <ListRow
          testId={`${p}-entity-tags`}
          leading={<Avatar testId={`${p}-entity-tags-avatar`} name="Achraf Naciri" toneKey="achraf" size={40} />}
          title="Achraf Naciri"
          badges={
            <>
              <Badge testId={`${p}-entity-tags-td2`} shape="tag" tone="blue">
                TD2
              </Badge>
              <Badge testId={`${p}-entity-tags-tp2`} shape="tag" tone="pink">
                TP2
              </Badge>
              <Badge testId={`${p}-entity-tags-unmatched`} tone="warning">
                Non rapproché
              </Badge>
            </>
          }
          trailing={<span className="font-bold text-danger-fg" data-testid={`${p}-entity-tags-rate`}>44 %</span>}
        />
      </Card>
      <Card testId={`${p}-item-card`} variant="panel" padding="none" className="overflow-hidden">
        <ListRow
          testId={`${p}-item-d2`}
          variant="item"
          className="border-t-0"
          title="Devoir 2 — Rapport d’optimisation d’une requête métier"
          badges={
            <Badge testId={`${p}-item-d2-status`} tone="success">
              Ouvert
            </Badge>
          }
          meta={
            <>
              <span data-testid={`${p}-item-d2-points`}>20 pts · Contrôle continu</span>
              <span data-testid={`${p}-item-d2-due`} className="inline-flex items-center gap-1.25">
                <Icon testId={`${p}-item-d2-due-icon`} name="calendar" size={13} />à rendre le 23/11/2026 23:59
              </span>
            </>
          }
          trailing={
            <>
              <span data-testid={`${p}-item-d2-progress`} className="inline-flex items-center gap-2">
                <StackedProgressBar
                  testId={`${p}-item-d2-bar`}
                  label="Rendus"
                  className="w-20"
                  segments={[
                    { value: 0, tone: 'success' },
                    { value: 29, tone: 'accent' },
                  ]}
                />
                <strong data-testid={`${p}-item-d2-count`}>11</strong>
                <span data-testid={`${p}-item-d2-total`} className="text-fg-muted">
                  / 38 rendus
                </span>
              </span>
              <Badge testId={`${p}-item-d2-todo`} tone="todo">
                11 à noter
              </Badge>
            </>
          }
        />
        <ListRow testId={`${p}-item-tp1`} variant="item" title="TP1 — Index et plans d’exécution" meta="Fermé · 33 / 38 terminés" chevron />
      </Card>
    </div>
  )
}

function Selection({ p }: { p: string }) {
  const [count, setCount] = useState(2)
  return (
    <Card testId={`${p}-card`} variant="panel" padding="none" className="w-full">
      {count > 0 ? (
        <SelectionBar testId={`${p}-bar`} countText={`${count} sélectionnés`} clearLabel="Annuler la sélection" onClear={() => setCount(0)}>
          <Button testId={`${p}-group`} variant="on-dark" size="sm" icon="users">
            Ajouter au groupe
          </Button>
          <Button testId={`${p}-message`} variant="on-dark" size="sm" icon="message">
            Message
          </Button>
          <Button testId={`${p}-points`} variant="on-dark" size="sm" icon="star">
            Points
          </Button>
          <Button testId={`${p}-mute`} variant="on-dark" size="sm" icon="volumeOff">
            Rendre muet
          </Button>
          <Button testId={`${p}-remove`} variant="on-dark-danger" size="sm" icon="trash">
            Retirer
          </Button>
        </SelectionBar>
      ) : (
        <div data-testid={`${p}-empty`} className="p-4">
          <Button testId={`${p}-reset`} variant="secondary" size="sm" onClick={() => setCount(2)}>
            Sélectionner 2 étudiants
          </Button>
        </div>
      )}
    </Card>
  )
}

function Steppers({ p }: { p: string }) {
  const [single, setSingle] = useState(3)
  const [points, setPoints] = useState(0)
  const [phone, setPhone] = useState(3)
  const signed = (v: number) => (v > 0 ? `+${v}` : `${v}`)
  return (
    <>
      <Row testId={`${p}-sm`} label="sm · 28 (génération IA)">
        <Stepper testId={`${p}-single`} label="Choix unique" value={single} onChange={setSingle} min={0} max={20} decrementLabel="Moins" incrementLabel="Plus" size="sm" display />
      </Row>
      <Row testId={`${p}-md`} label="md · 30 (points de participation)">
        <Stepper
          testId={`${p}-points`}
          label="Points de participation d’Achraf Naciri"
          value={points}
          onChange={setPoints}
          decrementLabel="Retirer un point à Achraf Naciri"
          incrementLabel="Ajouter un point à Achraf Naciri"
          tone="points"
          format={signed}
        />
      </Row>
      <Row testId={`${p}-lg`} label="lg · 40 (téléphone)">
        <Stepper testId={`${p}-phone`} label="Choix unique" value={phone} onChange={setPhone} min={0} max={20} decrementLabel="Moins" incrementLabel="Plus" size="lg" />
      </Row>
    </>
  )
}

function Banners({ p }: { p: string }) {
  return (
    <div data-testid={`${p}-list`} className="flex w-full flex-col gap-3">
      <InfoBanner
        testId={`${p}-warning`}
        tone="warning"
        live="none"
        title="Contrôle continu 2 :"
        actions={
          <>
            <a data-testid={`${p}-warning-link`} href="#kit-section-banners" className="text-warning-banner-fg hover:underline">
              Ouvrir le quiz
            </a>
            <Button testId={`${p}-warning-exclude`} variant="secondary" size="sm">
              Exclure de la moyenne
            </Button>
          </>
        }
      >
        aucune copie enregistrée, les 32 étudiants comptent « ABS 0 ». Vérifiez le quiz avant de publier.
      </InfoBanner>
      <InfoBanner
        testId={`${p}-danger`}
        tone="danger"
        live="none"
        title="6 absences consécutives"
        actions={
          <Button testId={`${p}-danger-remind`} variant="secondary" size="sm" icon="bell">
            Envoyer un rappel
          </Button>
        }
      >
        depuis le 11 nov. · présence 44 %, sous le seuil de 70 % · moyenne provisoire 6,8 / 20
      </InfoBanner>
      <InfoBanner testId={`${p}-info`} tone="info" live="none">
        Les étudiants voient leur total de points, jamais une note.
      </InfoBanner>
      <InfoBanner testId={`${p}-success`} tone="success" live="none">
        Notes publiées pour 32 étudiants.
      </InfoBanner>
    </div>
  )
}

function Codes({ p }: { p: string }) {
  return (
    <div data-testid={`${p}-surfaces`} className="flex w-full flex-col gap-3">
      <div data-testid={`${p}-join`} className="flex flex-col items-center gap-3 rounded-3xl bg-projection-surface p-4">
        <CodeChars testId={`${p}-md`} code="MPE8NWM6" label="Code d’inscription" group={4} />
        <CodeChars testId={`${p}-lg`} code="QRHBF3" label="Code de présence" size="lg" />
      </div>
      <div data-testid={`${p}-projection`} className="flex justify-center overflow-x-auto rounded-3xl bg-projection-bg p-4">
        <CodeChars testId={`${p}-xl`} code="QRHBF3" label="Code" size="xl" tone="projection" />
      </div>
    </div>
  )
}

function JoinPanels({ p }: { p: string }) {
  return (
    <div data-testid={`${p}-join-panel`} className="w-full max-w-85">
      <JoinPanel
        testId={`${p}-join-card`}
        title="Rejoindre la classe"
        state="Ouvert · avec validation"
        stateTone="open"
        qr={<div data-testid={`${p}-join-card-qr-sample`} className="aspect-square w-full bg-qr-dark" />}
        caption="Scannez avec l’appareil photo du téléphone"
        overline="OU SAISISSEZ LE CODE"
        code={<CodeChars testId={`${p}-join-card-chars`} code="MPE8NWM6" label="Code d’inscription" group={4} />}
        link={{ text: 'kourassa.app/j/MPE8NWM6', copyLabel: 'Copier le lien', onCopy: () => undefined }}
        actions={
          <>
            <Button testId={`${p}-join-card-copy`} variant="projection" size="hero" icon="copy">
              Copier le code
            </Button>
            <Button testId={`${p}-join-card-project`} variant="projection-outline" size="hero" icon="expand">
              Projeter
            </Button>
          </>
        }
        footer="Code créé le 2 sept. · utilisé 51 fois"
        footerAction={
          <Button testId={`${p}-join-card-renew`} variant="projection-ghost" size="sm" icon="refresh" className="min-h-8 rounded-sm px-2 text-caption">
            Nouveau code
          </Button>
        }
      />
    </div>
  )
}

function Days({ p }: { p: string }) {
  return (
    <>
      <DayBadge testId={`${p}-today`} weekday="JEU" day="19" month="NOV" label="jeudi 19 novembre" tone="accent" />
      <DayBadge testId={`${p}-next`} weekday="MAR" day="24" month="NOV" label="mardi 24 novembre" />
      <DayBadge testId={`${p}-lg`} weekday="JEU" day="20" month="NOV" label="jeudi 20 novembre" size="lg" />
      <DayBadge testId={`${p}-xl`} weekday="JEU" day="20" month="NOV" label="jeudi 20 novembre" size="xl" />
      <DayBadge testId={`${p}-xl-live`} weekday="JEU" day="20" month="NOV" label="jeudi 20 novembre" size="xl" tone="accent" />
    </>
  )
}

function Paging({ p }: { p: string }) {
  const [page, setPage] = useState(1)
  const [all, setAll] = useState(false)
  return (
    <div data-testid={`${p}-cards`} className="flex w-full flex-col gap-3">
      <Card testId={`${p}-pages-card`} variant="panel" padding="none">
        <Pagination testId={`${p}-pages`} page={page} pageSize={10} total={36} onPageChange={setPage} />
      </Card>
      <Card testId={`${p}-all-card`} variant="panel" padding="none">
        <ShowAllFooter testId={`${p}-all`} shown={all ? 38 : 12} total={38} onShowAll={() => setAll(true)} />
      </Card>
      <Card testId={`${p}-more-card`} variant="panel" padding="none">
        <ShowAllFooter testId={`${p}-more`} shown={12} total={32} more size="sm" hint="Flèches pour se déplacer · tapez une note puis Entrée" onShowAll={() => {}} />
      </Card>
    </div>
  )
}

/** Every UX0-T05 component, one ThemePanels block each (`kit-<theme>-<id>`). */
const KIT_ADDITIONS = [
  { id: 'switches', title: 'Switch', render: (p: string) => <Switches p={p} /> },
  { id: 'segmented', title: 'Segmented control', render: (p: string) => <Segmented p={p} /> },
  { id: 'chips', title: 'Filter chips and chip row', render: (p: string) => <Chips p={p} /> },
  { id: 'radio-cards', title: 'Radio cards and option rows', render: (p: string) => <RadioCards p={p} /> },
  { id: 'stats', title: 'Stat cards and grid', render: (p: string) => <Stats p={p} /> },
  { id: 'progress', title: 'Progress bars', render: (p: string) => <Progress p={p} /> },
  { id: 'answer-tiles', title: 'Answer tiles and chips (Lab, MLab)', render: (p: string) => <Answers p={p} /> },
  { id: 'room-cards', title: 'Room cards and cells (LiveLab, MLiveLab)', render: (p: string) => <Room p={p} /> },
  { id: 'list-rows', title: 'List rows', render: (p: string) => <Rows p={p} /> },
  { id: 'selection', title: 'Selection bar', render: (p: string) => <Selection p={p} /> },
  { id: 'steppers', title: 'Stepper', render: (p: string) => <Steppers p={p} /> },
  { id: 'banners', title: 'Info banners', render: (p: string) => <Banners p={p} /> },
  { id: 'codes', title: 'Code characters', render: (p: string) => <Codes p={p} /> },
  { id: 'join-panel', title: 'Join panel (JoinPanel on the projection palette)', render: (p: string) => <JoinPanels p={p} /> },
  { id: 'days', title: 'Day badges', render: (p: string) => <Days p={p} /> },
  { id: 'pagination', title: 'Pagination', render: (p: string) => <Paging p={p} /> },
  {
    id: 'empty-state',
    title: 'Empty state',
    render: (p: string) => (
      <div data-testid={`${p}-card`} className="w-full rounded-3xl border border-border bg-surface">
        <EmptyState
          testId={`${p}-state`}
          icon="fileText"
          title="Aucun devoir pour l’instant"
          description="Créez un devoir pour recevoir les rendus des étudiants."
          action={
            <Button testId={`${p}-cta`} variant="dark" icon="plus">
              Créer un devoir
            </Button>
          }
        />
      </div>
    ),
  },
] as const

/** The additions' gallery sections, each drawn by the page's own Section. */
export function KitAdditionSections({ Section }: { Section: ComponentType<{ id: string; title: string; children: ReactNode }> }) {
  return (
    <>
      {KIT_ADDITIONS.map((a) => (
        <Section key={a.id} id={a.id} title={a.title}>
          <ThemePanels id={a.id}>{(p) => a.render(p)}</ThemePanels>
        </Section>
      ))}
    </>
  )
}
