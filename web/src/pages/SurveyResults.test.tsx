import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, vi } from "vitest";
import type { Account } from "../auth/session";
import { PROFESSOR, apiError, fakeApi, json } from "../test/fakeApi";
import { renderApp } from "../test/renderApp";
import {
  expectEveryElementHasTestId,
  expectNoDuplicateTestIds,
} from "../test/testids";
import { stubDesktopViewport } from "../test/viewport";
import type {
  FormQuestion,
  QuestionType,
  Survey,
} from "../workspace/surveys-api";
import type { SurveyResults } from "../workspace/surveys-results-api";
import { answerText } from "./survey-form";

// The results screens (SV-T07): the summaries, the filters, the anonymity
// notice, the responses, one response, the respondents and the way to the export.

const PROF: Account = { ...PROFESSOR, active_org_id: "org-a" };
const cls = {
  id: "k",
  title: "GI2",
  course_id: "c1",
  semester_id: "s1",
  course_title: "BD",
  semester_label: "S1",
  join_code: "ABCD2345",
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: "manual",
  archived_at: null,
  purge_at: null,
  created_at: "",
  updated_at: "",
};
const q = (
  key: string,
  type: QuestionType,
  label: string,
  over: Partial<FormQuestion> = {},
): FormQuestion => ({
  id: key,
  key,
  type,
  label,
  help: "",
  placeholder: "",
  required: false,
  default_value: null,
  institutional_id: false,
  settings: {},
  options: [],
  rows: [],
  logic: null,
  ...over,
});
const survey = (patch: Partial<Survey> = {}): Survey => ({
  id: "s1",
  class_id: "k",
  title: "Évaluation",
  description: "",
  thanks_message: "",
  status: "open",
  state: "open",
  opens_at: null,
  closes_at: null,
  timezone: "Africa/Casablanca",
  anonymous: false,
  max_responses: 1,
  allow_edit: false,
  allow_draft: true,
  group_ids: [],
  reminder_hours: null,
  access: "both",
  public_link: null,
  public_allowed: true,
  locked: true,
  template: null,
  counts: { class: 3, public: 2, drafts: 0, questions: 2 },
  form: {
    pages: [
      {
        id: "p",
        title: "",
        description: "",
        logic: null,
        questions: [
          q("sat", "single_choice", "Satisfait ?", {
            options: [
              { id: "a", value: "yes", label: "Oui" },
              { id: "b", value: "no", label: "Non" },
            ],
          }),
          q("why", "long_text", "Pourquoi ?"),
        ],
      },
    ],
  },
  opened_at: null,
  closed_at: null,
  created_at: "",
  updated_at: "",
  ...patch,
});
const results = (
  over: Partial<SurveyResults["counts"]> = {},
): SurveyResults => ({
  survey_id: "s1",
  anonymous: false,
  access: "both",
  state: "open",
  timezone: "Africa/Casablanca",
  filters: {},
  min_anonymous: 5,
  counts: {
    responses: 4,
    class: 3,
    public: 1,
    anonymous: 1,
    withheld: 0,
    targeted: 10,
    respondents: 3,
    rate: 0.3,
    ...over,
  },
  questions: [
    {
      key: "sat",
      type: "single_choice",
      label: "Satisfait ?",
      answered: 4,
      options: [
        { value: "yes", label: "Oui", count: 3, percent: 75 },
        { value: "no", label: "Non", count: 1, percent: 25 },
      ],
    },
    {
      key: "why",
      type: "long_text",
      label: "Pourquoi ?",
      answered: 2,
      texts: ["Clair", "Trop long"],
    },
  ],
});

function backend(
  over: Partial<SurveyResults["counts"]> = {},
  opts: { error?: string } = {},
) {
  const searches: string[] = [];
  const api = fakeApi({
    account: PROF,
    routes: {
      "GET /app/me/orgs": () =>
        json(200, {
          orgs: [
            {
              id: "org-a",
              name: "UH2",
              slug: "uh2",
              timezone: "Africa/Casablanca",
            },
          ],
        }),
      "GET /app/classes/k": () => json(200, { class: cls }),
      "GET /app/classes/k/groups": () =>
        json(200, {
          groups: [{ id: "g1", kind: "td", name: "TD1", members: 4 }],
        }),
      "GET /app/classes/k/surveys": () =>
        json(200, {
          surveys: [{ ...survey(), form: undefined }],
          public_allowed: true,
        }),
      "GET /app/classes/k/surveys/s1": () => json(200, { survey: survey() }),
      "GET /app/classes/k/surveys/s1/results": (_i, url) => {
        searches.push(url.search);
        return opts.error
          ? apiError(400, opts.error)
          : json(200, { results: results(over) });
      },
      "GET /app/classes/k/surveys/s1/responses": () =>
        json(200, {
          responses: [
            {
              id: "r1",
              source: "class",
              member: { id: "m1", name: "Amine" },
              submitted_at: "2026-12-02T10:00:00Z",
              updated_at: "",
              answers: { sat: "yes", why: "Clair" },
            },
            {
              id: "r2",
              source: "public",
              member: null,
              submitted_at: "2026-12-03T10:00:00Z",
              updated_at: "",
              answers: { sat: "no" },
            },
          ],
          counts: results(over).counts,
          min_anonymous: 5,
          limit: 25,
          offset: 0,
        }),
      "GET /app/classes/k/surveys/s1/responses/r1": () =>
        json(200, {
          response: {
            id: "r1",
            source: "class",
            member: { id: "m1", name: "Amine" },
            submitted_at: "2026-12-02T10:00:00Z",
            updated_at: "",
            answers: { sat: "yes", why: "Clair" },
          },
        }),
      "POST /app/classes/k/surveys/s1/export/preview": () =>
        apiError(409, "too_many_responses"),
      "GET /app/classes/k/surveys/s1/respondents": () =>
        json(200, {
          respondents: [
            {
              member_id: "m1",
              name: "Amine",
              status: "active",
              submitted_count: 1,
            },
            {
              member_id: "m2",
              name: "Sara",
              status: "active",
              submitted_count: 0,
            },
          ],
          answered: 1,
        }),
    },
  });
  return { api, searches };
}

async function openResults() {
  const r = renderApp("/workspace/org-a/classes/k?tab=surveys");
  fireEvent.click(await screen.findByTestId("surveys-s-s1-open"));
  fireEvent.click(await screen.findByTestId("survey-results"));
  await screen.findByTestId("results-counts");
  return r;
}

describe("the results screens", () => {
  stubDesktopViewport();
  afterEach(() => vi.unstubAllGlobals());

  test("shows the counts, the rate and a bar per option", async () => {
    backend();
    const { container } = await openResults();
    expect(
      screen.getByTestId("results-count-responses-value"),
    ).toHaveTextContent("4");
    expect(screen.getByTestId("results-count-rate-value")).toHaveTextContent(
      "30",
    );
    expect(screen.queryByTestId("results-withheld")).toBeNull();
    expect(screen.getByTestId("results-q-sat-bars-0-label")).toHaveTextContent(
      "Oui",
    );
    expect(screen.getByTestId("results-q-sat-bars-0-bar")).toHaveAttribute(
      "aria-valuenow",
      "75",
    );
    expect(screen.getByTestId("results-q-why-text-1")).toHaveTextContent(
      "Trop long",
    );
    expectEveryElementHasTestId(container);
    expectNoDuplicateTestIds(container);
  });

  test("tells how many anonymous responses are withheld", async () => {
    backend({ withheld: 3, responses: 0, rate: null });
    await openResults();
    expect(screen.getByTestId("results-withheld")).toHaveTextContent("3");
    expect(screen.getByTestId("results-withheld")).toHaveTextContent("5");
    expect(
      screen.getByTestId("results-count-withheld-value"),
    ).toHaveTextContent("3");
    expect(screen.getByTestId("results-empty-description")).toBeInTheDocument();
    expect(screen.queryByTestId("results-count-rate")).toBeNull();
  });

  test("sends the filters to the server", async () => {
    const b = backend();
    await openResults();
    fireEvent.change(screen.getByTestId("results-filters-source"), {
      target: { value: "public" },
    });
    await waitFor(() => expect(b.searches.at(-1)).toBe("?source=public"));
    fireEvent.change(screen.getByTestId("results-filters-group"), {
      target: { value: "g1" },
    });
    fireEvent.change(screen.getByTestId("results-filters-from"), {
      target: { value: "2026-12-01" },
    });
    await waitFor(() =>
      expect(b.searches.at(-1)).toBe("?source=public&group=g1&from=2026-12-01"),
    );
    fireEvent.click(screen.getByTestId("results-filters-clear"));
    await waitFor(() => expect(b.searches.at(-1)).toBe(""));
  });

  test("lists the responses and opens one", async () => {
    backend();
    await openResults();
    fireEvent.click(screen.getByTestId("results-tabs-tab-responses"));
    expect(await screen.findByTestId("results-who-r1")).toHaveTextContent(
      "Amine",
    );
    expect(screen.getByTestId("results-who-r2")).toHaveTextContent("Anonyme");
    fireEvent.click(screen.getByTestId("results-open-r1"));
    expect(
      await screen.findByTestId("results-response-a-sat"),
    ).toHaveTextContent("Oui");
    expect(screen.getByTestId("results-response-a-why")).toHaveTextContent(
      "Clair",
    );
  });

  test("a sondage shows its one response, with no who or source column", async () => {
    const one = {
      id: "r9",
      source: "public",
      member: null,
      submitted_at: "2026-12-03T10:00:00Z",
      updated_at: "",
      answers: { sat: "yes" },
    };
    const g = { ...survey(), id: "g1", class_id: null, access: "public" as const };
    const counts = { ...results().counts, responses: 1, class: 0, public: 1, anonymous: 1, withheld: 0, targeted: 0, respondents: 0, rate: null };
    fakeApi({
      account: PROF,
      routes: {
        "GET /app/me/orgs": () =>
          json(200, { orgs: [{ id: "org-a", name: "UH2", slug: "uh2", timezone: "Africa/Casablanca" }] }),
        "GET /app/global-surveys/g1": () => json(200, { survey: g }),
        "GET /app/global-surveys/g1/results": () =>
          json(200, { results: { ...results(), min_anonymous: 1, counts } }),
        "GET /app/global-surveys/g1/responses": () =>
          json(200, { responses: [one], counts, min_anonymous: 1, limit: 25, offset: 0 }),
      },
    });
    renderApp("/workspace/org-a/surveys/g1");
    fireEvent.click(await screen.findByTestId("survey-results"));
    await screen.findByTestId("results-counts");
    expect(screen.queryByTestId("results-withheld")).toBeNull();
    fireEvent.click(screen.getByTestId("results-tabs-tab-responses"));
    expect(await screen.findByTestId("results-open-r9")).toBeInTheDocument();
    expect(screen.queryByTestId("results-who-r9")).toBeNull();
    expect(screen.queryByTestId("results-source-r9")).toBeNull();
  });

  test("lists the respondents", async () => {
    backend();
    await openResults();
    fireEvent.click(screen.getByTestId("results-tabs-tab-respondents"));
    expect(await screen.findByTestId("results-count-m1")).toHaveTextContent(
      "1",
    );
    expect(screen.getByTestId("results-count-m2")).toHaveTextContent("0");
  });

  test("goes to the export tab and back to the results tab", async () => {
    backend();
    await openResults();
    expect(screen.getByTestId("survey-results")).toHaveAttribute(
      "aria-current",
      "page",
    );
    fireEvent.click(screen.getByTestId("results-export"));
    expect(
      await screen.findByTestId("export-catalog-error"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("survey-export")).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.queryByTestId("export-back")).toBeNull();
    fireEvent.click(screen.getByTestId("survey-results"));
    expect(await screen.findByTestId("results-counts")).toBeInTheDocument();
  });

  test("shows the server error for a bad filter", async () => {
    backend({}, { error: "invalid_filter" });
    renderApp("/workspace/org-a/classes/k?tab=surveys");
    fireEvent.click(await screen.findByTestId("surveys-s-s1-open"));
    fireEvent.click(await screen.findByTestId("survey-results"));
    expect(await screen.findByTestId("results-error")).toBeInTheDocument();
  });
});

describe("answerText", () => {
  const choice = q("c", "multiple_choice", "C", {
    options: [{ id: "1", value: "a", label: "Alpha" }],
  });
  test('maps values to labels, with an "other" text', () => {
    expect(
      answerText({ values: ["a"], other: "zeta" }, choice, "Oui", "Non"),
    ).toBe("Alpha, zeta");
    expect(answerText(true, choice, "Oui", "Non")).toBe("Oui");
    expect(answerText(null, choice, "Oui", "Non")).toBe("");
  });
});
