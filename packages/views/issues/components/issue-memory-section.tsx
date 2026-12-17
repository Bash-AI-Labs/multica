"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { BookOpenText, Check, Pencil, Plus, RefreshCw } from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Badge } from "@multica/ui/components/ui/badge";
import { Skeleton } from "@multica/ui/components/ui/skeleton";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueMemoryOptions } from "@multica/core/memory/queries";
import {
  useCreateMemoryEntry,
  useUpdateMemoryCapture,
} from "@multica/core/memory/mutations";
import type { MemoryBody, MemoryCapture, MemoryIssueAttempt } from "@multica/core/memory/types";
import { useLocale, useT } from "../../i18n";
import {
  IssueSidebarCollapsible,
  IssueSidebarSectionHeader,
} from "./issue-sidebar-section";

function formatCost(
  attempt: MemoryIssueAttempt,
  locale: string,
  unavailable: string,
) {
  const parts: string[] = [];
  const usdTicks = attempt.cost.ticks ?? attempt.cost_usd_ticks;
  const creditMicros = attempt.credits?.micros ?? attempt.credits_micros;
  if (usdTicks !== null) {
    parts.push(
      new Intl.NumberFormat(locale, {
        style: "currency",
        currency: "USD",
      }).format(usdTicks / 10_000_000_000),
    );
  }
  if (creditMicros !== null) {
    const amount = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(
      creditMicros / 1_000_000,
    );
    parts.push(`${amount} ${attempt.credits?.currency ?? "credits"}`);
  }
  return parts.length > 0 ? parts.join(" · ") : unavailable;
}

function CloseoutDialog({
  capture,
  open,
  onOpenChange,
}: {
  capture: MemoryCapture;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useT("memory");
  const update = useUpdateMemoryCapture();
  const [body, setBody] = useState<MemoryBody>(capture.closeout);
  const field = (
    label: string,
    value: string,
    onChange: (value: string) => void,
  ) => (
    <label className="grid gap-1">
      <span className="text-caption font-medium text-muted-foreground">{label}</span>
      <Textarea value={value} onChange={(event) => onChange(event.target.value)} />
    </label>
  );
  const save = () => {
    update.mutateAsync({
      id: capture.id,
      data: { expected_revision: capture.revision, closeout: body },
    }).then(() => onOpenChange(false));
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t(($) => $.issue.closeout_title)}</DialogTitle>
        </DialogHeader>
        <div className="max-h-[60vh] space-y-3 overflow-y-auto pr-1">
          {field(t(($) => $.edit.goal), body.problem.goal, (value) =>
            setBody({ ...body, problem: { ...body.problem, goal: value } }))}
          {field(t(($) => $.edit.choice), body.decision.choice, (value) =>
            setBody({ ...body, decision: { ...body.decision, choice: value } }))}
          {field(t(($) => $.edit.rationale), body.decision.rationale, (value) =>
            setBody({ ...body, decision: { ...body.decision, rationale: value } }))}
          {field(t(($) => $.edit.implementation), body.implementation.summary, (value) =>
            setBody({ ...body, implementation: { ...body.implementation, summary: value } }))}
          {field(t(($) => $.edit.failure), body.failure.symptom, (value) =>
            setBody({ ...body, failure: { ...body.failure, symptom: value } }))}
          {field(t(($) => $.edit.remedy), body.failure.remedy, (value) =>
            setBody({ ...body, failure: { ...body.failure, remedy: value } }))}
          {field(t(($) => $.edit.test_results), body.procedure.test_results, (value) =>
            setBody({ ...body, procedure: { ...body.procedure, test_results: value } }))}
          {field(t(($) => $.edit.observed), body.outcome.observed, (value) =>
            setBody({ ...body, outcome: { ...body.outcome, observed: value } }))}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t(($) => $.actions.cancel)}
          </Button>
          <Button disabled={update.isPending} onClick={save}>
            <Check />
            {t(($) => $.issue.save_closeout)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function IssueMemorySection({
  issueId,
  issueTitle,
}: {
  issueId: string;
  issueTitle: string;
}) {
  const { t } = useT("memory");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const [open, setOpen] = useState(false);
  const query = useQuery({
    ...issueMemoryOptions(wsId, issueId),
    enabled: open && Boolean(wsId && issueId),
  });
  const propose = useCreateMemoryEntry();
  const [editingCapture, setEditingCapture] = useState<MemoryCapture | null>(null);
  const count = query.data?.assignments.reduce(
    (total, assignment) => total + assignment.attempts.length,
    0,
  ) ?? 0;

  return (
    <div>
      <IssueSidebarSectionHeader
        title={t(($) => $.issue.section_title)}
        count={count}
        open={open}
        onOpenChange={setOpen}
      />
      <IssueSidebarCollapsible open={open}>
        <div className="space-y-3 px-4 pb-1">
          {query.isLoading ? (
            <div className="space-y-2"><Skeleton className="h-16" /><Skeleton className="h-16" /></div>
          ) : query.isError ? (
            <Button size="sm" variant="outline" onClick={() => query.refetch()}>
              <RefreshCw />
              {t(($) => $.actions.retry)}
            </Button>
          ) : !query.data ? null : (
            <>
              {query.data.assignments.length === 0 ? (
                <p className="text-caption text-muted-foreground">{t(($) => $.issue.empty)}</p>
              ) : query.data.assignments.map((assignment, assignmentIndex) => (
              <section key={`${assignment.assignment_id}-${assignment.resolution_cycle}`} className="space-y-2">
                <h4 className="text-caption font-medium text-muted-foreground">
                  {t(($) => $.issue.assignment_label, {
                    number: assignmentIndex + 1,
                    cycle: assignment.resolution_cycle,
                  })}
                </h4>
                {assignment.attempts.map((attempt) => {
                  const citedIds = new Set(attempt.citations.map((citation) => citation.entry_id));
                  const cost = formatCost(
                    attempt,
                    locale,
                    t(($) => $.issue.cost_unavailable),
                  );
                  const outcome = attempt.outcome ?? t(($) => $.detail.not_recorded);
                  return (
                    <div key={attempt.id} className="space-y-2 rounded-lg border p-3">
                      <p className="flex flex-wrap items-center gap-1 text-label font-medium">
                        <span>{t(($) => $.issue.attempt, { attempt: attempt.attempt })}</span>
                        <span aria-hidden="true">·</span>
                        <span>{outcome}</span>
                        <span aria-hidden="true">·</span>
                        <span>{cost}</span>
                      </p>
                      {attempt.cost_status !== "billed" ? (
                        <Badge variant="outline">{attempt.cost_status}</Badge>
                      ) : null}
                      {attempt.gaps.length > 0 ? (
                        <p className="text-caption text-warning">
                          {attempt.gaps.map((gap) => gap.code.replaceAll("_", " ")).join(", ")}
                        </p>
                      ) : null}
                      {attempt.deliveries.length > 0 ? (
                        <div>
                          <p className="mb-1 text-caption font-medium">{t(($) => $.issue.delivered)}</p>
                          <ul className="space-y-1">
                            {attempt.deliveries.map((delivery) => (
                              <li key={delivery.entry_id} className="flex items-start gap-1.5 text-caption text-muted-foreground">
                                <BookOpenText className="mt-0.5 size-3 shrink-0" />
                                <span className="min-w-0 flex-1">
                                  {t(($) => $.issue.delivered_rank, {
                                    title: delivery.title,
                                    rank: delivery.rank,
                                  })}
                                </span>
                                <Badge variant={citedIds.has(delivery.entry_id) ? "secondary" : "outline"}>
                                  {citedIds.has(delivery.entry_id)
                                    ? t(($) => $.issue.cited)
                                    : t(($) => $.issue.not_cited)}
                                </Badge>
                              </li>
                            ))}
                          </ul>
                        </div>
                      ) : null}
                      <div className="flex flex-wrap gap-2">
                        <Button size="sm" variant="outline" onClick={() => setEditingCapture(attempt)}>
                          <Pencil />
                          {t(($) => $.actions.edit_closeout)}
                        </Button>
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={propose.isPending}
                          onClick={() =>
                            propose.mutateAsync({
                              kind: "lesson",
                              title: attempt.closeout.problem.goal || issueTitle,
                              summary:
                                attempt.closeout.decision.choice ||
                                attempt.closeout.implementation.summary,
                              from_capture_id: attempt.id,
                            })
                          }
                        >
                          <Plus />
                          {t(($) => $.actions.propose_lesson)}
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </section>
              ))}
              {query.data.related_entries.length > 0 ? (
                <section className="space-y-2">
                  <h4 className="text-caption font-medium text-muted-foreground">
                    {t(($) => $.detail.sources)}
                  </h4>
                  <ul className="space-y-1">
                    {query.data.related_entries.map((entry) => (
                      <li key={entry.id} className="rounded-lg border px-3 py-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <BookOpenText className="size-3.5 shrink-0 text-muted-foreground" />
                          <span className="min-w-0 flex-1 truncate text-label font-medium">
                            {entry.title}
                          </span>
                          <Badge variant="outline">{entry.status}</Badge>
                        </div>
                        {entry.summary ? (
                          <p className="mt-1 line-clamp-2 text-caption text-muted-foreground">
                            {entry.summary}
                          </p>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}
            </>
          )}
        </div>
      </IssueSidebarCollapsible>
      {editingCapture ? (
        <CloseoutDialog
          capture={editingCapture}
          open
          onOpenChange={(next) => {
            if (!next) setEditingCapture(null);
          }}
        />
      ) : null}
    </div>
  );
}
