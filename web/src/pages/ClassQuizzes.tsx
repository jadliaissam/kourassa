// The class's Quizzes tab (M3-T05, redesigned in UX8-T02; docs/specs/quizzes.md):
// the class's quizzes newest first with the list read's figures (UX8-T01s:
// per-quiz stats, counts and KPIs). The state chips and the search narrow the
// loaded list in the browser; a new quiz is created by its title in a dialog
// and opens in the builder. Quizzes of another class can be imported (M3-T12).
// A phone keeps two KPIs, the row's title and menu, and a floating button.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useMemo, useState, type FormEvent } from "react";
import { ConfirmModal, FormError } from "../admin/period-ui";
import { errorMessageKey } from "../api/messages";
import { meQuery } from "../auth/session";
import { useI18n } from "../i18n/i18n-context";
import { useFormat } from "../i18n/time-zone";
import { formatNumber, formatPercent, type Formatters } from "../i18n/format";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { buttonClasses } from "../ui/button-styles";
import { cn } from "../ui/cn";
import { EmptyState } from "../ui/EmptyState";
import { ChipRow, FilterChip } from "../ui/FilterChip";
import { Icon } from "../ui/Icon";
import { Input } from "../ui/Input";
import { Menu, MenuItem } from "../ui/Menu";
import { Modal } from "../ui/Modal";
import { ProgressBar } from "../ui/ProgressBar";
import { SearchField } from "../ui/SearchField";
import { Skeleton } from "../ui/Skeleton";
import { StatCard, StatGrid } from "../ui/StatCard";
import { useIsPhone } from "../ui/useIsPhone";
import {
  createQuiz,
  deleteQuiz,
  QUIZ_ERRORS,
  quizzesQuery,
  STATE_TONE,
  type QuizKpis,
  type QuizState,
  type QuizSummary,
} from "../workspace/quizzes-api";
import { ImportQuizzesDialog } from "./ImportQuizzesDialog";

type Filter = "all" | QuizState;
const FILTERS: Filter[] = ["all", "draft", "scheduled", "open", "closed"];
const QUIZ_ROUTE = "/workspace/$orgId/classes/$classId/quizzes/$quizId";

/**
 * The quiz's window as the artboards write it: `19/11 · 10:00 → 11:30` on one day,
 * `13/11 16:00 → 16/11 20:00` over several; a phone shortens those to `13/11 → 16/11`.
 */
function windowText(
  fmt: Formatters,
  opens: string,
  closes: string,
  phone: boolean,
): string {
  const day = (iso: string) => fmt.dayMonth(iso);
  if (day(opens) === day(closes))
    return `${day(opens)} · ${fmt.time(opens)} → ${fmt.time(closes)}`;
  if (phone) return `${day(opens)} → ${day(closes)}`;
  return `${day(opens)} ${fmt.time(opens)} → ${day(closes)} ${fmt.time(closes)}`;
}

const norm = (s: string) =>
  s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

export function QuizzesTab({
  classId,
  readOnly: archived,
}: {
  classId: string;
  readOnly: boolean;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const { orgId } = useParams({ strict: false }) as { orgId: string };
  const list = useQuery(quizzesQuery(classId));
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");
  const [creating, setCreating] = useState(false);
  const [importing, setImporting] = useState(false);
  const phone = useIsPhone();
  // A read-only impersonation cannot write: no creation, no import, no delete.
  const impersonating = Boolean(
    useQuery({ ...meQuery, enabled: false }).data?.impersonator_id,
  );
  const readOnly = archived || impersonating;
  const quizzes = list.data?.quizzes;
  const counts = useMemo(() => {
    const c = { all: 0, draft: 0, scheduled: 0, open: 0, closed: 0 };
    for (const q of quizzes ?? []) {
      c.all++;
      c[q.state]++;
    }
    return c;
  }, [quizzes]);
  const shown = useMemo(() => {
    const needle = norm(search.trim());
    return (quizzes ?? []).filter(
      (q) =>
        (filter === "all" || q.state === filter) &&
        (!needle || norm(q.title).includes(needle)),
    );
  }, [quizzes, filter, search]);
  const toGrade =
    list.data?.counts?.to_grade ??
    (quizzes ?? []).reduce((n, q) => n + (q.stats?.to_grade ?? 0), 0);
  // The server leaves out the closed quizzes of a class with no students: the note counts what the average does.
  const closedCounted = (quizzes ?? []).filter(
    (q) => q.state === "closed" && (q.stats?.total ?? 1) > 0,
  ).length;
  const clear = () => {
    setFilter("all");
    setSearch("");
  };
  return (
    <section
      data-testid="quizzes"
      aria-label={t("class.tab.quizzes")}
      aria-busy={list.isFetching}
      className={cn("flex flex-col gap-4", !readOnly && "max-md:pb-20")}
    >
      <div
        data-testid="quizzes-heading"
        className="flex flex-wrap items-end justify-between gap-3"
      >
        <div data-testid="quizzes-heading-text" className="min-w-0">
          <h2
            data-testid="quizzes-title"
            className="text-title-root md:text-title-1"
          >
            {t("class.tab.quizzes")}
          </h2>
          {quizzes && quizzes.length > 0 && (
            <p
              data-testid="quizzes-summary"
              className="text-body-sm text-fg-muted md:text-body"
            >
              {[
                t("qlist.count", { count: counts.all }),
                counts.draft > 0
                  ? t("qlist.drafts", { count: counts.draft })
                  : "",
                toGrade > 0 ? t("qlist.toGradeCount", { count: toGrade }) : "",
              ]
                .filter(Boolean)
                .join(" · ")}
            </p>
          )}
        </div>
        {!readOnly && (
          <div data-testid="quizzes-actions" className="flex flex-wrap gap-2">
            {!phone && (
              <Button
                testId="quizzes-import-open"
                variant="secondary"
                onClick={() => setImporting(true)}
              >
                <Icon
                  testId="quizzes-import-open-icon"
                  name="download"
                  className="size-4"
                />
                {t("quizzes.import.open")}
              </Button>
            )}
            <Button
              testId="quizzes-new-open"
              className="max-md:hidden"
              onClick={() => setCreating(true)}
            >
              <Icon
                testId="quizzes-new-open-icon"
                name="plus"
                className="size-4"
              />
              {t("quizzes.newTitle")}
            </Button>
          </div>
        )}
      </div>
      {readOnly && (
        <p
          data-testid="quizzes-read-only"
          role="status"
          className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary"
        >
          {t(
            impersonating
              ? "qlist.readOnly.impersonation"
              : "qlist.readOnly.archived",
          )}
        </p>
      )}
      {!readOnly && (
        <ImportQuizzesDialog
          classId={classId}
          open={importing}
          onClose={() => setImporting(false)}
        />
      )}
      {!readOnly && (
        <NewQuizDialog
          classId={classId}
          open={creating}
          onClose={() => setCreating(false)}
        />
      )}
      {list.isPending ? (
        <QuizzesSkeleton />
      ) : list.isError ? (
        <div
          data-testid="quizzes-failed"
          className="flex flex-wrap items-center gap-3"
        >
          <FormError
            testId="quizzes-error"
            message={t(errorMessageKey(list.error, QUIZ_ERRORS))}
          />
          <Button
            testId="quizzes-retry"
            size="sm"
            variant="secondary"
            onClick={() => void list.refetch()}
          >
            {t("qlist.retry")}
          </Button>
        </div>
      ) : (
        <>
          {list.data.kpis && quizzes && quizzes.length > 0 && (
            <Kpis kpis={list.data.kpis} closed={closedCounted} />
          )}
          {quizzes && quizzes.length === 0 ? (
            <EmptyState
              testId="quizzes-empty"
              icon="inbox"
              title={t("quizzes.empty")}
              description={t("quizzes.emptyHint")}
            />
          ) : (
            <div
              data-testid="quizzes-panel"
              className="flex min-w-0 flex-col rounded-2xl border border-border bg-surface shadow-sm max-md:rounded-xl"
            >
              <div
                data-testid="quizzes-bar"
                className="flex flex-wrap items-center gap-2 md:px-4.5 md:py-3.5"
              >
                <div
                  data-testid="quizzes-filters-slot"
                  className="min-w-0 max-md:w-full md:flex-1"
                >
                  <ChipRow
                    testId="quizzes-filters"
                    label={t("qlist.filter.label")}
                  >
                    {FILTERS.filter(
                      (f) =>
                        !phone || f === "all" || f === filter || counts[f] > 0,
                    ).map((f) => (
                      <FilterChip
                        key={f}
                        testId={`quizzes-filter-${f}`}
                        pressed={filter === f}
                        count={fmt.number(counts[f])}
                        onClick={() => setFilter(f)}
                      >
                        {t(`qlist.filter.${f}`)}
                      </FilterChip>
                    ))}
                  </ChipRow>
                </div>
                <div
                  data-testid="quizzes-search-slot"
                  className="w-full px-4 pb-3 md:w-65 md:p-0"
                >
                  <SearchField
                    testId="quizzes-search"
                    label={t("qlist.search")}
                    placeholder={t("qlist.search")}
                    clearLabel={t("qlist.searchClear")}
                    size="md"
                    value={search}
                    onChange={setSearch}
                  />
                </div>
              </div>
              {shown.length === 0 ? (
                <div
                  data-testid="quizzes-nomatch-slot"
                  className="border-t border-border p-4"
                >
                  <EmptyState
                    testId="quizzes-nomatch"
                    icon="search"
                    title={t("qlist.noMatch")}
                    description={t("qlist.noMatchHint")}
                    action={
                      <Button
                        testId="quizzes-clear"
                        variant="secondary"
                        onClick={clear}
                      >
                        {t("qlist.clear")}
                      </Button>
                    }
                  />
                </div>
              ) : (
                <ul
                  data-testid="quizzes-list"
                  aria-label={t("qlist.listLabel")}
                  className="flex flex-col divide-y divide-border border-t border-border"
                >
                  {shown.map((q) => (
                    <QuizRow
                      key={q.id}
                      quiz={q}
                      orgId={orgId}
                      classId={classId}
                      readOnly={readOnly}
                      phone={phone}
                    />
                  ))}
                </ul>
              )}
            </div>
          )}
        </>
      )}
      {!readOnly && (
        <button
          type="button"
          data-testid="quizzes-new-floating"
          onClick={() => setCreating(true)}
          className={buttonClasses(
            "primary",
            "lg",
            "fixed end-4 bottom-[calc(var(--bottom-bar-height,0px)+1rem)] z-20 rounded-pill shadow-lg md:hidden",
          )}
        >
          <Icon
            testId="quizzes-new-floating-icon"
            name="plus"
            className="size-4"
          />
          {t("quizzes.newTitle")}
        </button>
      )}
    </section>
  );
}

/** The shape of the screen while the list loads: KPI tiles then the panel, so nothing shifts when it lands. */
function QuizzesSkeleton() {
  return (
    <div
      data-testid="quizzes-loading"
      aria-hidden="true"
      className="flex flex-col gap-4"
    >
      <div
        data-testid="quizzes-loading-kpis"
        className="grid grid-cols-2 gap-2.5 md:grid-cols-4 md:gap-3"
      >
        {[0, 1, 2, 3].map((i) => (
          <Skeleton
            key={i}
            testId={`quizzes-loading-kpi-${i}`}
            className={cn(
              "h-24 rounded-2xl",
              (i === 1 || i === 3) && "max-md:hidden",
            )}
          />
        ))}
      </div>
      <div data-testid="quizzes-loading-rows" className="flex flex-col gap-3">
        {[0, 1, 2].map((i) => (
          <Skeleton
            key={i}
            testId={`quizzes-loading-row-${i}`}
            className="h-20 rounded-2xl"
          />
        ))}
      </div>
    </div>
  );
}

function Kpis({ kpis, closed }: { kpis: QuizKpis; closed: number }) {
  const { t } = useI18n();
  const fmt = useFormat();
  const next = kpis.next_quiz;
  return (
    <StatGrid testId="quizzes-kpis" label={t("qlist.kpi.label")}>
      <StatCard
        testId="quizzes-kpi-participation"
        label={t("qlist.kpi.participation")}
        value={
          kpis.participation_avg === null
            ? "—"
            : formatPercent(fmt, kpis.participation_avg * 100, 0)
        }
        note={
          closed > 0
            ? t("qlist.kpi.participationNote", { count: closed })
            : t("qlist.kpi.participationNone")
        }
      />
      <StatCard
        testId="quizzes-kpi-average"
        label={t("qlist.kpi.average")}
        value={
          kpis.class_average === null
            ? "—"
            : formatNumber(fmt, kpis.class_average, 1)
        }
        unit={kpis.class_average === null ? undefined : "/20"}
        note={t("qlist.kpi.averageNote")}
        className="max-md:hidden"
      />
      <StatCard
        testId="quizzes-kpi-to-grade"
        label={t("qlist.kpi.toGrade")}
        value={fmt.number(kpis.to_grade)}
        tone={kpis.to_grade > 0 ? "todo" : "default"}
        note={t("qlist.kpi.toGradeNote")}
      />
      <StatCard
        testId="quizzes-kpi-next"
        label={t("qlist.kpi.next")}
        value={next ? fmt.dayMonth(next.opens_at) : "—"}
        note={
          next ? (
            <span data-testid="quizzes-kpi-next-title" dir="auto">
              {next.title}
            </span>
          ) : (
            t("qlist.kpi.nextNone")
          )
        }
        className="max-md:hidden"
      />
    </StatGrid>
  );
}

function QuizRow({
  quiz: q,
  orgId,
  classId,
  readOnly,
  phone,
}: {
  quiz: QuizSummary;
  orgId: string;
  classId: string;
  readOnly: boolean;
  phone: boolean;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const qc = useQueryClient();
  const [deleting, setDeleting] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteQuiz(qc, classId, q.id),
    onSuccess: () => setDeleting(false),
  });
  const id = `quizzes-q-${q.id}`;
  const s = q.stats;
  const draft = q.state === "draft";
  const editing = draft || q.state === "scheduled";
  const rate = s && s.total > 0 ? Math.round((s.submitted / s.total) * 100) : 0;
  return (
    <li
      data-testid={id}
      className="relative flex flex-wrap items-center gap-x-5 gap-y-3 px-4 py-4 md:px-4.5"
    >
      <div data-testid={`${id}-main`} className="min-w-0 flex-[1_1_22rem]">
        <div
          data-testid={`${id}-head`}
          className="flex flex-wrap items-center gap-2"
        >
          <Link
            data-testid={`${id}-open`}
            to={QUIZ_ROUTE}
            params={{ orgId, classId, quizId: q.id }}
            dir="auto"
            className="min-w-0 break-words text-body font-semibold hover:text-accent max-md:text-body-sm max-md:after:absolute max-md:after:inset-0"
          >
            {q.title}
          </Link>
          <Badge testId={`${id}-state`} tone={STATE_TONE[q.state]}>
            {t(`quizzes.state.${q.state}`)}
          </Badge>
        </div>
        <div
          data-testid={`${id}-meta`}
          className="mt-1 flex flex-wrap gap-x-3.5 gap-y-1 text-caption text-fg-muted"
        >
          {phone ? (
            // MQuizzes: a draft says what it holds, the others when they ran.
            <span data-testid={`${id}-phone-line`} className="tabular-nums">
              {draft || !q.opens_at || !q.closes_at ? (
                <>
                  {t("quizzes.summary", {
                    count: q.questions,
                    points: formatNumber(fmt, q.max_points, 2),
                  })}
                  {q.time_limit_minutes
                    ? ` · ${t("qlist.minutes", { count: q.time_limit_minutes })}`
                    : ""}
                </>
              ) : (
                <bdi data-testid={`${id}-window-text`}>
                  {windowText(fmt, q.opens_at, q.closes_at, true)}
                </bdi>
              )}
            </span>
          ) : (
            <>
              <span data-testid={`${id}-questions`} className="tabular-nums">
                {t("quizzes.summary", {
                  count: q.questions,
                  points: formatNumber(fmt, q.max_points, 2),
                })}
              </span>
              {q.opens_at && q.closes_at && (
                <span
                  data-testid={`${id}-window`}
                  className="inline-flex items-center gap-1.5 tabular-nums"
                >
                  <Icon
                    testId={`${id}-window-icon`}
                    name="calendar"
                    size={13}
                  />
                  <bdi data-testid={`${id}-window-text`}>
                    {windowText(fmt, q.opens_at, q.closes_at, false)}
                  </bdi>
                </span>
              )}
              <span
                data-testid={`${id}-limit`}
                className="inline-flex items-center gap-1.5 tabular-nums"
              >
                <Icon testId={`${id}-limit-icon`} name="clock" size={13} />
                {q.time_limit_minutes
                  ? t("qlist.minutes", { count: q.time_limit_minutes })
                  : t("qlist.noLimit")}
              </span>
            </>
          )}
        </div>
      </div>
      {phone ? (
        <div
          data-testid={`${id}-pills`}
          className="flex min-w-0 basis-full flex-wrap items-center gap-1.5"
        >
          {draft ? (
            <Badge testId={`${id}-unpublished`}>
              {t(q.opens_at ? "qlist.notPublished" : "qlist.noOpeningPhone")}
            </Badge>
          ) : (
            s && (
              <>
                <Badge testId={`${id}-submitted`}>
                  {t("qlist.phone.submitted", {
                    submitted: fmt.number(s.submitted),
                    total: fmt.number(s.total),
                  })}
                </Badge>
                {s.average !== null && (
                  <Badge testId={`${id}-average`}>
                    {t("qlist.phone.average", {
                      value: formatNumber(fmt, s.average, 1),
                    })}
                  </Badge>
                )}
                {s.to_grade > 0 && (
                  <Badge testId={`${id}-to-grade`}>
                    {t("qlist.phone.toGrade", { count: s.to_grade })}
                  </Badge>
                )}
                {q.state === "closed" && (
                  <Badge testId={`${id}-published`}>
                    {t(s.published ? "qlist.published" : "qlist.unpublished")}
                  </Badge>
                )}
              </>
            )
          )}
        </div>
      ) : (
        <div
          data-testid={`${id}-stats`}
          className="flex min-w-0 flex-[1_1_22rem] flex-wrap items-center gap-x-4.5 gap-y-1.5 text-body-sm"
        >
          {draft ? (
            <span data-testid={`${id}-unpublished`} className="text-fg-muted">
              {t("qlist.notPublished")}
              {!q.opens_at && (
                <>
                  {" · "}
                  <span
                    data-testid={`${id}-no-opening`}
                    className="font-semibold text-warning-fg"
                  >
                    {t("qlist.noOpening")}
                  </span>
                </>
              )}
            </span>
          ) : (
            s && (
              <>
                <span
                  data-testid={`${id}-submitted`}
                  className="inline-flex items-center gap-2"
                >
                  <ProgressBar
                    testId={`${id}-progress`}
                    className="w-17.5"
                    value={rate}
                    label={t("qlist.submittedLabel")}
                    valueText={t("qlist.submittedValue", {
                      submitted: s.submitted,
                      total: s.total,
                    })}
                  />
                  <strong
                    data-testid={`${id}-submitted-count`}
                    className="tabular-nums"
                  >
                    {fmt.number(s.submitted)}
                  </strong>
                  <span
                    data-testid={`${id}-submitted-of`}
                    className="text-fg-muted tabular-nums"
                  >
                    {t("qlist.submittedOf", { total: fmt.number(s.total) })}
                  </span>
                </span>
                {s.average !== null && (
                  <span data-testid={`${id}-average`} className="tabular-nums">
                    <span
                      data-testid={`${id}-average-label`}
                      className="text-fg-muted"
                    >
                      {t("qlist.average")}
                    </span>{" "}
                    <strong
                      data-testid={`${id}-average-value`}
                      className={cn(s.average < 10 && "text-danger-fg")}
                    >
                      {formatNumber(fmt, s.average, 1)}
                    </strong>
                    <span
                      data-testid={`${id}-average-unit`}
                      className="text-fg-muted"
                    >
                      /20
                    </span>
                  </span>
                )}
                {s.to_grade > 0 && (
                  <Badge testId={`${id}-to-grade`} tone="todo">
                    {t("qlist.toGradeCount", { count: s.to_grade })}
                  </Badge>
                )}
                {q.state === "closed" && (
                  <Badge
                    testId={`${id}-published`}
                    tone={s.published ? "success" : "neutral"}
                  >
                    {t(s.published ? "qlist.published" : "qlist.unpublished")}
                  </Badge>
                )}
              </>
            )
          )}
        </div>
      )}
      <div
        data-testid={`${id}-actions`}
        className="relative z-1 flex items-center gap-1.5 max-md:ms-auto"
      >
        {!phone && (
          <Link
            data-testid={`${id}-primary`}
            to={QUIZ_ROUTE}
            params={{ orgId, classId, quizId: q.id }}
            className={buttonClasses(editing ? "primary" : "secondary", "sm")}
          >
            <Icon
              testId={`${id}-primary-icon`}
              name={editing ? "pencil" : "stats"}
              className="size-4"
            />
            {t(editing ? "qlist.continue" : "qlist.results")}
          </Link>
        )}
        <Menu
          testId={`${id}-menu`}
          label={t("qlist.actionsOf", { title: q.title })}
          trigger={<Icon testId={`${id}-menu-icon`} name="more" size={18} />}
          triggerClassName="size-9 max-md:size-11 rounded-md text-fg-muted hover:bg-surface-muted"
          fixed
        >
          {(close) => (
            <>
              <LinkItem
                id={`${id}-menu-open`}
                orgId={orgId}
                classId={classId}
                quizId={q.id}
                icon={editing ? "pencil" : "stats"}
                close={close}
              >
                {t(editing ? "qlist.continue" : "qlist.results")}
              </LinkItem>
              {!readOnly && editing && (
                <MenuItem
                  testId={`${id}-menu-delete`}
                  close={close}
                  icon="trash"
                  tone="danger"
                  onSelect={() => setDeleting(true)}
                >
                  {t("quizzes.delete")}
                </MenuItem>
              )}
            </>
          )}
        </Menu>
      </div>
      {deleting && (
        <ConfirmModal
          testId={`${id}-delete-confirm`}
          open
          title={t("quizzes.deleteTitle", { title: q.title })}
          body={t("quizzes.deleteBody")}
          confirmLabel={t("common.delete")}
          pending={remove.isPending}
          error={
            remove.isError
              ? t(errorMessageKey(remove.error, QUIZ_ERRORS))
              : undefined
          }
          onConfirm={() => remove.mutate()}
          onClose={() => {
            setDeleting(false);
            remove.reset();
          }}
        />
      )}
    </li>
  );
}

/** A menu entry that opens the quiz. */
function LinkItem({
  id,
  orgId,
  classId,
  quizId,
  icon,
  close,
  children,
}: {
  id: string;
  orgId: string;
  classId: string;
  quizId: string;
  icon: "pencil" | "stats";
  close: () => void;
  children: string;
}) {
  const navigate = useNavigate();
  return (
    <MenuItem
      testId={id}
      close={close}
      icon={icon}
      onSelect={() =>
        void navigate({ to: QUIZ_ROUTE, params: { orgId, classId, quizId } })
      }
    >
      {children}
    </MenuItem>
  );
}

/** "Nouveau quiz": the title, then the builder (a new quiz has no questions yet). */
function NewQuizDialog({
  classId,
  open,
  onClose,
}: {
  classId: string;
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const { orgId } = useParams({ strict: false }) as { orgId: string };
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [title, setTitle] = useState("");
  const create = useMutation({
    mutationFn: () => createQuiz(qc, classId, title),
    onSuccess: (q) => {
      setTitle("");
      onClose();
      void navigate({
        to: QUIZ_ROUTE,
        params: { orgId, classId, quizId: q.id },
      });
    },
  });
  const submit = (e?: FormEvent) => {
    e?.preventDefault();
    if (title.trim() && !create.isPending) create.mutate();
  };
  const close = () => {
    setTitle("");
    create.reset();
    onClose();
  };
  return (
    <Modal
      testId="quizzes-create"
      open={open}
      onClose={close}
      busy={create.isPending}
      title={t("quizzes.newTitle")}
      closeLabel={t("common.close")}
      footer={
        <>
          <Button
            testId="quizzes-new-cancel"
            variant="secondary"
            disabled={create.isPending}
            onClick={close}
          >
            {t("common.cancel")}
          </Button>
          <Button
            testId="quizzes-new-submit"
            disabled={!title.trim()}
            loading={create.isPending}
            onClick={() => submit()}
          >
            {t("quizzes.new")}
          </Button>
        </>
      }
    >
      <form
        data-testid="quizzes-new-form"
        noValidate
        onSubmit={submit}
        className="flex flex-col gap-3"
      >
        <Input
          testId="quizzes-new-title"
          label={t("quizzes.field.title")}
          placeholder={t("quizzes.newPlaceholder")}
          dir="auto"
          value={title}
          maxLength={200}
          onChange={(e) => setTitle(e.target.value)}
        />
        {create.isError && (
          <FormError
            testId="quizzes-new-error"
            message={t(errorMessageKey(create.error, QUIZ_ERRORS))}
          />
        )}
      </form>
    </Modal>
  );
}
