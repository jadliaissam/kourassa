// The results' filters (SV-T07; docs/specs/surveys.md §2): the source, a
// group, and a range of days. The results screen and the export studio share
// them, so a narrowed set reads and exports the same.
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "../i18n/i18n-context";
import { Button } from "../ui/Button";
import { Input } from "../ui/Input";
import { Select } from "../ui/Select";
import { groupsQuery } from "../workspace/class-members-api";
import type { SurveyScope } from "../workspace/surveys-api";
import {
  NO_FILTERS,
  filtersActive,
  type ResultFilters,
} from "../workspace/surveys-results-api";

interface Props {
  testId: string;
  scope: SurveyScope;
  /** The survey's access: the source choice only matters with a public link. */
  access: string;
  value: ResultFilters;
  onChange: (f: ResultFilters) => void;
}

export function SurveyFilters({
  testId,
  scope,
  access,
  value,
  onChange,
}: Props) {
  const { t } = useI18n();
  // Class-only filters: a global survey has no groups and no class source.
  const global = scope.kind === "global";
  const groups = useQuery({
    ...groupsQuery(scope.kind === "class" ? scope.classId : ""),
    enabled: !global,
  });
  const list = global ? [] : (groups.data ?? []);
  const bad = value.from !== "" && value.to !== "" && value.to < value.from;
  return (
    <div
      data-testid={testId}
      role="group"
      aria-label={t("surveys.filters.title")}
      className="flex flex-wrap items-end gap-3"
    >
      {!global && access !== "signin" && (
        <Select
          testId={`${testId}-source`}
          label={t("surveys.export.source.label")}
          value={value.source}
          onChange={(e) =>
            onChange({
              ...value,
              source: e.target.value as ResultFilters["source"],
            })
          }
          options={[
            { value: "", label: t("surveys.export.source.all") },
            { value: "class", label: t("surveys.export.source.class") },
            { value: "public", label: t("surveys.export.source.public") },
          ]}
        />
      )}
      {list.length > 0 && (
        <Select
          testId={`${testId}-group`}
          label={t("surveys.filters.group")}
          value={value.group}
          onChange={(e) => onChange({ ...value, group: e.target.value })}
          options={[
            { value: "", label: t("surveys.filters.allGroups") },
            ...list.map((g) => ({ value: g.id, label: g.name })),
          ]}
        />
      )}
      <Input
        testId={`${testId}-from`}
        type="date"
        label={t("surveys.filters.from")}
        value={value.from}
        onChange={(e) => onChange({ ...value, from: e.target.value })}
      />
      <Input
        testId={`${testId}-to`}
        type="date"
        label={t("surveys.filters.to")}
        error={bad ? t("surveys.filters.range") : undefined}
        value={value.to}
        onChange={(e) => onChange({ ...value, to: e.target.value })}
      />
      {filtersActive(value) && (
        <Button
          testId={`${testId}-clear`}
          variant="ghost"
          size="sm"
          onClick={() => onChange(NO_FILTERS)}
        >
          {t("surveys.filters.clear")}
        </Button>
      )}
    </div>
  );
}
