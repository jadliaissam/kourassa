// A course's question bank (M3-T01): the course page's second tab. The
// questions newest first, narrowed by tag and by type; one opens its form;
// delete after a confirmation, or retire one a quiz needs (M3-T05a).
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { FormError } from "../admin/period-ui";
import { errorMessageKey } from "../api/messages";
import { useI18n } from "../i18n/i18n-context";
import { useFormat } from "../i18n/time-zone";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { buttonClasses } from "../ui/button-styles";
import { EmptyState } from "../ui/EmptyState";
import { Icon } from "../ui/Icon";
import { Modal } from "../ui/Modal";
import { Select } from "../ui/Select";
import { SkeletonText } from "../ui/Skeleton";
import {
  bankQuery,
  deleteQuestion,
  excerptText,
  isQuestionKind,
  questionUsesKey,
  questionUsesQuery,
  setQuestionRetired,
  QUESTION_ERRORS,
  QUESTION_KINDS,
  type BankFilter,
  type QuestionRow,
  type QuestionUse,
} from "../workspace/questions-api";
import { removeQuizItem } from "../workspace/quizzes-api";

export function QuestionBank({
  orgId,
  courseId,
  filter,
}: {
  orgId: string;
  courseId: string;
  filter: BankFilter;
}) {
  const { t } = useI18n();
  const fmt = useFormat();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const bank = useInfiniteQuery(bankQuery(courseId, filter));
  const [deleting, setDeleting] = useState<QuestionRow | null>(null);
  const retire = useMutation({
    mutationFn: (q: QuestionRow) =>
      setQuestionRetired(qc, courseId, q.id, !filter.retired),
  });
  const setFilter = (next: BankFilter) =>
    void navigate({
      to: "/workspace/$orgId/courses/$courseId",
      params: { orgId, courseId },
      search: {
        tab: "questions",
        tag: next.tag || undefined,
        kind: next.kind,
        retired: next.retired || undefined,
      },
      replace: true,
    });
  const rows = bank.data?.pages.flatMap((p) => p.questions) ?? [];
  // The bank's tags; a filter on a tag no question carries any more stays listed, so it can be seen and cleared.
  const known = bank.data?.pages[0]?.tags ?? [];
  const tags =
    filter.tag && !known.includes(filter.tag) ? [filter.tag, ...known] : known;
  const filtered = Boolean(filter.tag || filter.kind);
  return (
    <section
      data-testid="bank"
      aria-label={t("questions.bank")}
      className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <div data-testid="bank-bar" className="flex flex-wrap items-end gap-3">
        <div
          data-testid="bank-filters"
          className="grid min-w-0 flex-1 grid-cols-1 gap-3 sm:grid-cols-[repeat(3,minmax(0,12rem))]"
        >
          <Select
            testId="bank-tag"
            label={t("questions.filter.tag")}
            placeholder={t("questions.filter.allTags")}
            value={filter.tag ?? ""}
            options={tags.map((tag) => ({ value: tag, label: tag }))}
            onChange={(e) =>
              setFilter({ ...filter, tag: e.target.value || undefined })
            }
          />
          <Select
            testId="bank-kind"
            label={t("questions.filter.kind")}
            placeholder={t("questions.filter.allKinds")}
            value={filter.kind ?? ""}
            options={QUESTION_KINDS.map((k) => ({
              value: k,
              label: t(`questions.kind.${k}`),
            }))}
            onChange={(e) =>
              setFilter({
                ...filter,
                kind: isQuestionKind(e.target.value)
                  ? e.target.value
                  : undefined,
              })
            }
          />
          <Select
            testId="bank-status"
            label={t("questions.filter.status")}
            value={filter.retired ? "retired" : "active"}
            options={[
              { value: "active", label: t("questions.filter.active") },
              { value: "retired", label: t("questions.filter.retired") },
            ]}
            onChange={(e) =>
              setFilter({
                ...filter,
                tag: undefined,
                retired: e.target.value === "retired" || undefined,
              })
            }
          />
        </div>
        <Link
          data-testid="bank-new"
          to="/workspace/$orgId/courses/$courseId/questions/new"
          params={{ orgId, courseId }}
          className={buttonClasses()}
        >
          <Icon testId="bank-new-icon" name="plus" className="size-4" />
          {t("questions.new")}
        </Link>
      </div>
      {retire.isError && (
        <FormError
          testId="bank-action-error"
          message={t(errorMessageKey(retire.error, QUESTION_ERRORS))}
        />
      )}
      {bank.isPending ? (
        <SkeletonText testId="bank-loading" lines={4} />
      ) : bank.isError ? (
        <FormError
          testId="bank-error"
          message={t(errorMessageKey(bank.error))}
        />
      ) : rows.length === 0 ? (
        <EmptyState
          testId="bank-empty"
          icon="inbox"
          title={
            filtered
              ? t("questions.noMatch")
              : filter.retired
                ? t("questions.noRetired")
                : t("questions.empty")
          }
          description={
            filtered
              ? t("questions.noMatchHint")
              : filter.retired
                ? t("questions.noRetiredHint")
                : t("questions.emptyHint")
          }
          action={
            filtered ? (
              <Button
                testId="bank-clear"
                variant="secondary"
                onClick={() => setFilter({ retired: filter.retired })}
              >
                {t("questions.filter.clear")}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <ul
          data-testid="bank-list"
          className="flex flex-col divide-y divide-border"
        >
          {rows.map((q) => {
            const id = `bank-q-${q.id}`;
            const text = excerptText(q.excerpt) || t("questions.untitled");
            return (
              <li
                key={q.id}
                data-testid={id}
                className="flex items-start gap-3 py-3"
              >
                <div
                  data-testid={`${id}-main`}
                  className="flex min-w-0 flex-1 flex-col gap-1.5"
                >
                  <Link
                    data-testid={`${id}-open`}
                    to="/workspace/$orgId/courses/$courseId/questions/$questionId"
                    params={{ orgId, courseId, questionId: q.id }}
                    dir="auto"
                    className="line-clamp-2 text-sm font-medium break-words hover:text-accent"
                  >
                    {text}
                  </Link>
                  <div
                    data-testid={`${id}-meta`}
                    className="flex flex-wrap items-center gap-1.5"
                  >
                    <Badge testId={`${id}-kind`} tone="brand">
                      {t(`questions.kind.${q.kind}`)}
                    </Badge>
                    <span
                      data-testid={`${id}-points`}
                      className="text-xs tabular-nums text-fg-muted"
                    >
                      {t("questions.pointsValue", {
                        points: fmt.number(q.points),
                      })}
                    </span>
                    {q.tags.map((tag, i) => (
                      <Badge key={tag} testId={`${id}-tag-${i}`}>
                        <span data-testid={`${id}-tag-${i}-text`} dir="auto">
                          {tag}
                        </span>
                      </Badge>
                    ))}
                  </div>
                </div>
                <Button
                  testId={`${id}-retire`}
                  variant="ghost"
                  size="icon"
                  disabled={retire.isPending}
                  title={
                    filter.retired
                      ? t("questions.restore")
                      : t("questions.retire")
                  }
                  aria-label={t(
                    filter.retired
                      ? "questions.restoreOf"
                      : "questions.retireOf",
                    { title: text },
                  )}
                  onClick={() => {
                    retire.reset();
                    retire.mutate(q);
                  }}
                >
                  <Icon
                    testId={`${id}-retire-icon`}
                    name="archive"
                    className="size-4"
                  />
                </Button>
                <Button
                  testId={`${id}-delete`}
                  variant="ghost"
                  size="icon"
                  aria-label={t("questions.deleteOf", { title: text })}
                  onClick={() => setDeleting(q)}
                >
                  <Icon
                    testId={`${id}-delete-icon`}
                    name="trash"
                    className="size-4"
                  />
                </Button>
              </li>
            );
          })}
        </ul>
      )}
      {bank.hasNextPage && (
        <div data-testid="bank-more" className="flex justify-center">
          <Button
            testId="bank-load-more"
            variant="secondary"
            loading={bank.isFetchingNextPage}
            onClick={() => void bank.fetchNextPage()}
          >
            {t("orgs.loadMore")}
          </Button>
        </div>
      )}
      {deleting && (
        <DeleteQuestion
          key={deleting.id}
          orgId={orgId}
          courseId={courseId}
          question={deleting}
          retired={Boolean(filter.retired)}
          onClose={() => setDeleting(null)}
        />
      )}
    </section>
  );
}

/**
 * Deleting a question: only when no quiz uses it. Otherwise the dialog says
 * which ones do: a quiz not yet open (of this institution) can give it back
 * here; one that has opened keeps it, and the question can be retired.
 */
function DeleteQuestion({
  orgId,
  courseId,
  question,
  retired,
  onClose,
}: {
  orgId: string;
  courseId: string;
  question: QuestionRow;
  retired: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const uses = useQuery(questionUsesQuery(courseId, question.id));
  const remove = useMutation({
    mutationFn: () => deleteQuestion(qc, courseId, question.id),
    onSuccess: onClose,
  });
  const retire = useMutation({
    mutationFn: () => setQuestionRetired(qc, courseId, question.id, true),
    onSuccess: onClose,
  });
  const takeOut = useMutation({
    mutationFn: (u: QuestionUse) =>
      removeQuizItem(qc, u.class_id, u.quiz_id, question.id),
    onSettled: () =>
      qc.invalidateQueries({
        queryKey: questionUsesKey(courseId, question.id),
      }),
  });
  const list = uses.data ?? [];
  const busy = remove.isPending || retire.isPending || takeOut.isPending;
  // One action's error at a time: the latest one.
  const clear = () => {
    remove.reset();
    retire.reset();
    takeOut.reset();
  };
  const failure = remove.error ?? retire.error ?? takeOut.error;
  const text = excerptText(question.excerpt).slice(0, 120);
  return (
    <Modal
      testId="bank-delete"
      open
      onClose={onClose}
      busy={busy}
      title={t("questions.deleteTitle")}
      closeLabel={t("common.close")}
      footer={
        <>
          <Button
            testId="bank-delete-cancel"
            variant="ghost"
            disabled={busy}
            onClick={onClose}
          >
            {t("common.cancel")}
          </Button>
          {list.length > 0 && !retired && (
            <Button
              testId="bank-delete-retire"
              variant="secondary"
              loading={retire.isPending}
              onClick={() => {
                clear();
                retire.mutate();
              }}
            >
              {t("questions.retire")}
            </Button>
          )}
          <Button
            testId="bank-delete-submit"
            variant="danger"
            disabled={uses.isPending || uses.isError || list.length > 0}
            loading={remove.isPending}
            onClick={() => {
              clear();
              remove.mutate();
            }}
          >
            {t("common.delete")}
          </Button>
        </>
      }
    >
      <p
        data-testid="bank-delete-message"
        dir="auto"
        className="text-sm text-fg-muted"
      >
        {list.length > 0 ? text : `${text} — ${t("questions.deleteBody")}`}
      </p>
      {uses.isPending && (
        <SkeletonText testId="bank-delete-loading" lines={2} />
      )}
      {uses.isError && (
        <FormError
          testId="bank-delete-uses-error"
          message={t(errorMessageKey(uses.error))}
        />
      )}
      {list.length > 0 && (
        <div
          data-testid="bank-delete-uses"
          className="mt-3 flex flex-col gap-2"
        >
          <p
            data-testid="bank-delete-uses-hint"
            className="text-sm font-medium"
          >
            {t("questions.usedBy")}
          </p>
          <ul
            data-testid="bank-delete-uses-list"
            className="flex flex-col divide-y divide-border"
          >
            {list.map((u) => {
              const id = `bank-delete-use-${u.quiz_id}`;
              return (
                <li
                  key={u.quiz_id}
                  data-testid={id}
                  className="flex flex-wrap items-center gap-2 py-2"
                >
                  <span
                    data-testid={`${id}-text`}
                    dir="auto"
                    className="min-w-0 flex-1 basis-40 text-sm"
                  >
                    {u.title} · {u.class_title}
                  </span>
                  {u.opened ? (
                    <Badge testId={`${id}-opened`} tone="warning">
                      {t("questions.useOpened")}
                    </Badge>
                  ) : u.org_id !== orgId ? (
                    <Badge testId={`${id}-elsewhere`}>
                      {t("questions.useElsewhere")}
                    </Badge>
                  ) : (
                    <Button
                      testId={`${id}-take-out`}
                      variant="secondary"
                      size="sm"
                      disabled={busy}
                      loading={
                        takeOut.isPending &&
                        takeOut.variables?.quiz_id === u.quiz_id
                      }
                      onClick={() => {
                        clear();
                        takeOut.mutate(u);
                      }}
                    >
                      {t("questions.takeOut")}
                    </Button>
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      )}
      {failure && (
        <FormError
          testId="bank-delete-error"
          message={t(errorMessageKey(failure, QUESTION_ERRORS))}
        />
      )}
    </Modal>
  );
}
