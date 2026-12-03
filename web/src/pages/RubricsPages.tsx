// The professor's rubric library (M5-T03a): the list, and one editor for a
// new rubric and a saved one. Criteria and levels are edited as one document
// and saved whole (with its revision); reordering is move up/down buttons.
// Spec: docs/specs/rubrics.md.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getRouteApi, Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { BackLink, ConfirmModal, FormError } from "../admin/period-ui";
import { isApiError } from "../api/client";
import { errorMessageKey } from "../api/messages";
import { useI18n } from "../i18n/i18n-context";
import { useFormat } from "../i18n/time-zone";
import { PageHeader } from "../layouts/PageHeader";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { EmptyState } from "../ui/EmptyState";
import { FilterChip } from "../ui/FilterChip";
import { Icon, type IconName } from "../ui/Icon";
import { Input } from "../ui/Input";
import { SkeletonText } from "../ui/Skeleton";
import { Table } from "../ui/Table";
import { Textarea } from "../ui/Textarea";
import { useToast } from "../ui/toast-context";
import { ProfessorShell } from "../workspace/ProfessorShell";
import { NewRubricDialog, RubricUsesPanel } from "./RubricsParts";
import {
  changedRubric,
  createRubric,
  criterionMax,
  deleteRubric,
  duplicateRubric,
  RUBRIC_LIMITS,
  rubricErrorKey,
  rubricKeys,
  rubricQuery,
  rubricsQuery,
  rubricTemplate,
  rubricTotal,
  updateRubric,
  type Rubric,
  type RubricCriterion,
  type RubricInput,
  type RubricLevel,
  type RubricSummary,
} from "../workspace/rubrics-api";

const listRoute = getRouteApi("/workspace/$orgId/rubrics/");
const newRoute = getRouteApi("/workspace/$orgId/rubrics/new");
const detailRoute = getRouteApi("/workspace/$orgId/rubrics/$rubricId");

export function RubricsPage() {
  const { t } = useI18n();
  const fmt = useFormat();
  const { orgId } = listRoute.useParams();
  const rubrics = useQuery(rubricsQuery);
  const [filter, setFilter] = useState<"all" | "used" | "unused">("all");
  const [creating, setCreating] = useState(false);
  const all = rubrics.data ?? [];
  const isUsed = (r: RubricSummary) =>
    r.uses.assignments + r.uses.questions > 0;
  const titles = new Map<string, number>();
  for (const r of all) {
    const k = r.title.trim().toLowerCase();
    titles.set(k, (titles.get(k) ?? 0) + 1);
  }
  const shown = all.filter(
    (r) => filter === "all" || (filter === "used") === isUsed(r),
  );

  return (
    <ProfessorShell orgId={orgId} active="rubrics">
      <PageHeader
        testId="rubrics-header"
        title={t("workspace.rubrics.title")}
        description={t("workspace.rubrics.description")}
        actions={
          <Button testId="rubrics-new" onClick={() => setCreating(true)}>
            <Icon testId="rubrics-new-icon" name="plus" className="size-4" />
            {t("rubric.new")}
          </Button>
        }
      />
      <NewRubricDialog
        orgId={orgId}
        open={creating}
        onClose={() => setCreating(false)}
      />
      {all.length > 0 && (
        <div
          data-testid="rubrics-filters"
          role="group"
          aria-label={t("rubric.filter.label")}
          className="flex flex-wrap gap-2"
        >
          <FilterChip
            testId="rubrics-filter-all"
            pressed={filter === "all"}
            count={all.length}
            onClick={() => setFilter("all")}
          >
            {t("rubric.filter.all")}
          </FilterChip>
          <FilterChip
            testId="rubrics-filter-used"
            pressed={filter === "used"}
            count={all.filter(isUsed).length}
            onClick={() => setFilter("used")}
          >
            {t("rubric.filter.used")}
          </FilterChip>
          <FilterChip
            testId="rubrics-filter-unused"
            pressed={filter === "unused"}
            count={all.filter((r) => !isUsed(r)).length}
            onClick={() => setFilter("unused")}
          >
            {t("rubric.filter.unused")}
          </FilterChip>
        </div>
      )}
      {rubrics.isPending ? (
        <SkeletonText testId="rubrics-loading" lines={4} />
      ) : rubrics.isError ? (
        <FormError
          testId="rubrics-error"
          message={t(errorMessageKey(rubrics.error))}
        />
      ) : (
        <Table<RubricSummary>
          testId="rubrics-table"
          caption={t("workspace.rubrics.title")}
          rows={shown}
          rowKey={(r) => r.id}
          empty={
            <EmptyState
              testId="rubrics-empty"
              icon="rubric"
              title={t("workspace.rubrics.empty")}
              description={t("workspace.rubrics.emptyHint")}
            />
          }
          columns={[
            {
              key: "title",
              header: t("rubric.field.title"),
              cell: (r) => (
                <div
                  data-testid={`rubrics-title-cell-${r.id}`}
                  className="flex flex-col gap-0.5"
                >
                  <Link
                    data-testid={`rubrics-link-${r.id}`}
                    to="/workspace/$orgId/rubrics/$rubricId"
                    params={{ orgId, rubricId: r.id }}
                    dir="auto"
                    className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                  >
                    {r.title}
                  </Link>
                  {(titles.get(r.title.trim().toLowerCase()) ?? 0) > 1 && (
                    <span
                      data-testid={`rubrics-duplicate-title-${r.id}`}
                      className="text-sm text-fg-muted"
                    >
                      {t("rubric.duplicateTitle")}
                    </span>
                  )}
                </div>
              ),
            },
            {
              key: "criteria",
              header: t("rubric.col.criteria"),
              align: "end",
              cell: (r) => (
                <span
                  data-testid={`rubrics-criteria-${r.id}`}
                  className="tabular-nums"
                >
                  {fmt.number(r.criteria_count)}
                </span>
              ),
            },
            {
              key: "levels",
              header: t("rubric.col.levels"),
              align: "end",
              cell: (r) => (
                <span
                  data-testid={`rubrics-levels-${r.id}`}
                  className="tabular-nums"
                >
                  {fmt.number(r.level_count)}
                </span>
              ),
            },
            {
              key: "total",
              header: t("rubric.col.total"),
              align: "end",
              cell: (r) => (
                <span
                  data-testid={`rubrics-total-${r.id}`}
                  className="tabular-nums"
                >
                  {t("rubric.points", { points: r.total_points })}
                </span>
              ),
            },
            {
              key: "uses",
              header: t("rubric.col.uses"),
              cell: (r) => <UsesCell rubric={r} used={isUsed(r)} />,
            },
            {
              key: "updated",
              header: t("rubric.col.updated"),
              cell: (r) => (
                <span
                  data-testid={`rubrics-updated-${r.id}`}
                  className="whitespace-nowrap tabular-nums text-fg-muted"
                >
                  {fmt.dateTime(r.updated_at)}
                </span>
              ),
            },
          ]}
        />
      )}
    </ProfessorShell>
  );
}

function UsesCell({ rubric: r, used }: { rubric: RubricSummary; used: boolean }) {
  const { t } = useI18n();
  const fmt = useFormat();
  if (!used)
    return (
      <Badge testId={`rubrics-uses-none-${r.id}`} tone="neutral">
        {t("rubric.uses.none")}
      </Badge>
    );
  return (
    <div data-testid={`rubrics-uses-${r.id}`} className="flex flex-col gap-0.5 text-sm">
      <span
        data-testid={`rubrics-uses-counts-${r.id}`}
        className="tabular-nums text-fg-secondary"
      >
        {t("rubric.uses.assignments", { n: fmt.number(r.uses.assignments) })}
        {" · "}
        {t("rubric.uses.questions", { n: fmt.number(r.uses.questions) })}
      </span>
      {r.uses.recent.map((u) => (
        <span
          key={`${u.kind}-${u.id}`}
          data-testid={`rubrics-use-${r.id}-${u.kind}-${u.id}`}
          dir="auto"
          className="text-fg-muted"
        >
          {u.title} {"—"} {u.context_title}
        </span>
      ))}
    </div>
  );
}

export function NewRubricPage() {
  const { t } = useI18n();
  const { orgId } = newRoute.useParams();
  return (
    <ProfessorShell orgId={orgId} active="rubrics">
      <BackLink
        testId="rubric-back"
        to="/workspace/$orgId/rubrics"
        params={{ orgId }}
      >
        {t("workspace.rubrics.title")}
      </BackLink>
      <PageHeader testId="rubric-header" title={t("rubric.new")} />
      <RubricEditor orgId={orgId} />
    </ProfessorShell>
  );
}

export function RubricPage() {
  const { t } = useI18n();
  const { orgId, rubricId } = detailRoute.useParams();
  const rubric = useQuery(rubricQuery(rubricId));
  return (
    <ProfessorShell orgId={orgId} active="rubrics">
      <BackLink
        testId="rubric-back"
        to="/workspace/$orgId/rubrics"
        params={{ orgId }}
      >
        {t("workspace.rubrics.title")}
      </BackLink>
      {rubric.isPending ? (
        <SkeletonText testId="rubric-loading" lines={6} />
      ) : rubric.isError ? (
        isApiError(rubric.error) && rubric.error.status === 404 ? (
          <EmptyState
            testId="rubric-missing"
            icon="rubric"
            title={t("rubric.missing")}
          />
        ) : (
          <FormError
            testId="rubric-error"
            message={t(errorMessageKey(rubric.error))}
          />
        )
      ) : (
        <>
          <PageHeader testId="rubric-header" title={rubric.data.title} />
          {/* Keyed on the rubric, not its revision: a refetch never replaces a draft. */}
          <RubricEditor
            key={rubric.data.id}
            orgId={orgId}
            rubric={rubric.data}
          />
        </>
      )}
    </ProfessorShell>
  );
}

// The editor's draft: each criterion and level carries a client key (stable
// across moves) besides the server's id, which a new one lacks.
interface DraftLevel extends RubricLevel {
  key: string;
}
interface DraftCriterion extends Omit<RubricCriterion, "levels"> {
  key: string;
  levels: DraftLevel[];
}
interface Draft {
  title: string;
  description: string;
  criteria: DraftCriterion[];
}

function useKeys() {
  const n = useRef(0);
  return () => `k${++n.current}`;
}

function draftOf(r: RubricInput, key: () => string): Draft {
  return {
    title: r.title,
    description: r.description,
    criteria: r.criteria.map((c) => ({
      ...c,
      key: key(),
      levels: c.levels.map((l) => ({ ...l, key: key() })),
    })),
  };
}

/** The document as saved: draft keys dropped (the API module keeps only the fields). */
const docOf = (d: Draft): RubricInput => d;

/** A draft's content without its client keys, to compare with the saved one. */
const contentOf = (d: RubricInput) =>
  JSON.stringify({
    title: d.title,
    description: d.description,
    criteria: d.criteria.map((c) => ({
      id: c.id,
      title: c.title,
      description: c.description,
      levels: c.levels.map((l) => ({
        id: l.id,
        title: l.title,
        description: l.description,
        points: l.points,
      })),
    })),
  });

function move<T>(list: T[], from: number, to: number): T[] {
  if (to < 0 || to >= list.length) return list;
  const out = [...list];
  const [x] = out.splice(from, 1);
  out.splice(to, 0, x!);
  return out;
}

function RubricEditor({ orgId, rubric }: { orgId: string; rubric?: Rubric }) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const toast = useToast();
  const key = useKeys();
  const template = () =>
    rubricTemplate({
      criterion: t("rubric.template.criterion"),
      levels: [
        t("rubric.template.level0"),
        t("rubric.template.level1"),
        t("rubric.template.level2"),
        t("rubric.template.level3"),
      ],
    });
  const [saved, setSaved] = useState<RubricInput>(() => rubric ?? template());
  const [draft, setDraft] = useState<Draft>(() => draftOf(saved, key));
  // The revision the draft was edited from: after a conflict, the stored one (the next save replaces it).
  const [base, setBase] = useState(rubric?.rev ?? 0);
  const [stored, setStored] = useState<Rubric | null>(null);
  const [confirming, setConfirming] = useState(false);
  // A move's announcement (aria-live), and the button to focus when the pressed one ends disabled.
  const [announce, setAnnounce] = useState("");
  const formRef = useRef<HTMLFormElement>(null);
  const focusAfter = useRef<string | null>(null);
  useEffect(() => {
    if (!focusAfter.current) return;
    formRef.current
      ?.querySelector<HTMLElement>(`[data-testid="${focusAfter.current}"]`)
      ?.focus();
    focusAfter.current = null;
  });
  const dirty = !rubric || contentOf(draft) !== contentOf(saved);
  const total = rubricTotal(draft.criteria);

  const save = useMutation({
    mutationFn: () =>
      rubric
        ? updateRubric(qc, rubric.id, base, docOf(draft))
        : createRubric(qc, docOf(draft)),
    onSuccess: (r) => {
      setStored(null);
      if (!rubric) {
        // Owner rule: after a create, the list.
        toast.push({ kind: "success", message: t("rubric.created") });
        void navigate({ to: "/workspace/$orgId/rubrics", params: { orgId } });
        return;
      }
      // The stored rubric is now the draft's: ids for the new parts, the new revision.
      setBase(r.rev);
      setSaved(r);
      setDraft(draftOf(r, key));
      toast.push({ kind: "success", message: t("rubric.saved") });
    },
    onError: (err) => {
      const cur = changedRubric(err);
      // The edits stay; the next save replaces the stored rubric.
      if (cur) {
        setBase(cur.rev);
        setStored(cur);
        // The page's title and the delete dialog name the stored rubric.
        qc.setQueryData(rubricKeys.detail(cur.id), cur);
        void qc.invalidateQueries({ queryKey: rubricKeys.list });
      }
    },
  });
  // After a conflict: the stored rubric replaces the draft (and the base is already its revision).
  const loadStored = (cur: Rubric) => {
    setSaved(cur);
    setDraft(draftOf(cur, key));
    setStored(null);
    save.reset();
  };
  const remove = useMutation({
    mutationFn: () => deleteRubric(qc, rubric!.id),
    onSuccess: () => {
      toast.push({ kind: "success", message: t("rubric.deleted") });
      void navigate({ to: "/workspace/$orgId/rubrics", params: { orgId } });
    },
  });
  const duplicate = useMutation({
    mutationFn: () => duplicateRubric(qc, rubric!.id),
    onSuccess: () => {
      toast.push({ kind: "success", message: t("rubric.duplicated") });
      void navigate({ to: "/workspace/$orgId/rubrics", params: { orgId } });
    },
  });

  const setCriterion = (i: number, c: Partial<DraftCriterion>) =>
    setDraft((d) => ({
      ...d,
      criteria: d.criteria.map((x, k) => (k === i ? { ...x, ...c } : x)),
    }));
  const setLevel = (i: number, j: number, l: Partial<DraftLevel>) =>
    setDraft((d) => ({
      ...d,
      criteria: d.criteria.map((x, k) =>
        k === i
          ? {
              ...x,
              levels: x.levels.map((y, m) => (m === j ? { ...y, ...l } : y)),
            }
          : x,
      ),
    }));
  const setLevels = (i: number, f: (ls: DraftLevel[]) => DraftLevel[]) =>
    setDraft((d) => ({
      ...d,
      criteria: d.criteria.map((x, k) =>
        k === i ? { ...x, levels: f(x.levels) } : x,
      ),
    }));
  const setCriteria = (f: (cs: DraftCriterion[]) => DraftCriterion[]) =>
    setDraft((d) => ({ ...d, criteria: f(d.criteria) }));
  const newLevel = (points: number): DraftLevel => ({
    key: key(),
    title: "",
    description: "",
    points,
  });
  const addCriterion = () =>
    setCriteria((cs) => [
      ...cs,
      {
        key: key(),
        title: "",
        description: "",
        levels: draftOf(template(), key).criteria[0]!.levels,
      },
    ]);
  // Moves one criterion (or one level of criterion i) from `from` to `to`; says where it went; keeps the focus
  // on an arrow when the pressed one ends disabled at the first or last place.
  const moveCriterion = (from: number, to: number) => {
    const count = draft.criteria.length;
    if (to < 0 || to >= count) return;
    setCriteria((cs) => move(cs, from, to));
    setAnnounce(t("rubric.criterion.moved", { position: to + 1, count }));
    if (to === 0) focusAfter.current = `rubric-c${to}-down`;
    else if (to === count - 1) focusAfter.current = `rubric-c${to}-up`;
  };
  const moveLevel = (i: number, from: number, to: number) => {
    const count = draft.criteria[i]!.levels.length;
    if (to < 0 || to >= count) return;
    setLevels(i, (ls) => move(ls, from, to));
    setAnnounce(
      t("rubric.level.moved", { position: to + 1, count, criterion: i + 1 }),
    );
    if (to === 0) focusAfter.current = `rubric-c${i}-l${to}-down`;
    else if (to === count - 1) focusAfter.current = `rubric-c${i}-l${to}-up`;
  };
  const addLevel = (i: number) =>
    setLevels(i, (ls) => [
      ...ls,
      newLevel(
        ls.length
          ? Math.min(
              RUBRIC_LIMITS.points,
              Math.max(...ls.map((l) => l.points || 0)) + 1,
            )
          : 0,
      ),
    ]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (dirty && !save.isPending) save.mutate();
  };
  const error =
    save.isError && !stored ? t(rubricErrorKey(save.error)) : undefined;

  return (
    <form
      ref={formRef}
      data-testid="rubric-form"
      noValidate
      onSubmit={submit}
      className="flex flex-col gap-6"
    >
      <p data-testid="rubric-announce" aria-live="polite" className="sr-only">
        {announce}
      </p>
      {rubric && (
        <div
          data-testid="rubric-tools"
          className="flex flex-wrap justify-end gap-2"
        >
          {/* A copy is of the saved rubric: not while the form holds unsaved edits. */}
          {dirty && (
            <span
              data-testid="rubric-duplicate-hint"
              id="rubric-duplicate-hint"
              className="self-center text-sm text-fg-muted"
            >
              {t("rubric.duplicateDirty")}
            </span>
          )}
          <Button
            testId="rubric-duplicate"
            variant="secondary"
            size="sm"
            disabled={dirty}
            aria-describedby={dirty ? "rubric-duplicate-hint" : undefined}
            loading={duplicate.isPending}
            onClick={() => duplicate.mutate()}
          >
            {t("rubric.duplicate")}
          </Button>
          <Button
            testId="rubric-delete"
            variant="ghost"
            size="sm"
            onClick={() => setConfirming(true)}
          >
            <Icon testId="rubric-delete-icon" name="trash" className="size-4" />
            {t("common.delete")}
          </Button>
        </div>
      )}
      {duplicate.isError && (
        <FormError
          testId="rubric-duplicate-error"
          message={t(rubricErrorKey(duplicate.error))}
        />
      )}

      {/* Read only while a save runs: what it answers becomes the draft. */}
      <fieldset
        data-testid="rubric-fields"
        disabled={save.isPending}
        className="m-0 flex min-w-0 flex-col gap-6 border-0 p-0"
      >
        <section
          data-testid="rubric-main"
          className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
        >
          <Input
            testId="rubric-title"
            label={t("rubric.field.title")}
            required
            dir="auto"
            maxLength={RUBRIC_LIMITS.title}
            value={draft.title}
            onChange={(e) => setDraft((d) => ({ ...d, title: e.target.value }))}
          />
          <Textarea
            testId="rubric-description"
            label={t("rubric.field.description")}
            dir="auto"
            rows={3}
            maxLength={RUBRIC_LIMITS.description}
            value={draft.description}
            onChange={(e) =>
              setDraft((d) => ({ ...d, description: e.target.value }))
            }
          />
        </section>

        <ol data-testid="rubric-criteria" className="flex flex-col gap-4">
          {draft.criteria.map((c, i) => (
            <CriterionCard
              key={c.key}
              index={i}
              count={draft.criteria.length}
              criterion={c}
              onChange={(x) => setCriterion(i, x)}
              onMove={(to) => moveCriterion(i, to)}
              onRemove={() => setCriteria((cs) => cs.filter((_, k) => k !== i))}
              onLevel={(j, l) => setLevel(i, j, l)}
              onMoveLevel={(j, to) => moveLevel(i, j, to)}
              onRemoveLevel={(j) =>
                setLevels(i, (ls) => ls.filter((_, k) => k !== j))
              }
              onAddLevel={() => addLevel(i)}
            />
          ))}
        </ol>
        {draft.criteria.length < RUBRIC_LIMITS.criteria && (
          <div
            data-testid="rubric-add-criterion-row"
            className="flex justify-start"
          >
            <Button
              testId="rubric-add-criterion"
              variant="secondary"
              onClick={addCriterion}
            >
              <Icon
                testId="rubric-add-criterion-icon"
                name="plus"
                className="size-4"
              />
              {t("rubric.addCriterion")}
            </Button>
          </div>
        )}
      </fieldset>

      {rubric && <RubricUsesPanel rubricId={rubric.id} />}

      {stored && (
        <div
          data-testid="rubric-changed"
          role="alert"
          className="flex flex-col gap-2 rounded-lg bg-warning-subtle p-3 text-sm text-warning-fg"
        >
          <p data-testid="rubric-changed-note">{t("rubric.changedNote")}</p>
          <div
            data-testid="rubric-changed-actions"
            className="flex justify-end"
          >
            <Button
              testId="rubric-changed-reload"
              variant="secondary"
              size="sm"
              onClick={() => loadStored(stored)}
            >
              {t("rubric.reload")}
            </Button>
          </div>
        </div>
      )}
      {error && <FormError testId="rubric-save-error" message={error} />}

      <div
        data-testid="rubric-footer"
        className="sticky bottom-0 flex flex-wrap items-center justify-between gap-3 border-t border-border bg-bg/90 py-3 backdrop-blur"
      >
        <p
          data-testid="rubric-total"
          aria-live="polite"
          className="text-sm font-semibold tabular-nums"
        >
          {t("rubric.total", { points: total })}
        </p>
        <div data-testid="rubric-actions" className="flex gap-2">
          {rubric && (
            <Button
              testId="rubric-reset"
              variant="ghost"
              disabled={(!dirty && !stored) || save.isPending}
              onClick={() => {
                // After a conflict the base is the stored revision: cancelling takes the stored rubric, never the older one.
                if (stored) return loadStored(stored);
                setDraft(draftOf(saved, key));
                save.reset();
              }}
            >
              {t("common.cancel")}
            </Button>
          )}
          <Button
            testId="rubric-save"
            type="submit"
            disabled={!dirty}
            loading={save.isPending}
          >
            {rubric ? t("common.save") : t("common.create")}
          </Button>
        </div>
      </div>

      {rubric && (
        <ConfirmModal
          testId="rubric-delete-confirm"
          open={confirming}
          title={t("rubric.deleteTitle")}
          body={t("rubric.deleteBody", { title: rubric.title })}
          confirmLabel={t("common.delete")}
          pending={remove.isPending}
          error={remove.isError ? t(rubricErrorKey(remove.error)) : undefined}
          onConfirm={() => remove.mutate()}
          onClose={() => {
            setConfirming(false);
            remove.reset();
          }}
        />
      )}
    </form>
  );
}

/** A small icon button with an accessible name (move, remove). */
function IconButton({
  testId,
  label,
  icon,
  disabled,
  onClick,
}: {
  testId: string;
  label: string;
  icon: IconName;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      testId={testId}
      variant="ghost"
      size="sm"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className="px-2"
    >
      <Icon testId={`${testId}-icon`} name={icon} className="size-4" />
    </Button>
  );
}

function CriterionCard({
  index: i,
  count,
  criterion: c,
  onChange,
  onMove,
  onRemove,
  onLevel,
  onMoveLevel,
  onRemoveLevel,
  onAddLevel,
}: {
  index: number;
  count: number;
  criterion: DraftCriterion;
  onChange: (c: Partial<DraftCriterion>) => void;
  onMove: (to: number) => void;
  onRemove: () => void;
  onLevel: (j: number, l: Partial<DraftLevel>) => void;
  onMoveLevel: (j: number, to: number) => void;
  onRemoveLevel: (j: number) => void;
  onAddLevel: () => void;
}) {
  const { t } = useI18n();
  const id = `rubric-c${i}`;
  const n = i + 1;
  return (
    <li
      data-testid={id}
      className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <div
        data-testid={`${id}-head`}
        className="flex flex-wrap items-center justify-between gap-2"
      >
        <h2 data-testid={`${id}-heading`} className="text-base font-semibold">
          {t("rubric.criterion.label", { n })}
        </h2>
        <div data-testid={`${id}-tools`} className="flex items-center gap-1">
          <span
            data-testid={`${id}-max`}
            className="me-2 text-sm text-fg-muted tabular-nums"
          >
            {t("rubric.criterion.max", { points: criterionMax(c) })}
          </span>
          <IconButton
            testId={`${id}-up`}
            label={t("rubric.criterion.up", { n })}
            icon="chevronUp"
            disabled={i === 0}
            onClick={() => onMove(i - 1)}
          />
          <IconButton
            testId={`${id}-down`}
            label={t("rubric.criterion.down", { n })}
            icon="chevronDown"
            disabled={i === count - 1}
            onClick={() => onMove(i + 1)}
          />
          <IconButton
            testId={`${id}-remove`}
            label={t("rubric.criterion.remove", { n })}
            icon="trash"
            disabled={count === 1}
            onClick={onRemove}
          />
        </div>
      </div>
      <Input
        testId={`${id}-title`}
        label={t("rubric.criterion.title")}
        required
        dir="auto"
        maxLength={RUBRIC_LIMITS.criterionTitle}
        value={c.title}
        onChange={(e) => onChange({ title: e.target.value })}
      />
      <Textarea
        testId={`${id}-description`}
        label={t("rubric.criterion.description")}
        dir="auto"
        rows={2}
        maxLength={RUBRIC_LIMITS.criterionDescription}
        value={c.description}
        onChange={(e) => onChange({ description: e.target.value })}
      />
      <ol
        data-testid={`${id}-levels`}
        className="flex flex-col gap-3"
        aria-label={t("rubric.levels")}
      >
        {c.levels.map((l, j) => {
          const lid = `${id}-l${j}`;
          const m = j + 1;
          return (
            <li
              key={l.key}
              data-testid={lid}
              className="grid gap-3 rounded-xl border border-border p-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_7rem_auto] sm:items-end"
            >
              <Input
                testId={`${lid}-title`}
                label={t("rubric.level.title", { n: m })}
                required
                dir="auto"
                maxLength={RUBRIC_LIMITS.levelTitle}
                value={l.title}
                onChange={(e) => onLevel(j, { title: e.target.value })}
              />
              <Textarea
                testId={`${lid}-description`}
                label={t("rubric.level.description")}
                dir="auto"
                rows={1}
                maxLength={RUBRIC_LIMITS.levelDescription}
                value={l.description}
                onChange={(e) => onLevel(j, { description: e.target.value })}
              />
              <Input
                testId={`${lid}-points`}
                label={t("rubric.level.points")}
                type="number"
                inputMode="decimal"
                min={0}
                max={RUBRIC_LIMITS.points}
                step={0.01}
                className="text-end tabular-nums"
                value={Number.isFinite(l.points) ? l.points : ""}
                onChange={(e) =>
                  onLevel(j, {
                    points:
                      e.target.value === ""
                        ? Number.NaN
                        : Number(e.target.value),
                  })
                }
              />
              <div
                data-testid={`${lid}-tools`}
                className="flex items-center gap-1 sm:pb-1"
              >
                <IconButton
                  testId={`${lid}-up`}
                  label={t("rubric.level.up", { n: m, criterion: n })}
                  icon="chevronUp"
                  disabled={j === 0}
                  onClick={() => onMoveLevel(j, j - 1)}
                />
                <IconButton
                  testId={`${lid}-down`}
                  label={t("rubric.level.down", { n: m, criterion: n })}
                  icon="chevronDown"
                  disabled={j === c.levels.length - 1}
                  onClick={() => onMoveLevel(j, j + 1)}
                />
                <IconButton
                  testId={`${lid}-remove`}
                  label={t("rubric.level.remove", { n: m, criterion: n })}
                  icon="trash"
                  disabled={c.levels.length === 1}
                  onClick={() => onRemoveLevel(j)}
                />
              </div>
            </li>
          );
        })}
      </ol>
      {c.levels.length < RUBRIC_LIMITS.levels && (
        <div data-testid={`${id}-add-level-row`} className="flex justify-start">
          <Button
            testId={`${id}-add-level`}
            variant="ghost"
            size="sm"
            onClick={onAddLevel}
          >
            <Icon
              testId={`${id}-add-level-icon`}
              name="plus"
              className="size-4"
            />
            {t("rubric.addLevel")}
          </Button>
        </div>
      )}
    </li>
  );
}
