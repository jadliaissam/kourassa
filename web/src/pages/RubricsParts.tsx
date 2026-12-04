// The rubric screens' parts (UX12-T06): the "Nouvelle grille" dialog (blank, a
// template, a course's rubric, a CSV) and a rubric's uses panel.
// Spec: docs/specs/rubrics.md ("Uses, import and templates").
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { FormError } from "../admin/period-ui";
import { useI18n } from "../i18n/i18n-context";
import { useFormat } from "../i18n/time-zone";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Dialog } from "../ui/Dialog";
import { Input } from "../ui/Input";
import { Select } from "../ui/Select";
import { SegmentedControl } from "../ui/SegmentedControl";
import { SkeletonText } from "../ui/Skeleton";
import { useToast } from "../ui/toast-context";
import { coursesListQuery, type Course } from "../workspace/courses-api";
import {
  courseRubricsQuery,
  createRubricFromTemplate,
  csvRowErrors,
  importRubricCsv,
  importRubricFromCourse,
  RUBRIC_CSV_MAX_BYTES,
  RUBRIC_LIMITS,
  rubricErrorKey,
  rubricTemplatesQuery,
  rubricUsesQuery,
  type Rubric,
  type RubricTemplateLanguage,
} from "../workspace/rubrics-api";

type Step = "choose" | "template" | "course" | "csv";

const CHOICES: { step: Exclude<Step, "choose">; key: "template" | "course" | "csv" }[] = [
  { step: "template", key: "template" },
  { step: "course", key: "course" },
  { step: "csv", key: "csv" },
];

/** The "Nouvelle grille" choices; a rubric made here opens in its editor. */
export function NewRubricDialog({
  orgId,
  open,
  onClose,
}: {
  orgId: string;
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const toast = useToast();
  const [step, setStep] = useState<Step>("choose");
  const [busy, setBusy] = useState(false);

  const close = () => {
    setStep("choose");
    onClose();
  };
  const opened = (r: Rubric) => {
    toast.push({ kind: "success", message: t("rubric.created") });
    close();
    void navigate({
      to: "/workspace/$orgId/rubrics/$rubricId",
      params: { orgId, rubricId: r.id },
    });
  };

  return (
    <Dialog
      testId="rubrics-new-dialog"
      open={open}
      onClose={close}
      busy={busy}
      title={t("rubric.new")}
      closeLabel={t("common.close")}
      description={t("rubric.newDialog.description")}
      icon="rubric"
      size="md"
      footer={
        step !== "choose" ? (
          <Button
            testId="rubrics-new-back"
            variant="ghost"
            disabled={busy}
            onClick={() => setStep("choose")}
          >
            {t("rubric.newDialog.back")}
          </Button>
        ) : undefined
      }
    >
      {step === "choose" && (
        <ul data-testid="rubrics-new-choices" className="flex flex-col gap-2">
          <li data-testid="rubrics-new-choice-blank-item">
            <button
              data-testid="rubrics-new-blank"
              type="button"
              onClick={() => {
                close();
                void navigate({
                  to: "/workspace/$orgId/rubrics/new",
                  params: { orgId },
                });
              }}
              className={CHOICE_CLASS}
            >
              <span data-testid="rubrics-new-blank-title" className="font-medium">{t("rubric.choice.blank")}</span>
              <span data-testid="rubrics-new-blank-hint" className="text-sm text-fg-muted">
                {t("rubric.choice.blank.hint")}
              </span>
            </button>
          </li>
          {CHOICES.map((c) => (
            <li key={c.step} data-testid={`rubrics-new-choice-${c.step}-item`}>
              <button
                data-testid={`rubrics-new-${c.step}`}
                type="button"
                onClick={() => setStep(c.step)}
                className={CHOICE_CLASS}
              >
                <span data-testid={`rubrics-new-${c.step}-title`} className="font-medium">{t(`rubric.choice.${c.key}`)}</span>
                <span data-testid={`rubrics-new-${c.step}-hint`} className="text-sm text-fg-muted">
                  {t(`rubric.choice.${c.key}.hint`)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {step === "template" && <TemplateStep onDone={opened} onBusy={setBusy} />}
      {step === "course" && <CourseStep onDone={opened} onBusy={setBusy} />}
      {step === "csv" && <CsvStep onDone={opened} onBusy={setBusy} />}
    </Dialog>
  );
}

const CHOICE_CLASS =
  "flex w-full flex-col items-start gap-0.5 rounded-xl border border-border bg-surface p-4 text-start transition-colors duration-150 hover:border-accent motion-reduce:transition-none";

interface StepProps {
  onDone: (r: Rubric) => void;
  onBusy: (busy: boolean) => void;
}

function TemplateStep({ onDone, onBusy }: StepProps) {
  const { t, locale } = useI18n();
  const fmt = useFormat();
  const qc = useQueryClient();
  const [language, setLanguage] = useState<RubricTemplateLanguage>(locale);
  const templates = useQuery(rubricTemplatesQuery(language));
  const create = useMutation({
    mutationFn: (key: "report" | "presentation" | "project") =>
      createRubricFromTemplate(qc, key, language),
    onMutate: () => onBusy(true),
    onSettled: () => onBusy(false),
    onSuccess: onDone,
  });
  return (
    <div data-testid="rubrics-template-step" className="flex flex-col gap-4">
      <SegmentedControl
        testId="rubrics-template-language"
        label={t("rubric.template.language")}
        value={language}
        onChange={(v) => setLanguage(v as RubricTemplateLanguage)}
        options={[
          { value: "fr", label: "Français", lang: "fr" },
          { value: "ar", label: "العربية", lang: "ar" },
        ]}
      />
      {templates.isPending ? (
        <SkeletonText testId="rubrics-template-loading" lines={3} />
      ) : templates.isError ? (
        <FormError
          testId="rubrics-template-error"
          message={t(rubricErrorKey(templates.error))}
        />
      ) : (
        <ul data-testid="rubrics-template-list" className="flex flex-col gap-2">
          {templates.data.map((tpl) => (
            <li
              key={tpl.key}
              data-testid={`rubrics-template-${tpl.key}`}
              className="flex items-center justify-between gap-3 rounded-xl border border-border p-3"
            >
              <div data-testid={`rubrics-template-${tpl.key}-text`} className="min-w-0">
                <p
                  data-testid={`rubrics-template-${tpl.key}-title`}
                  dir="auto"
                  className="font-medium"
                >
                  {tpl.title}
                </p>
                <p
                  data-testid={`rubrics-template-${tpl.key}-meta`}
                  dir="auto"
                  className="text-sm text-fg-muted"
                >
                  {tpl.description}
                  {" · "}
                  {fmt.number(tpl.criteria.length)} {t("rubric.col.criteria").toLowerCase()}
                  {" · "}
                  {t("rubric.points", { points: tpl.total_points })}
                </p>
              </div>
              <Button
                testId={`rubrics-template-${tpl.key}-use`}
                size="sm"
                disabled={create.isPending}
                loading={create.isPending && create.variables === tpl.key}
                onClick={() => create.mutate(tpl.key)}
              >
                {t("rubric.template.use")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {create.isError && (
        <FormError
          testId="rubrics-template-create-error"
          message={t(rubricErrorKey(create.error))}
        />
      )}
    </div>
  );
}

function CourseStep({ onDone, onBusy }: StepProps) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const own = useInfiniteQuery(coursesListQuery(false));
  const shared = useInfiniteQuery(coursesListQuery(true));
  const [courseId, setCourseId] = useState("");
  const offers = useQuery({
    ...courseRubricsQuery(courseId),
    enabled: courseId !== "",
  });
  const courses: Course[] = [
    ...(own.data?.pages.flatMap((p) => p.courses) ?? []),
    ...(shared.data?.pages.flatMap((p) => p.courses) ?? []),
  ];
  const importOne = useMutation({
    mutationFn: (questionId: string) =>
      importRubricFromCourse(qc, courseId, questionId),
    onMutate: () => onBusy(true),
    onSettled: () => onBusy(false),
    onSuccess: onDone,
  });
  if (own.isPending || shared.isPending)
    return <SkeletonText testId="rubrics-course-loading" lines={3} />;
  if (own.isError || shared.isError)
    return (
      <FormError
        testId="rubrics-course-error"
        message={t(rubricErrorKey(own.error ?? shared.error))}
      />
    );
  if (courses.length === 0)
    return (
      <p data-testid="rubrics-course-none" className="text-sm text-fg-muted">
        {t("rubric.course.none")}
      </p>
    );
  return (
    <div data-testid="rubrics-course-step" className="flex flex-col gap-4">
      <Select
        testId="rubrics-course-select"
        label={t("rubric.course.pick")}
        placeholder={t("rubric.course.placeholder")}
        value={courseId}
        onChange={(e) => setCourseId(e.target.value)}
        options={courses.map((c) => ({
          value: c.id,
          label: c.owner
            ? t("rubric.course.sharedBy", {
                title: c.title,
                owner: c.owner.display_name,
              })
            : c.title,
        }))}
      />
      {courseId !== "" &&
        (offers.isPending ? (
          <SkeletonText testId="rubrics-course-offers-loading" lines={2} />
        ) : offers.isError ? (
          <FormError
            testId="rubrics-course-offers-error"
            message={t(rubricErrorKey(offers.error))}
          />
        ) : offers.data.length === 0 ? (
          <p
            data-testid="rubrics-course-empty"
            className="text-sm text-fg-muted"
          >
            {t("rubric.course.empty")}
          </p>
        ) : (
          <ul
            data-testid="rubrics-course-offers"
            className="flex flex-col gap-2"
          >
            {offers.data.map((o) => (
              <li
                key={o.question_id}
                data-testid={`rubrics-course-offer-${o.question_id}`}
                className="flex items-center justify-between gap-3 rounded-xl border border-border p-3"
              >
                <div
                  data-testid={`rubrics-course-offer-${o.question_id}-text`}
                  className="min-w-0"
                >
                  <p
                    data-testid={`rubrics-course-offer-${o.question_id}-title`}
                    dir="auto"
                    className="font-medium"
                  >
                    {o.title}
                  </p>
                  <p
                    data-testid={`rubrics-course-offer-${o.question_id}-meta`}
                    className="text-sm text-fg-muted tabular-nums"
                  >
                    {t("rubric.points", { points: o.total_points })}
                  </p>
                </div>
                <Button
                  testId={`rubrics-course-offer-${o.question_id}-import`}
                  size="sm"
                  disabled={importOne.isPending}
                  loading={
                    importOne.isPending && importOne.variables === o.question_id
                  }
                  onClick={() => importOne.mutate(o.question_id)}
                >
                  {t("rubric.import")}
                </Button>
              </li>
            ))}
          </ul>
        ))}
      {importOne.isError && (
        <FormError
          testId="rubrics-course-import-error"
          message={t(rubricErrorKey(importOne.error))}
        />
      )}
    </div>
  );
}

function CsvStep({ onDone, onBusy }: StepProps) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const [title, setTitle] = useState("");
  const [csv, setCsv] = useState<string | null>(null);
  const [fileError, setFileError] = useState<string | undefined>();
  const imp = useMutation({
    mutationFn: () => importRubricCsv(qc, title.trim(), csv ?? ""),
    onMutate: () => onBusy(true),
    onSettled: () => onBusy(false),
    onSuccess: onDone,
  });
  const rows = csvRowErrors(imp.error);
  const onFile = async (file: File | undefined) => {
    imp.reset();
    setFileError(undefined);
    setCsv(null);
    if (!file) return;
    if (file.size > RUBRIC_CSV_MAX_BYTES) {
      setFileError(t("rubric.csv.tooLarge"));
      return;
    }
    setCsv(await file.text());
    // The file's name (without its extension) proposes the title.
    setTitle((cur) => cur || file.name.replace(/\.[^.]*$/, "").slice(0, RUBRIC_LIMITS.title));
  };
  return (
    <form
      data-testid="rubrics-csv-step"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        if (csv !== null && title.trim() && !imp.isPending) imp.mutate();
      }}
      className="flex flex-col gap-4"
    >
      <div data-testid="rubrics-csv-file-field" className="flex flex-col gap-1.5">
        <label data-testid="rubrics-csv-file-label" htmlFor="rubrics-csv-file" className="text-sm font-medium">
          {t("rubric.csv.file")}
        </label>
        <input
          data-testid="rubrics-csv-file"
          id="rubrics-csv-file"
          type="file"
          accept=".csv,text/csv,text/plain"
          onChange={(e) => void onFile(e.target.files?.[0])}
          className="text-sm"
        />
        <p
          data-testid="rubrics-csv-hint"
          className="text-sm text-fg-muted"
        >
          {t("rubric.csv.hint")}
        </p>
        {fileError && (
          <FormError testId="rubrics-csv-file-error" message={fileError} />
        )}
      </div>
      <Input
        testId="rubrics-csv-title"
        label={t("rubric.field.title")}
        dir="auto"
        maxLength={RUBRIC_LIMITS.title}
        value={title}
        onChange={(e) => setTitle(e.target.value)}
      />
      {imp.isError && !rows && (
        <FormError
          testId="rubrics-csv-error"
          message={t(rubricErrorKey(imp.error))}
        />
      )}
      {rows && (
        <div
          data-testid="rubrics-csv-errors"
          role="alert"
          className="flex flex-col gap-2 rounded-lg bg-danger-subtle p-3 text-sm text-danger-fg"
        >
          <p data-testid="rubrics-csv-errors-title" className="font-medium">
            {t("rubric.csv.errors")}
          </p>
          <ul data-testid="rubrics-csv-error-list" className="flex flex-col gap-1">
            {rows.map((r, i) => (
              <li key={`${r.line}-${i}`} data-testid={`rubrics-csv-error-${i}`}>
                <span data-testid={`rubrics-csv-error-${i}-line`} className="font-medium tabular-nums">
                  {t("rubric.csv.line", { line: r.line })}
                </span>
                {" : "}
                {r.message}
              </li>
            ))}
          </ul>
        </div>
      )}
      <div data-testid="rubrics-csv-actions" className="flex justify-end">
        <Button
          testId="rubrics-csv-submit"
          type="submit"
          disabled={csv === null || !title.trim()}
          loading={imp.isPending}
        >
          {t("rubric.import")}
        </Button>
      </div>
    </form>
  );
}

/** A rubric's uses (UX12-T05s): each assignment or question holding a copy, its source, graded, archived, retired. */
export function RubricUsesPanel({ rubricId }: { rubricId: string }) {
  const { t } = useI18n();
  const fmt = useFormat();
  const q = useQuery(rubricUsesQuery(rubricId));
  const uses = q.data?.uses ?? [];
  return (
    <section
      data-testid="rubric-uses"
      className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <h2 data-testid="rubric-uses-title" className="text-base font-semibold">
        {t("rubric.uses.title")}
      </h2>
      {q.isPending ? (
        <SkeletonText testId="rubric-uses-loading" lines={2} />
      ) : q.isError ? (
        <FormError
          testId="rubric-uses-error"
          message={t(rubricErrorKey(q.error))}
        />
      ) : uses.length === 0 ? (
        <p data-testid="rubric-uses-empty" className="text-sm text-fg-muted">
          {t("rubric.uses.empty")}
        </p>
      ) : (
        <>
          <ul data-testid="rubric-uses-list" className="flex flex-col gap-2">
            {uses.map((u) => {
              const id = `rubric-use-${u.kind}-${u.id}`;
              return (
                <li
                  key={`${u.kind}-${u.id}`}
                  data-testid={id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border p-3"
                >
                  <div data-testid={`${id}-text`} className="min-w-0">
                    <p
                      data-testid={`${id}-title`}
                      dir="auto"
                      className="font-medium"
                    >
                      {u.title}
                    </p>
                    <p
                      data-testid={`${id}-meta`}
                      dir="auto"
                      className="text-sm text-fg-muted"
                    >
                      {t(`rubric.uses.kind.${u.kind}`)} {" · "} {u.context_title}
                      {" · "}
                      {t("rubric.uses.attached", {
                        date: fmt.dateTime(u.attached_at),
                      })}
                    </p>
                  </div>
                  <div
                    data-testid={`${id}-badges`}
                    className="flex flex-wrap gap-1.5"
                  >
                    <Badge
                      testId={`${id}-source`}
                      tone={u.source === "same" ? "success" : "warning"}
                    >
                      {t(`rubric.uses.source.${u.source}`)}
                    </Badge>
                    {u.graded && (
                      <Badge testId={`${id}-graded`} tone="accent">
                        {t("rubric.uses.graded")}
                      </Badge>
                    )}
                    {u.archived && (
                      <Badge testId={`${id}-archived`} tone="neutral">
                        {t("rubric.uses.archived")}
                      </Badge>
                    )}
                    {u.retired && (
                      <Badge testId={`${id}-retired`} tone="neutral">
                        {t("rubric.uses.retired")}
                      </Badge>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
          <p data-testid="rubric-uses-note" className="text-sm text-fg-muted">
            {t("rubric.uses.note")}
          </p>
        </>
      )}
    </section>
  );
}
