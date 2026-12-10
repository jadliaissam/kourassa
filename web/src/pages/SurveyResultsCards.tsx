// One question's summary (SV-T07; docs/specs/surveys.md §2 "Results"): bars for
// the choices, one block per row for a grid, the numbers' figures, the ranking
// and the latest texts. The bars are the kit's ProgressBar in the one accent
// hue (the length carries the value; the figures are written beside it), so
// they follow the light and dark themes and mirror in RTL.
import { useI18n } from "../i18n/i18n-context";
import { useFormat } from "../i18n/time-zone";
import { ProgressBar } from "../ui/ProgressBar";
import type { MessageKey } from "../i18n/messages";
import type {
  OptionCount,
  QuestionResult,
} from "../workspace/surveys-results-api";

const TYPE_KEY: Record<string, MessageKey> = {
  short_text: "surveys.type.short_text",
  long_text: "surveys.type.long_text",
  number: "surveys.type.number",
  email: "surveys.type.email",
  url: "surveys.type.url",
  phone: "surveys.type.phone",
  date: "surveys.type.date",
  time: "surveys.type.time",
  datetime: "surveys.type.datetime",
  single_choice: "surveys.type.single_choice",
  multiple_choice: "surveys.type.multiple_choice",
  yes_no: "surveys.type.yes_no",
  rating: "surveys.type.rating",
  likert: "surveys.type.likert",
  ranking: "surveys.type.ranking",
  slider: "surveys.type.slider",
};

/** The bars of a list of options: label, bar and "count (percent)". */
function Bars({
  testId,
  label,
  options,
  yesNo,
}: {
  testId: string;
  label: string;
  options: OptionCount[];
  yesNo?: boolean;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  return (
    <ul data-testid={testId} aria-label={label} className="flex flex-col gap-2">
      {options.map((o, i) => {
        const text =
          yesNo && (o.value === "yes" || o.value === "no")
            ? t(
                o.value === "yes"
                  ? "surveys.preview.yes"
                  : "surveys.preview.no",
              )
            : o.label;
        const figure = `${fmt.number(o.count)} (${fmt.number(o.percent, { maximumFractionDigits: 1 })} %)`;
        return (
          <li
            key={`${o.value}-${i}`}
            data-testid={`${testId}-${i}`}
            className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1"
          >
            <span
              data-testid={`${testId}-${i}-label`}
              dir="auto"
              className="min-w-0 break-words text-body-sm text-fg"
            >
              {text}
            </span>
            <span
              data-testid={`${testId}-${i}-value`}
              className="text-body-sm tabular-nums text-fg-secondary"
            >
              {figure}
            </span>
            <ProgressBar
              testId={`${testId}-${i}-bar`}
              label={text}
              valueText={figure}
              value={o.percent}
              className="col-span-2"
            />
          </li>
        );
      })}
    </ul>
  );
}

function Figure({
  testId,
  label,
  value,
}: {
  testId: string;
  label: string;
  value: string;
}) {
  return (
    <div
      data-testid={testId}
      className="rounded-xl bg-surface-subtle px-3 py-2"
    >
      <dt
        data-testid={`${testId}-label`}
        className="text-caption text-fg-muted"
      >
        {label}
      </dt>
      <dd
        data-testid={`${testId}-value`}
        dir="auto"
        className="text-body font-semibold tabular-nums text-fg"
      >
        {value}
      </dd>
    </div>
  );
}

export function QuestionCard({
  q,
  index,
}: {
  q: QuestionResult;
  index: number;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const id = `results-q-${q.key}`;
  const dec = (n: number) => fmt.number(n, { maximumFractionDigits: 2 });
  return (
    <section
      data-testid={id}
      aria-labelledby={`${id}-title`}
      className="flex min-w-0 flex-col gap-3 rounded-2xl border border-border p-3.5"
    >
      <header data-testid={`${id}-head`} className="flex flex-col gap-0.5">
        <h3
          id={`${id}-title`}
          data-testid={`${id}-title`}
          dir="auto"
          className="break-words text-heading text-fg"
        >
          {index}. {q.label}
        </h3>
        <p data-testid={`${id}-meta`} className="text-caption text-fg-muted">
          {TYPE_KEY[q.type] ? `${t(TYPE_KEY[q.type]!)} · ` : ""}
          {t("surveys.results.answered", { count: q.answered })}
        </p>
      </header>
      {q.answered === 0 && (
        <p data-testid={`${id}-none`} className="text-body-sm text-fg-muted">
          {t("surveys.results.noAnswer")}
        </p>
      )}
      {q.numbers && q.answered > 0 && (
        <dl
          data-testid={`${id}-numbers`}
          className="grid grid-cols-2 gap-2 sm:grid-cols-4"
        >
          <Figure
            testId={`${id}-mean`}
            label={t("surveys.results.mean")}
            value={dec(q.numbers.mean)}
          />
          <Figure
            testId={`${id}-median`}
            label={t("surveys.results.median")}
            value={dec(q.numbers.median)}
          />
          <Figure
            testId={`${id}-min`}
            label={t("surveys.results.min")}
            value={q.numbers.min}
          />
          <Figure
            testId={`${id}-max`}
            label={t("surveys.results.max")}
            value={q.numbers.max}
          />
        </dl>
      )}
      {q.range && q.answered > 0 && (
        <dl data-testid={`${id}-range`} className="grid grid-cols-2 gap-2">
          <Figure
            testId={`${id}-earliest`}
            label={t("surveys.results.earliest")}
            value={q.range.min}
          />
          <Figure
            testId={`${id}-latest`}
            label={t("surveys.results.latest")}
            value={q.range.max}
          />
        </dl>
      )}
      {q.options && q.options.length > 0 && q.answered > 0 && (
        <Bars
          testId={`${id}-bars`}
          label={q.label}
          options={q.options}
          yesNo={q.type === "yes_no"}
        />
      )}
      {q.other !== undefined && q.other > 0 && (
        <p
          data-testid={`${id}-other`}
          className="text-body-sm text-fg-secondary"
        >
          {t("surveys.results.other", { count: q.other })}
        </p>
      )}
      {q.rows?.map((r, i) =>
        r.answered > 0 ? (
          <div
            key={`${r.value}-${i}`}
            data-testid={`${id}-row-${i}`}
            className="flex flex-col gap-1.5"
          >
            <p
              data-testid={`${id}-row-${i}-label`}
              dir="auto"
              className="break-words text-body-sm font-semibold text-fg"
            >
              {r.label}{" "}
              <span
                data-testid={`${id}-row-${i}-answered`}
                className="font-normal text-fg-muted"
              >
                ({t("surveys.results.answered", { count: r.answered })})
              </span>
            </p>
            <Bars
              testId={`${id}-row-${i}-bars`}
              label={r.label}
              options={r.options}
            />
          </div>
        ) : (
          <p
            key={`${r.value}-${i}`}
            data-testid={`${id}-row-${i}`}
            dir="auto"
            className="text-body-sm text-fg-muted"
          >
            {r.label}: {t("surveys.results.noAnswer")}
          </p>
        ),
      )}
      {q.ranking && q.ranking.length > 0 && q.answered > 0 && (
        <ol
          data-testid={`${id}-ranking`}
          aria-label={t("surveys.results.rankingLabel")}
          className="flex flex-col divide-y divide-divider"
        >
          {q.ranking.map((r, i) => (
            <li
              key={`${r.value}-${i}`}
              data-testid={`${id}-ranking-${i}`}
              className="flex flex-wrap items-baseline justify-between gap-x-3 py-1.5"
            >
              <span
                data-testid={`${id}-ranking-${i}-label`}
                dir="auto"
                className="min-w-0 break-words text-body-sm text-fg"
              >
                {i + 1}. {r.label}
              </span>
              <span
                data-testid={`${id}-ranking-${i}-value`}
                className="text-body-sm tabular-nums text-fg-secondary"
              >
                {t("surveys.results.meanPosition", { n: dec(r.mean_position) })}{" "}
                · {t("surveys.results.first", { count: r.first })}
              </span>
            </li>
          ))}
        </ol>
      )}
      {q.texts && q.texts.length > 0 && (
        <div data-testid={`${id}-texts`} className="flex flex-col gap-1.5">
          <p
            data-testid={`${id}-texts-title`}
            className="text-caption text-fg-muted"
          >
            {t("surveys.results.latestTexts")}
          </p>
          <ul
            data-testid={`${id}-texts-list`}
            className="flex max-h-72 flex-col gap-1.5 overflow-auto"
          >
            {q.texts.map((x, i) => (
              <li
                key={i}
                data-testid={`${id}-text-${i}`}
                dir="auto"
                className="whitespace-pre-line break-words rounded-lg bg-surface-subtle px-3 py-1.5 text-body-sm text-fg"
              >
                {x}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
