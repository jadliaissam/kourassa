import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { Link, useParams } from "@tanstack/react-router";
import { FormError } from "../admin/period-ui";
import { isApiError } from "../api/client";
import { errorMessageKey } from "../api/messages";
import { StudentShell } from "../app/StudentShell";
import { myClassQuery, mySyllabusQuery } from "../auth/student-classes-api";
import { useI18n } from "../i18n/i18n-context";
import { PageHeader } from "../layouts/PageHeader";
import { Badge } from "../ui/Badge";
import { EmptyState } from "../ui/EmptyState";
import { Icon, type IconName } from "../ui/Icon";
import { SkeletonText } from "../ui/Skeleton";
import { GroupChips } from "./HomePage";
import { StudentAttendance } from "./StudentCheckIn";
import { MyAbsences } from "./Justifications";

// The Markdown renderer is a lazy chunk (never in the app shell).
const Markdown = lazy(() => import("../markdown/Markdown"));

// The student app's other screens (M1-T06): the Grades tab and the student's
// class page. Spec: docs/specs/web-app.md.

/** The Grades tab: an empty state until grades exist (M3). */
export function GradesPage() {
  const { t } = useI18n();
  return (
    <StudentShell testId="grades-shell" activeId="grades">
      <PageHeader testId="grades-header" title={t("nav.grades")} />
      <div
        data-testid="grades-card"
        className="rounded-lg border border-border bg-surface"
      >
        <EmptyState
          testId="grades-empty"
          icon="grades"
          title={t("grades.emptyTitle")}
          description={t("grades.emptyDescription")}
        />
      </div>
    </StudentShell>
  );
}

/** The sections: attendance (M1-T13); materials (M2) and grades (M3) come later. */
const SECTIONS: {
  id: "attendance" | "materials" | "grades";
  icon: IconName;
}[] = [
  { id: "attendance", icon: "calendar" },
  { id: "materials", icon: "classes" },
  { id: "grades", icon: "grades" },
];

/**
 * The student's class page: header (title, professor, groups, status) and
 * its sections. A pending request shows only the header and a note; a class
 * that is not (or no longer) theirs is not found. Live through the classes
 * query's prefix (membership.changed).
 */
export function StudentClassPage() {
  const { t } = useI18n();
  const { classId } = useParams({ from: "/home/classes/$classId" });
  const cls = useQuery(myClassQuery(classId));
  const back = (
    <Link
      data-testid="student-class-back"
      to="/home"
      className="inline-flex items-center gap-1 text-sm text-fg-muted hover:text-fg"
    >
      <Icon
        testId="student-class-back-icon"
        name="arrowBack"
        className="size-4 rtl:-scale-x-100"
      />
      {t("nav.classes")}
    </Link>
  );
  return (
    <StudentShell testId="student-class-shell" activeId="classes">
      <div data-testid="student-class-top" className="mb-2">
        {back}
      </div>
      {cls.isPending ? (
        <SkeletonText testId="student-class-loading" lines={4} />
      ) : cls.isError ? (
        isApiError(cls.error) && cls.error.status === 404 ? (
          <PageHeader
            testId="student-class-missing"
            title={t("studentClass.missing")}
            description={t("studentClass.missingHint")}
          />
        ) : (
          <FormError
            testId="student-class-error"
            message={t(errorMessageKey(cls.error))}
          />
        )
      ) : (
        <>
          <PageHeader
            testId="student-class-header"
            title={cls.data.title}
            description={cls.data.professor_name}
            actions={
              <Badge
                testId="student-class-status"
                tone={cls.data.status === "active" ? "success" : "warning"}
              >
                {cls.data.status === "active"
                  ? t("home.classActive")
                  : t("home.classPending")}
              </Badge>
            }
          />
          <div
            data-testid="student-class-groups-row"
            className="mb-4 empty:hidden"
          >
            <GroupChips
              testId="student-class-groups"
              groups={cls.data.groups}
            />
          </div>
          {cls.data.read_only && cls.data.status === "active" && (
            <p
              data-testid="student-class-read-only"
              role="status"
              className="mb-4 rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted"
            >
              {t("studentClass.readOnly")}
            </p>
          )}
          {cls.data.status === "pending" ? (
            <p
              data-testid="student-class-pending"
              role="status"
              className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg"
            >
              {t("studentClass.pending")}
            </p>
          ) : (
            <>
              <SyllabusCard classId={classId} />
              <div
                data-testid="student-class-sections"
                className="grid gap-4 lg:grid-cols-3"
              >
                {SECTIONS.map((s) => (
                  <section
                    key={s.id}
                    data-testid={`student-class-section-${s.id}`}
                    className="rounded-2xl border border-border bg-surface shadow-sm"
                  >
                    <h2
                      data-testid={`student-class-section-${s.id}-title`}
                      className="border-b border-border px-4 py-3 font-semibold"
                    >
                      {t(`studentClass.section.${s.id}`)}
                    </h2>
                    {s.id === "attendance" ? (
                      <div
                        data-testid="student-class-section-attendance-body"
                        className="p-4"
                      >
                        <StudentAttendance classId={classId} />
                        <MyAbsences
                          classId={classId}
                          readOnly={cls.data.read_only}
                        />
                      </div>
                    ) : (
                      <p
                        data-testid={`student-class-section-${s.id}-soon`}
                        className="flex flex-col items-center gap-3 px-4 py-10 text-sm text-fg-muted"
                      >
                        <span
                          data-testid={`student-class-section-${s.id}-icon-wrap`}
                          className="grid size-12 place-items-center rounded-full bg-brand-subtle text-accent"
                        >
                          <Icon
                            testId={`student-class-section-${s.id}-icon`}
                            name={s.icon}
                          />
                        </span>
                        {t("studentClass.soon")}
                      </p>
                    )}
                  </section>
                ))}
              </div>
            </>
          )}
        </>
      )}
    </StudentShell>
  );
}

/** The course syllabus (M2-T01), above the sections; nothing while it is empty. */
function SyllabusCard({ classId }: { classId: string }) {
  const { t } = useI18n();
  const syllabus = useQuery(mySyllabusQuery(classId)).data;
  if (!syllabus?.syllabus_md.trim()) return null;
  return (
    <details
      data-testid="student-class-syllabus"
      className="group mb-4 rounded-2xl border border-border bg-surface shadow-sm"
      open
    >
      <summary
        data-testid="student-class-syllabus-title"
        className="cursor-pointer list-none px-4 py-3 font-semibold"
      >
        {t("syllabus.studentTitle")}
      </summary>
      <div
        data-testid="student-class-syllabus-body"
        className="border-t border-border p-4"
      >
        <Suspense
          fallback={
            <SkeletonText testId="student-class-syllabus-loading" lines={4} />
          }
        >
          <Markdown
            testId="student-class-syllabus-content"
            source={syllabus.syllabus_md}
          />
        </Suspense>
      </div>
    </details>
  );
}
