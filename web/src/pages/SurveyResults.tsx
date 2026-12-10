// A survey's results, the professor's side (SV-T07; server: SV-T02s,
// docs/specs/surveys.md §2 "Results" and §5 "Anonymity of the results"): the
// counts and response rate, the summary of each question, the responses (with
// one response in a dialog) and the respondents, under the shared filters.
// Anonymous responses below the floor are withheld by the server; the notice
// says how many, and never which.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { FormError } from "../admin/period-ui";
import { errorMessageKey } from "../api/messages";
import { useI18n } from "../i18n/i18n-context";
import type { MessageKey } from "../i18n/messages";
import { useFormat } from "../i18n/time-zone";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Dialog } from "../ui/Dialog";
import { EmptyState } from "../ui/EmptyState";
import { Icon } from "../ui/Icon";
import { InfoBanner } from "../ui/InfoBanner";
import { Pagination } from "../ui/Pagination";
import { Skeleton } from "../ui/Skeleton";
import { StatCard } from "../ui/StatCard";
import { Table, type TableColumn } from "../ui/Table";
import { Tabs } from "../ui/Tabs";
import {
  SURVEY_ERRORS,
  type FormQuestion,
  type Survey,
} from "../workspace/surveys-api";
import {
  NO_FILTERS,
  RESULTS_PAGE,
  responseQuery,
  responsesQuery,
  respondentsQuery,
  resultsQuery,
  type Respondent,
  type ResultCounts,
  type ResultFilters,
  type SurveyResponse,
} from "../workspace/surveys-results-api";
import { SurveyFilters } from "./SurveyFilters";
import { QuestionCard } from "./SurveyResultsCards";

interface Props {
  classId: string;
  s: Survey;
  onBack: () => void;
  onExport: () => void;
}

const ERRORS: Partial<Record<string, MessageKey>> = {
  ...SURVEY_ERRORS,
  invalid_filter: "surveys.results.error.filter",
};

const questionsOf = (s: Survey): FormQuestion[] =>
  (s.form?.pages ?? [])
    .flatMap((p) => p.questions)
    .filter((q) => q.type !== "statement");

export function SurveyResults({ classId, s, onBack, onExport }: Props) {
  const { t } = useI18n();
  const [filters, setFilters] = useState<ResultFilters>(NO_FILTERS);
  const [page, setPage] = useState(0);
  const [tab, setTab] = useState("summary");
  const [opened, setOpened] = useState<string | null>(null);
  const res = useQuery({
    ...resultsQuery(classId, s.id, filters),
    retry: false,
  });
  const c = res.data?.counts;
  const change = (f: ResultFilters) => {
    setFilters(f);
    setPage(0);
  };
  return (
    <div data-testid="results" className="flex min-w-0 flex-col gap-4">
      <button
        type="button"
        data-testid="results-back"
        onClick={onBack}
        className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent"
      >
        <Icon
          testId="results-back-icon"
          name="chevronLeft"
          className="size-4 rtl:-scale-x-100"
        />
        {t("surveys.results.back")}
      </button>
      <div
        data-testid="results-head"
        className="flex flex-wrap items-start justify-between gap-3"
      >
        <h2
          data-testid="results-title"
          dir="auto"
          className="min-w-0 flex-1 basis-64 break-words text-title-root md:text-title-1"
        >
          {t("surveys.results.title", { title: s.title })}
        </h2>
        <Button
          testId="results-export"
          variant="secondary"
          icon="download"
          className="max-md:w-full"
          onClick={onExport}
        >
          {t("surveys.export.open")}
        </Button>
      </div>
      <SurveyFilters
        testId="results-filters"
        classId={classId}
        access={s.access}
        value={filters}
        onChange={change}
      />
      {res.isPending && (
        <div
          data-testid="results-loading"
          aria-hidden="true"
          className="flex flex-col gap-3"
        >
          <Skeleton
            testId="results-loading-counts"
            className="h-20 rounded-2xl"
          />
          <Skeleton
            testId="results-loading-body"
            className="h-48 rounded-2xl"
          />
        </div>
      )}
      {res.isError && (
        <div
          data-testid="results-failed"
          className="flex flex-col items-start gap-2"
        >
          <FormError
            testId="results-error"
            message={t(errorMessageKey(res.error, ERRORS))}
          />
          <Button
            testId="results-retry"
            size="sm"
            variant="secondary"
            onClick={() => void res.refetch()}
          >
            {t("surveys.retry")}
          </Button>
        </div>
      )}
      {res.data && c && (
        <>
          <Counts c={c} showSources={s.access !== "signin"} />
          {c.withheld > 0 && (
            <InfoBanner testId="results-withheld" tone="warning" live="status">
              {t("surveys.results.withheld", {
                count: c.withheld,
                min: res.data.min_anonymous,
              })}
            </InfoBanner>
          )}
          <Tabs
            testId="results-tabs"
            label={t("surveys.results.tabs")}
            value={tab}
            onChange={setTab}
            tabs={[
              {
                id: "summary",
                label: t("surveys.results.summary"),
                content: (
                  <div
                    data-testid="results-summary"
                    className="flex flex-col gap-3 pt-3"
                  >
                    {c.responses === 0 ? (
                      <EmptyState
                        testId="results-empty"
                        icon="stats"
                        title={t("surveys.results.empty")}
                        description={t(
                          c.withheld > 0
                            ? "surveys.results.emptyWithheld"
                            : "surveys.results.emptyHint",
                        )}
                      />
                    ) : (
                      res.data.questions.map((q, i) => (
                        <QuestionCard key={q.key} q={q} index={i + 1} />
                      ))
                    )}
                  </div>
                ),
              },
              {
                id: "responses",
                label: t("surveys.results.responses"),
                content: (
                  <Responses
                    classId={classId}
                    s={s}
                    filters={filters}
                    page={page}
                    onPage={setPage}
                    onOpen={setOpened}
                  />
                ),
              },
              {
                id: "respondents",
                label: t("surveys.results.respondents"),
                content: <Respondents classId={classId} s={s} />,
              },
            ]}
          />
        </>
      )}
      {opened && (
        <ResponseDialog
          classId={classId}
          s={s}
          id={opened}
          onClose={() => setOpened(null)}
        />
      )}
    </div>
  );
}

function Counts({ c, showSources }: { c: ResultCounts; showSources: boolean }) {
  const { t } = useI18n();
  const fmt = useFormat();
  return (
    <div
      data-testid="results-counts"
      className="grid grid-cols-2 gap-3 md:grid-cols-4"
    >
      <StatCard
        testId="results-count-responses"
        label={t("surveys.results.countResponses")}
        value={fmt.number(c.responses)}
        note={
          showSources
            ? t("surveys.results.sources", { class: c.class, public: c.public })
            : undefined
        }
      />
      {c.rate !== null && (
        <StatCard
          testId="results-count-rate"
          label={t("surveys.results.rate")}
          value={fmt.percent(c.rate, 0)}
          note={t("surveys.results.rateNote", {
            answered: c.respondents,
            targeted: c.targeted,
          })}
        />
      )}
      {c.withheld > 0 && (
        <StatCard
          testId="results-count-withheld"
          label={t("surveys.results.countWithheld")}
          value={fmt.number(c.withheld)}
          tone="warning"
        />
      )}
    </div>
  );
}

function Responses({
  classId,
  s,
  filters,
  page,
  onPage,
  onOpen,
}: {
  classId: string;
  s: Survey;
  filters: ResultFilters;
  page: number;
  onPage: (p: number) => void;
  onOpen: (id: string) => void;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const q = useQuery({
    ...responsesQuery(classId, s.id, filters, page),
    retry: false,
  });
  if (q.isPending)
    return (
      <Skeleton
        testId="results-responses-loading"
        className="mt-3 h-40 rounded-2xl"
      />
    );
  if (q.isError)
    return (
      <FormError
        testId="results-responses-error"
        message={t(errorMessageKey(q.error, ERRORS))}
      />
    );
  const total = q.data.counts.responses;
  const cols: TableColumn<SurveyResponse>[] = [
    {
      key: "when",
      header: t("surveys.results.col.when"),
      cell: (r) => (
        <span data-testid={`results-when-${r.id}`} className="tabular-nums">
          {fmt.dateTime(r.submitted_at, "short")}
        </span>
      ),
    },
    {
      key: "who",
      header: t("surveys.results.col.who"),
      cell: (r) =>
        r.member ? (
          <span data-testid={`results-who-${r.id}`} dir="auto">
            {r.member.name}
          </span>
        ) : (
          <span data-testid={`results-who-${r.id}`} className="text-fg-muted">
            {t("surveys.results.anonymous")}
          </span>
        ),
    },
    {
      key: "source",
      header: t("surveys.results.col.source"),
      cell: (r) => (
        <Badge
          testId={`results-source-${r.id}`}
          tone={r.source === "public" ? "accent" : "neutral"}
        >
          {t(
            r.source === "public"
              ? "surveys.export.source.public"
              : "surveys.export.source.class",
          )}
        </Badge>
      ),
    },
    {
      key: "open",
      header: t("surveys.results.col.view"),
      align: "end",
      cell: (r) => (
        <Button
          testId={`results-open-${r.id}`}
          size="sm"
          variant="secondary"
          onClick={() => onOpen(r.id)}
        >
          {t("surveys.results.view")}
        </Button>
      ),
    },
  ];
  return (
    <div data-testid="results-responses" className="pt-3">
      <Table
        testId="results-table"
        caption={t("surveys.results.responses")}
        columns={cols}
        rows={q.data.responses}
        rowKey={(r) => r.id}
        empty={
          <EmptyState
            testId="results-responses-empty"
            icon="inbox"
            title={t("surveys.results.empty")}
            description={t(
              q.data.counts.withheld > 0
                ? "surveys.results.emptyWithheld"
                : "surveys.results.emptyHint",
            )}
          />
        }
        footer={
          total > RESULTS_PAGE ? (
            <Pagination
              testId="results-pagination"
              page={page + 1}
              pageSize={RESULTS_PAGE}
              total={total}
              onPageChange={(p) => onPage(p - 1)}
            />
          ) : undefined
        }
      />
    </div>
  );
}

function Respondents({ classId, s }: { classId: string; s: Survey }) {
  const { t } = useI18n();
  const q = useQuery({ ...respondentsQuery(classId, s.id), retry: false });
  if (q.isPending)
    return (
      <Skeleton
        testId="results-respondents-loading"
        className="mt-3 h-40 rounded-2xl"
      />
    );
  if (q.isError)
    return (
      <FormError
        testId="results-respondents-error"
        message={t(errorMessageKey(q.error, ERRORS))}
      />
    );
  const cols: TableColumn<Respondent>[] = [
    {
      key: "name",
      header: t("surveys.results.col.student"),
      cell: (r) => (
        <span data-testid={`results-name-${r.member_id}`} dir="auto">
          {r.name}
        </span>
      ),
    },
    {
      key: "state",
      header: t("surveys.results.col.state"),
      cell: (r) => (
        <Badge
          testId={`results-state-${r.member_id}`}
          tone={r.submitted_count > 0 ? "success" : "neutral"}
        >
          {t(
            r.submitted_count > 0
              ? "surveys.results.answeredYes"
              : "surveys.results.answeredNo",
          )}
        </Badge>
      ),
    },
    {
      key: "count",
      header: t("surveys.results.col.count"),
      align: "end",
      cell: (r) => (
        <span
          data-testid={`results-count-${r.member_id}`}
          className="tabular-nums"
        >
          {r.submitted_count}
        </span>
      ),
    },
  ];
  return (
    <div data-testid="results-respondents" className="flex flex-col gap-2 pt-3">
      {s.anonymous && (
        <p
          data-testid="results-respondents-note"
          className="text-body-sm text-fg-muted"
        >
          {t("surveys.results.respondentsAnonymous")}
        </p>
      )}
      <Table
        testId="results-respondents-table"
        caption={t("surveys.results.respondents")}
        columns={cols}
        rows={q.data.respondents}
        rowKey={(r) => r.member_id}
        empty={
          <EmptyState
            testId="results-respondents-empty"
            icon="users"
            title={t("surveys.results.noRespondents")}
          />
        }
      />
    </div>
  );
}

/** A stored answer as text, the options and grid rows by their labels. */
export function answerText(
  v: unknown,
  q: FormQuestion,
  yes: string,
  no: string,
): string {
  const opt = new Map(q.options.map((o) => [o.value, o.label]));
  const row = new Map(q.rows.map((o) => [o.value, o.label]));
  const one = (x: unknown): string =>
    typeof x === "boolean"
      ? x
        ? yes
        : no
      : typeof x === "string"
        ? (opt.get(x) ?? x)
        : String(x);
  if (v === null || v === undefined || v === "") return "";
  if (Array.isArray(v))
    return v.map(one).join(q.type === "ranking" ? " > " : ", ");
  if (typeof v === "object") {
    const o = v as Record<string, unknown>;
    if ("values" in o) {
      const vals = (Array.isArray(o.values) ? o.values : []).map(one);
      if (typeof o.other === "string" && o.other !== "") vals.push(o.other);
      return vals.join(", ");
    }
    return Object.entries(o)
      .map(([k, x]) => `${row.get(k) ?? k}: ${one(x)}`)
      .join("\n");
  }
  return one(v);
}

function ResponseDialog({
  classId,
  s,
  id,
  onClose,
}: {
  classId: string;
  s: Survey;
  id: string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const q = useQuery({ ...responseQuery(classId, s.id, id), retry: false });
  const r = q.data;
  return (
    <Dialog
      testId="results-response"
      open
      onClose={onClose}
      size="xl"
      icon="fileText"
      title={t("surveys.results.responseTitle")}
      closeLabel={t("common.close")}
    >
      {q.isPending && (
        <Skeleton
          testId="results-response-loading"
          className="h-40 rounded-2xl"
        />
      )}
      {q.isError && (
        <FormError
          testId="results-response-error"
          message={t(errorMessageKey(q.error, ERRORS))}
        />
      )}
      {r && (
        <div
          data-testid="results-response-body"
          className="flex flex-col gap-3"
        >
          <p
            data-testid="results-response-meta"
            className="text-body-sm text-fg-muted"
          >
            <span data-testid="results-response-who" dir="auto">
              {r.member ? r.member.name : t("surveys.results.anonymous")}
            </span>{" "}
            ·{" "}
            <span data-testid="results-response-when" className="tabular-nums">
              {fmt.dateTime(r.submitted_at, "short")}
            </span>
          </p>
          <dl
            data-testid="results-response-answers"
            className="flex flex-col gap-2.5"
          >
            {questionsOf(s).map((qq) => {
              const text = answerText(
                r.answers[qq.key],
                qq,
                t("surveys.preview.yes"),
                t("surveys.preview.no"),
              );
              return (
                <div key={qq.key} data-testid={`results-response-q-${qq.key}`}>
                  <dt
                    data-testid={`results-response-l-${qq.key}`}
                    dir="auto"
                    className="break-words text-body-sm font-semibold text-fg"
                  >
                    {qq.label}
                  </dt>
                  <dd
                    data-testid={`results-response-a-${qq.key}`}
                    dir="auto"
                    className="whitespace-pre-line break-words text-body text-fg-secondary"
                  >
                    {text === "" ? (
                      <span
                        data-testid={`results-response-none-${qq.key}`}
                        className="text-fg-muted"
                      >
                        {t("surveys.results.noAnswer")}
                      </span>
                    ) : (
                      text
                    )}
                  </dd>
                </div>
              );
            })}
          </dl>
        </div>
      )}
    </Dialog>
  );
}
