// A survey's results, the professor's side (SV-T07; server: SV-T02s,
// docs/specs/surveys.md §2 "Results" and §5 "Anonymity of the results"): the
// summaries, the responses, one response, the respondents and the filters the
// export studio shares.
import { queryOptions } from "@tanstack/react-query";
import { api } from "../api/client";
import { scopeKey, surveysBase, type SurveyScope } from "./surveys-api";

/** The results' filters; an empty string is no filter. */
export interface ResultFilters {
  source: "" | "class" | "public";
  group: string;
  from: string;
  to: string;
}

export const NO_FILTERS: ResultFilters = {
  source: "",
  group: "",
  from: "",
  to: "",
};

export const filtersActive = (f: ResultFilters) =>
  f.source !== "" || f.group !== "" || f.from !== "" || f.to !== "";

/** The query string of the filters ("" when none). */
export function filterQuery(
  f: ResultFilters,
  extra: Record<string, string> = {},
): string {
  const p = new URLSearchParams();
  if (f.source) p.set("source", f.source);
  if (f.group) p.set("group", f.group);
  if (f.from) p.set("from", f.from);
  if (f.to) p.set("to", f.to);
  for (const [k, v] of Object.entries(extra)) p.set(k, v);
  const s = p.toString();
  return s === "" ? "" : `?${s}`;
}

export interface OptionCount {
  value: string;
  label: string;
  count: number;
  percent: number;
}

export interface RowResult {
  value: string;
  label: string;
  answered: number;
  options: OptionCount[];
}

export interface NumberStats {
  count: number;
  mean: number;
  median: number;
  min: string;
  max: string;
}

export interface RankItem {
  value: string;
  label: string;
  mean_position: number;
  first: number;
}

export interface QuestionResult {
  key: string;
  type: string;
  label: string;
  answered: number;
  options?: OptionCount[];
  other?: number;
  rows?: RowResult[];
  numbers?: NumberStats;
  range?: { min: string; max: string };
  ranking?: RankItem[];
  texts?: string[];
}

export interface ResultCounts {
  responses: number;
  class: number;
  public: number;
  anonymous: number;
  withheld: number;
  targeted: number;
  respondents: number;
  rate: number | null;
}

export interface SurveyResults {
  survey_id: string;
  anonymous: boolean;
  access: string;
  state: string;
  timezone: string;
  filters: unknown;
  min_anonymous: number;
  counts: ResultCounts;
  questions: QuestionResult[];
}

export interface SurveyResponse {
  id: string;
  source: "class" | "public";
  member: { id: string; name: string } | null;
  submitted_at: string;
  updated_at: string;
  answers: Record<string, unknown>;
}

export interface ResponsePage {
  responses: SurveyResponse[];
  counts: ResultCounts;
  min_anonymous: number;
  limit: number;
  offset: number;
}

export interface Respondent {
  member_id: string;
  name: string;
  status: string;
  submitted_count: number;
}

export const RESULTS_PAGE = 25;

const base = (scope: SurveyScope, id: string) =>
  `${surveysBase(scope)}/${encodeURIComponent(id)}`;
const key = (scope: SurveyScope, id: string, ...rest: unknown[]) =>
  [...scopeKey(scope), id, "results", ...rest] as const;

export const resultsQuery = (scope: SurveyScope, id: string, f: ResultFilters) =>
  queryOptions({
    queryKey: key(scope, id, "summary", f),
    queryFn: async ({ signal }) =>
      (
        await api.get<{ results: SurveyResults }>(
          `${base(scope, id)}/results${filterQuery(f)}`,
          { signal },
        )
      ).results,
  });

export const responsesQuery = (
  scope: SurveyScope,
  id: string,
  f: ResultFilters,
  page: number,
) =>
  queryOptions({
    queryKey: key(scope, id, "responses", f, page),
    queryFn: ({ signal }) =>
      api.get<ResponsePage>(
        `${base(scope, id)}/responses${filterQuery(f, { limit: String(RESULTS_PAGE), offset: String(page * RESULTS_PAGE) })}`,
        { signal },
      ),
  });

export const responseQuery = (scope: SurveyScope, id: string, rid: string) =>
  queryOptions({
    queryKey: key(scope, id, "one", rid),
    queryFn: async ({ signal }) =>
      (
        await api.get<{ response: SurveyResponse }>(
          `${base(scope, id)}/responses/${encodeURIComponent(rid)}`,
          { signal },
        )
      ).response,
  });

export const respondentsQuery = (scope: SurveyScope, id: string) =>
  queryOptions({
    queryKey: key(scope, id, "respondents"),
    queryFn: ({ signal }) =>
      api.get<{ respondents: Respondent[]; answered: number }>(
        `${base(scope, id)}/respondents`,
        { signal },
      ),
  });
