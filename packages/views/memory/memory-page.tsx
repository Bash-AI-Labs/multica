"use client";

import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";
import type { TFunction } from "i18next";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import {
  AlertCircle,
  Brain,
  Check,
  ExternalLink,
  GitMerge,
  History,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Shield,
  X,
} from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { Badge } from "@multica/ui/components/ui/badge";
import { Skeleton } from "@multica/ui/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@multica/ui/components/ui/tabs";
import { Alert, AlertDescription, AlertTitle } from "@multica/ui/components/ui/alert";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@multica/ui/components/ui/select";
import { cn } from "@multica/ui/lib/utils";
import { useWorkspaceId } from "@multica/core/hooks";
import { useCurrentMember } from "@multica/core/permissions";
import { projectListOptions } from "@multica/core/projects/queries";
import {
  memoryEntriesOptions,
  memoryEntryOptions,
  memoryMetricsOptions,
  memoryRevisionOptions,
  memorySettingsOptions,
} from "@multica/core/memory/queries";
import {
  MemoryRevisionConflictError,
  useCreateMemoryOutcome,
  useReviewMemoryEntry,
  useReviseMemoryEntry,
  useUpdateMemoryEntry,
} from "@multica/core/memory/mutations";
import type {
  MemoryBody,
  MemoryEntry,
  MemoryEntryKind,
  MemoryEntrySummary,
  MemoryGap,
  ListMemoryEntriesResponse,
  MemoryRatio,
} from "@multica/core/memory/types";
import { PageHeader, PAGE_GUTTER } from "../layout/page-header";
import { useLocale, useT } from "../i18n";

type MemoryTab = "review" | "knowledge" | "metrics";

const EMPTY_BODY: MemoryBody = {
  problem: { goal: "", constraints: "" },
  decision: { choice: "", rationale: "", alternatives: [] },
  implementation: { summary: "", links: [] },
  failure: { symptom: "", cause: "", remedy: "", risks: "" },
  procedure: {
    steps: [],
    applicability: "",
    evaluation_criteria: "",
    test_results: "",
  },
  outcome: { observed: "", evidence: "", observed_at: null },
};

const ENTRY_KINDS: MemoryEntryKind[] = [
  "decision",
  "research",
  "procedure",
  "lesson",
  "architecture",
];

function today(offsetDays = 0) {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + offsetDays);
  return date.toISOString().slice(0, 10);
}

function kindLabel(
  t: TFunction<"memory">,
  kind: string,
): string {
  switch (kind) {
    case "decision":
      return t(($) => $.kinds.decision);
    case "research":
      return t(($) => $.kinds.research);
    case "procedure":
      return t(($) => $.kinds.procedure);
    case "architecture":
      return t(($) => $.kinds.architecture);
    case "lesson":
    default:
      return t(($) => $.kinds.lesson);
  }
}

function statusLabel(
  t: TFunction<"memory">,
  status: string,
): string {
  switch (status) {
    case "approved":
      return t(($) => $.statuses.approved);
    case "rejected":
      return t(($) => $.statuses.rejected);
    case "superseded":
      return t(($) => $.statuses.superseded);
    case "retired":
      return t(($) => $.statuses.retired);
    case "draft":
    default:
      return t(($) => $.statuses.draft);
  }
}

function GapList({ gaps }: { gaps: MemoryGap[] }) {
  const { t } = useT("memory");
  if (gaps.length === 0) return null;
  return (
    <Alert>
      <Shield />
      <AlertTitle>{t(($) => $.detail.gaps_title)}</AlertTitle>
      <AlertDescription>
        <ul className="mt-1 list-disc space-y-0.5 pl-4">
          {gaps.map((gap, index) => (
            <li key={`${gap.code}-${index}`}>
              {gap.code.replaceAll("_", " ")}
              {gap.detail ? ` — ${gap.detail}` : ""}
            </li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}

function EntryList({
  entries,
  selectedId,
  onSelect,
}: {
  entries: MemoryEntrySummary[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}) {
  const { t } = useT("memory");
  const rowRefs = useRef<Array<HTMLButtonElement | null>>([]);

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp" && event.key !== "Enter") {
      return;
    }
    const active = rowRefs.current.findIndex((row) => row === document.activeElement);
    if (event.key === "Enter") {
      if (active >= 0) onSelect(entries[active]!.id);
      return;
    }
    event.preventDefault();
    const next =
      active < 0
        ? 0
        : event.key === "ArrowDown"
          ? Math.min(entries.length - 1, active + 1)
          : Math.max(0, active - 1);
    rowRefs.current[next]?.focus();
  };

  return (
    <div
      role="listbox"
      aria-label={t(($) => $.list.label)}
      onKeyDown={onKeyDown}
      className="min-h-0 overflow-y-auto"
    >
      {entries.map((entry, index) => (
        <button
          key={entry.id}
          ref={(node) => {
            rowRefs.current[index] = node;
          }}
          type="button"
          role="option"
          aria-selected={entry.id === selectedId}
          onClick={() => onSelect(entry.id)}
          className={cn(
            "flex w-full flex-col gap-1 border-b px-4 py-3 text-left transition-colors hover:bg-accent/50 focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring",
            entry.id === selectedId && "bg-surface-selected",
          )}
        >
          <div className="flex w-full min-w-0 items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-body font-medium">
              {entry.title || t(($) => $.list.untitled)}
            </span>
            <Badge variant="outline">{statusLabel(t, entry.status)}</Badge>
          </div>
          <p className="line-clamp-2 text-caption text-muted-foreground">
            {entry.summary || t(($) => $.list.no_summary)}
          </p>
          <div className="flex items-center gap-2 text-micro text-faint-foreground">
            <span>{kindLabel(t, entry.kind)}</span>
            <span aria-hidden="true">·</span>
            <span>{t(($) => $.list.revision, { revision: entry.revision })}</span>
            {entry.access_review_required ? (
              <>
                <span aria-hidden="true">·</span>
                <span className="text-warning">{t(($) => $.list.access_review)}</span>
              </>
            ) : null}
          </div>
        </button>
      ))}
    </div>
  );
}

function DetailSection({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="space-y-2">
      <h3 className="text-label font-semibold">{title}</h3>
      <div className="space-y-2 text-body leading-6 text-muted-foreground">
        {children}
      </div>
    </section>
  );
}

function TextValue({ value }: { value: string }) {
  const { t } = useT("memory");
  return (
    <p className="whitespace-pre-wrap break-words">
      {value || <span className="text-faint-foreground">{t(($) => $.detail.not_recorded)}</span>}
    </p>
  );
}

function DetailField({
  label,
  value,
}: {
  label: string;
  value: React.ReactNode;
}) {
  return (
    <div className="space-y-0.5">
      <p className="text-micro font-medium text-faint-foreground">{label}</p>
      <div className="text-body leading-6 text-muted-foreground">{value}</div>
    </div>
  );
}

export function BodyView({ body }: { body: MemoryBody }) {
  const { t } = useT("memory");
  const problemEmpty = !body.problem.goal && !body.problem.constraints;
  const decisionEmpty =
    !body.decision.choice &&
    !body.decision.rationale &&
    body.decision.alternatives.length === 0;
  const failureEmpty = !Object.values(body.failure).some(Boolean);
  const procedureEmpty =
    body.procedure.steps.length === 0 &&
    !body.procedure.applicability &&
    !body.procedure.evaluation_criteria &&
    !body.procedure.test_results;
  const outcomeEmpty = !body.outcome.observed && !body.outcome.evidence;
  return (
    <div className="space-y-6">
      <DetailSection title={t(($) => $.detail.problem)}>
        {problemEmpty ? <TextValue value="" /> : null}
        {body.problem.goal ? (
          <DetailField label={t(($) => $.edit.goal)} value={body.problem.goal} />
        ) : null}
        {body.problem.constraints ? (
          <DetailField label={t(($) => $.edit.constraints)} value={body.problem.constraints} />
        ) : null}
      </DetailSection>
      <DetailSection title={t(($) => $.detail.decision)}>
        {decisionEmpty ? <TextValue value="" /> : null}
        {body.decision.choice ? (
          <DetailField label={t(($) => $.edit.choice)} value={body.decision.choice} />
        ) : null}
        {body.decision.rationale ? (
          <DetailField label={t(($) => $.edit.rationale)} value={body.decision.rationale} />
        ) : null}
        {body.decision.alternatives.length > 0 ? (
          <DetailField
            label={t(($) => $.edit.rejected_alternatives)}
            value={
              <ul className="list-disc space-y-1 pl-4">
                {body.decision.alternatives.map((alternative, index) => (
                  <li key={`${alternative.option}-${index}`}>
                    {alternative.option}
                    {alternative.rejected_because
                      ? ` — ${alternative.rejected_because}`
                      : ""}
                  </li>
                ))}
              </ul>
            }
          />
        ) : null}
      </DetailSection>
      <DetailSection title={t(($) => $.detail.implementation)}>
        {body.implementation.summary ? (
          <DetailField
            label={t(($) => $.edit.implementation)}
            value={body.implementation.summary}
          />
        ) : <TextValue value="" />}
      </DetailSection>
      <DetailSection title={t(($) => $.detail.failure)}>
        {failureEmpty ? <TextValue value="" /> : null}
        {body.failure.symptom ? (
          <DetailField label={t(($) => $.edit.symptom)} value={body.failure.symptom} />
        ) : null}
        {body.failure.cause ? (
          <DetailField label={t(($) => $.edit.cause)} value={body.failure.cause} />
        ) : null}
        {body.failure.remedy ? (
          <DetailField label={t(($) => $.edit.remedy)} value={body.failure.remedy} />
        ) : null}
        {body.failure.risks ? (
          <DetailField label={t(($) => $.edit.risks)} value={body.failure.risks} />
        ) : null}
      </DetailSection>
      <DetailSection title={t(($) => $.detail.procedure)}>
        {procedureEmpty ? <TextValue value="" /> : null}
        {body.procedure.steps.length > 0 ? (
          <DetailField
            label={t(($) => $.edit.steps)}
            value={
              <ol className="list-decimal space-y-1 pl-4">
                {body.procedure.steps.map((step, index) => (
                  <li key={`${step}-${index}`}>{step}</li>
                ))}
              </ol>
            }
          />
        ) : null}
        {body.procedure.applicability ? (
          <DetailField
            label={t(($) => $.edit.applicability)}
            value={body.procedure.applicability}
          />
        ) : null}
        {body.procedure.evaluation_criteria ? (
          <DetailField
            label={t(($) => $.edit.evaluation)}
            value={body.procedure.evaluation_criteria}
          />
        ) : null}
        {body.procedure.test_results ? (
          <DetailField
            label={t(($) => $.edit.test_results)}
            value={body.procedure.test_results}
          />
        ) : null}
      </DetailSection>
      <DetailSection title={t(($) => $.detail.outcome)}>
        {outcomeEmpty ? <TextValue value="" /> : null}
        {body.outcome.observed ? (
          <DetailField label={t(($) => $.edit.observed)} value={body.outcome.observed} />
        ) : null}
        {body.outcome.evidence ? (
          <DetailField label={t(($) => $.edit.evidence)} value={body.outcome.evidence} />
        ) : null}
      </DetailSection>
    </div>
  );
}

function BodyEditor({
  body,
  onChange,
}: {
  body: MemoryBody;
  onChange: (body: MemoryBody) => void;
}) {
  const { t } = useT("memory");
  const field = (
    label: string,
    value: string,
    update: (value: string) => MemoryBody,
  ) => (
    <label className="grid gap-1.5">
      <span className="text-caption font-medium text-muted-foreground">{label}</span>
      <Textarea value={value} onChange={(event) => onChange(update(event.target.value))} />
    </label>
  );
  return (
    <div className="space-y-4">
      {field(t(($) => $.edit.goal), body.problem.goal, (value) => ({
        ...body,
        problem: { ...body.problem, goal: value },
      }))}
      {field(t(($) => $.edit.constraints), body.problem.constraints, (value) => ({
        ...body,
        problem: { ...body.problem, constraints: value },
      }))}
      {field(t(($) => $.edit.choice), body.decision.choice, (value) => ({
        ...body,
        decision: { ...body.decision, choice: value },
      }))}
      {field(t(($) => $.edit.rationale), body.decision.rationale, (value) => ({
        ...body,
        decision: { ...body.decision, rationale: value },
      }))}
      {field(t(($) => $.edit.implementation), body.implementation.summary, (value) => ({
        ...body,
        implementation: { ...body.implementation, summary: value },
      }))}
      {field(t(($) => $.edit.failure), body.failure.symptom, (value) => ({
        ...body,
        failure: { ...body.failure, symptom: value },
      }))}
      {field(t(($) => $.edit.cause), body.failure.cause, (value) => ({
        ...body,
        failure: { ...body.failure, cause: value },
      }))}
      {field(t(($) => $.edit.remedy), body.failure.remedy, (value) => ({
        ...body,
        failure: { ...body.failure, remedy: value },
      }))}
      {field(t(($) => $.edit.risks), body.failure.risks, (value) => ({
        ...body,
        failure: { ...body.failure, risks: value },
      }))}
      {field(t(($) => $.edit.steps), body.procedure.steps.join("\n"), (value) => ({
        ...body,
        procedure: {
          ...body.procedure,
          steps: value.split("\n").map((step) => step.trim()).filter(Boolean),
        },
      }))}
      {field(t(($) => $.edit.applicability), body.procedure.applicability, (value) => ({
        ...body,
        procedure: { ...body.procedure, applicability: value },
      }))}
      {field(
        t(($) => $.edit.evaluation),
        body.procedure.evaluation_criteria,
        (value) => ({
          ...body,
          procedure: { ...body.procedure, evaluation_criteria: value },
        }),
      )}
      {field(t(($) => $.edit.test_results), body.procedure.test_results, (value) => ({
        ...body,
        procedure: { ...body.procedure, test_results: value },
      }))}
      {field(t(($) => $.edit.observed), body.outcome.observed, (value) => ({
        ...body,
        outcome: { ...body.outcome, observed: value },
      }))}
      {field(t(($) => $.edit.evidence), body.outcome.evidence, (value) => ({
        ...body,
        outcome: { ...body.outcome, evidence: value },
      }))}
    </div>
  );
}

function flattenEntry(entry: MemoryEntry): Array<[string, string]> {
  return [
    ["title", entry.title],
    ["summary", entry.summary],
    ["kind", entry.kind],
    ["status", entry.status],
    ["problem.goal", entry.body.problem.goal],
    ["problem.constraints", entry.body.problem.constraints],
    ["decision.choice", entry.body.decision.choice],
    ["decision.rationale", entry.body.decision.rationale],
    ["implementation.summary", entry.body.implementation.summary],
    ["failure.symptom", entry.body.failure.symptom],
    ["failure.cause", entry.body.failure.cause],
    ["failure.remedy", entry.body.failure.remedy],
    ["failure.risks", entry.body.failure.risks],
    ["procedure.steps", entry.body.procedure.steps.join("\n")],
    ["procedure.applicability", entry.body.procedure.applicability],
    ["procedure.evaluation_criteria", entry.body.procedure.evaluation_criteria],
    ["procedure.test_results", entry.body.procedure.test_results],
    ["outcome.observed", entry.body.outcome.observed],
    ["outcome.evidence", entry.body.outcome.evidence],
  ];
}

function RevisionComparison({
  entryId,
  currentRevision,
  revisions,
}: {
  entryId: string;
  currentRevision: number;
  revisions: number[];
}) {
  const { t } = useT("memory");
  const wsId = useWorkspaceId();
  const [left, setLeft] = useState(Math.max(1, currentRevision - 1));
  const [right, setRight] = useState(currentRevision);
  useEffect(() => {
    setLeft(Math.max(1, currentRevision - 1));
    setRight(currentRevision);
  }, [currentRevision, entryId]);
  const leftQuery = useQuery(memoryRevisionOptions(wsId, entryId, left));
  const rightQuery = useQuery(memoryRevisionOptions(wsId, entryId, right));
  const options = [...new Set([...revisions, currentRevision])].sort((a, b) => a - b);
  const rows = useMemo(() => {
    if (!leftQuery.data?.snapshot || !rightQuery.data?.snapshot) return [];
    const leftFields = new Map(flattenEntry(leftQuery.data.snapshot));
    return flattenEntry(rightQuery.data.snapshot)
      .filter(([key, value]) => leftFields.get(key) !== value)
      .map(([key, value]) => [key, leftFields.get(key) ?? "", value] as const);
  }, [leftQuery.data, rightQuery.data]);

  return (
    <section className="space-y-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <GitMerge className="size-4 text-muted-foreground" />
        <h3 className="mr-auto text-label font-semibold">{t(($) => $.revisions.title)}</h3>
        <label className="flex items-center gap-1 text-caption text-muted-foreground">
          {t(($) => $.revisions.from)}
          <select
            value={left}
            onChange={(event) => setLeft(Number(event.target.value))}
            className="h-7 rounded-input border border-input bg-background px-2 text-body focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
          >
            {options.map((revision) => (
              <option key={revision} value={revision}>{revision}</option>
            ))}
          </select>
        </label>
        <label className="flex items-center gap-1 text-caption text-muted-foreground">
          {t(($) => $.revisions.to)}
          <select
            value={right}
            onChange={(event) => setRight(Number(event.target.value))}
            className="h-7 rounded-input border border-input bg-background px-2 text-body focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
          >
            {options.map((revision) => (
              <option key={revision} value={revision}>{revision}</option>
            ))}
          </select>
        </label>
      </div>
      {leftQuery.isLoading || rightQuery.isLoading ? (
        <Skeleton className="h-24 w-full" />
      ) : rows.length === 0 ? (
        <p className="text-caption text-muted-foreground">{t(($) => $.revisions.no_changes)}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[36rem] border-collapse text-left text-caption">
            <thead>
              <tr className="border-b text-muted-foreground">
                <th className="py-2 pr-3 font-medium">{t(($) => $.revisions.field)}</th>
                <th className="py-2 pr-3 font-medium">{t(($) => $.revisions.revision, { revision: left })}</th>
                <th className="py-2 font-medium">{t(($) => $.revisions.revision, { revision: right })}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(([field, before, after]) => (
                <tr key={field} className="border-b last:border-b-0">
                  <th className="py-2 pr-3 align-top font-medium text-foreground">{field}</th>
                  <td className="whitespace-pre-wrap py-2 pr-3 align-top text-muted-foreground">{before || "—"}</td>
                  <td className="whitespace-pre-wrap py-2 align-top">{after || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function EntryDetail({
  entryId,
  canEdit,
  canReview,
}: {
  entryId: string;
  canEdit: boolean;
  canReview: boolean;
}) {
  const { t } = useT("memory");
  const wsId = useWorkspaceId();
  const query = useQuery(memoryEntryOptions(wsId, entryId));
  const update = useUpdateMemoryEntry();
  const review = useReviewMemoryEntry();
  const revise = useReviseMemoryEntry();
  const [editing, setEditing] = useState(false);
  const [title, setTitle] = useState("");
  const [summary, setSummary] = useState("");
  const [body, setBody] = useState<MemoryBody>(EMPTY_BODY);
  const [reason, setReason] = useState("");
  const [conflictRevision, setConflictRevision] = useState<number | null>(null);
  const detail = query.data;
  const entry = detail?.entry;

  useEffect(() => {
    if (!entry || editing) return;
    setTitle(entry.title);
    setSummary(entry.summary);
    setBody(entry.body);
  }, [editing, entry]);

  if (query.isLoading) {
    return <div className="space-y-4 p-6"><Skeleton className="h-8 w-2/3" /><Skeleton className="h-40 w-full" /></div>;
  }
  if (query.isError || !detail || !entry?.id) {
    return (
      <div className="grid h-full place-items-center p-6 text-center">
        <div>
          <AlertCircle className="mx-auto mb-2 size-5 text-destructive" />
          <p className="font-medium">{t(($) => $.states.detail_error)}</p>
          <Button className="mt-3" variant="outline" onClick={() => query.refetch()}>
            <RefreshCw />
            {t(($) => $.actions.retry)}
          </Button>
        </div>
      </div>
    );
  }

  const save = () => {
    setConflictRevision(null);
    update.mutateAsync({
      id: entry.id,
      data: {
        expected_revision: entry.revision,
        title,
        summary,
        body,
      },
    }).then(
      () => setEditing(false),
      (error) => {
        if (error instanceof MemoryRevisionConflictError) {
          setConflictRevision(error.currentRevision);
        }
      },
    );
  };

  const reviewAction = (action: "approve" | "reject" | "retire") => {
    setConflictRevision(null);
    review.mutateAsync({
      id: entry.id,
      action,
      data: { expected_revision: entry.revision, reason },
    }).then(
      () => setReason(""),
      (error) => {
        if (error instanceof MemoryRevisionConflictError) {
          setConflictRevision(error.currentRevision);
        }
      },
    );
  };

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-4xl space-y-6 p-6">
        {conflictRevision !== null ? (
          <Alert variant="destructive">
            <AlertCircle />
            <AlertTitle>{t(($) => $.conflict.title)}</AlertTitle>
            <AlertDescription>
              {t(($) => $.conflict.description, { revision: conflictRevision })}
            </AlertDescription>
          </Alert>
        ) : null}
        {!canEdit ? (
          <Alert>
            <Shield />
            <AlertTitle>{t(($) => $.readonly.title)}</AlertTitle>
            <AlertDescription>{t(($) => $.readonly.description)}</AlertDescription>
          </Alert>
        ) : null}
        <header className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="outline">{kindLabel(t, entry.kind)}</Badge>
            <Badge variant="secondary">{statusLabel(t, entry.status)}</Badge>
            <span className="text-caption text-muted-foreground">
              {t(($) => $.list.revision, { revision: entry.revision })}
            </span>
            <div className="ml-auto flex gap-2">
              {canEdit && !editing ? (
                <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                  <Pencil />
                  {t(($) => $.actions.edit)}
                </Button>
              ) : null}
              {canEdit && entry.status !== "retired" ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    revise.mutateAsync({
                      id: entry.id,
                      data: {
                        kind: ENTRY_KINDS.includes(entry.kind as MemoryEntryKind)
                          ? (entry.kind as MemoryEntryKind)
                          : "lesson",
                        title: entry.title,
                        summary: entry.summary,
                        body: entry.body,
                      },
                    })
                  }
                >
                  <History />
                  {t(($) => $.actions.revise)}
                </Button>
              ) : null}
            </div>
          </div>
          {editing ? (
            <div className="space-y-3">
              <Input value={title} onChange={(event) => setTitle(event.target.value)} aria-label={t(($) => $.edit.title)} />
              <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} aria-label={t(($) => $.edit.summary)} />
            </div>
          ) : (
            <>
              <h2 className="text-title-lg font-semibold">{entry.title || t(($) => $.list.untitled)}</h2>
              <p className="text-body text-muted-foreground">{entry.summary}</p>
            </>
          )}
        </header>

        <GapList gaps={detail.gaps} />
        {entry.access_review_required ? (
          <Alert>
            <Shield />
            <AlertTitle>{t(($) => $.detail.access_review_title)}</AlertTitle>
            <AlertDescription>{t(($) => $.detail.access_review_description)}</AlertDescription>
          </Alert>
        ) : null}

        {editing ? <BodyEditor body={body} onChange={setBody} /> : <BodyView body={entry.body} />}

        {entry.source_links.length > 0 ? (
          <DetailSection title={t(($) => $.detail.sources)}>
            <ul className="space-y-1">
              {entry.source_links.map((link, index) => (
                <li key={`${link.url}-${index}`}>
                  <a
                    href={link.url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                  >
                    {link.label || link.url}
                    <ExternalLink className="size-3" />
                  </a>
                </li>
              ))}
            </ul>
          </DetailSection>
        ) : null}

        {editing ? (
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setEditing(false)}>{t(($) => $.actions.cancel)}</Button>
            <Button disabled={update.isPending || !title.trim()} onClick={save}>
              <Check />
              {t(($) => $.actions.save)}
            </Button>
          </div>
        ) : null}

        {canReview ? (
          <section className="space-y-3 rounded-lg border p-4">
            <h3 className="text-label font-semibold">{t(($) => $.review.title)}</h3>
            <Input value={reason} onChange={(event) => setReason(event.target.value)} placeholder={t(($) => $.review.reason_placeholder)} />
            <div className="flex flex-wrap gap-2">
              <Button size="sm" disabled={review.isPending} onClick={() => reviewAction("approve")}>
                <Check />
                {t(($) => $.actions.approve)}
              </Button>
              <Button size="sm" variant="outline" disabled={review.isPending} onClick={() => reviewAction("reject")}>
                <X />
                {t(($) => $.actions.reject)}
              </Button>
              <Button size="sm" variant="destructive" disabled={review.isPending} onClick={() => reviewAction("retire")}>
                {t(($) => $.actions.retire)}
              </Button>
            </div>
          </section>
        ) : null}

        <RevisionComparison
          entryId={entry.id}
          currentRevision={entry.revision}
          revisions={detail.events.map((event) => event.revision)}
        />

        <section className="space-y-3">
          <div className="flex items-center gap-2">
            <History className="size-4 text-muted-foreground" />
            <h3 className="text-label font-semibold">{t(($) => $.history.title)}</h3>
          </div>
          {detail.events.length === 0 ? (
            <p className="text-caption text-muted-foreground">{t(($) => $.history.empty)}</p>
          ) : (
            <ol className="space-y-2">
              {detail.events.map((event) => (
                <li key={event.id} className="rounded-lg border p-3 text-caption">
                  <div className="flex items-center gap-2">
                    <span className="font-medium">{event.action.replaceAll("_", " ")}</span>
                    <span className="text-muted-foreground">
                      {t(($) => $.list.revision, { revision: event.revision })}
                    </span>
                    <time className="ml-auto text-faint-foreground">{event.created_at}</time>
                  </div>
                  {event.reason ? <p className="mt-1 text-muted-foreground">{event.reason}</p> : null}
                </li>
              ))}
            </ol>
          )}
        </section>
      </div>
    </div>
  );
}

function RatioCard({
  title,
  ratio,
  note,
}: {
  title: string;
  ratio: MemoryRatio;
  note?: string;
}) {
  const { t } = useT("memory");
  const value = ratio.value === null ? null : `${Math.round(ratio.value * 100)}%`;
  return (
    <div className="rounded-lg border p-4">
      <p className="text-caption text-muted-foreground">{title}</p>
      <p className="mt-1 text-title-lg font-semibold">{value ?? t(($) => $.metrics.unavailable)}</p>
      <p className="mt-1 text-caption text-muted-foreground">
        {t(($) => $.metrics.ratio, {
          numerator: ratio.numerator,
          denominator: ratio.denominator,
        })}
      </p>
      {note ? <p className="mt-1 text-caption text-muted-foreground">{note}</p> : null}
    </div>
  );
}

function formatMemoryCost(
  locale: string,
  currency: string,
  value: number,
) {
  if (currency === "USD") {
    return new Intl.NumberFormat(locale, {
      style: "currency",
      currency: "USD",
    }).format(value);
  }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(value)} ${currency}`;
}

export function MetricsTab() {
  const { t } = useT("memory");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const [from, setFrom] = useState(today(-30));
  const [to, setTo] = useState(today(1));
  // The API takes RFC3339 instants; the date inputs are UTC calendar days.
  const metrics = useQuery({
    ...memoryMetricsOptions(wsId, { from: `${from}T00:00:00Z`, to: `${to}T00:00:00Z` }),
    enabled: Boolean(from && to) && from < to,
  });
  const createOutcome = useCreateMemoryOutcome();
  const [metric, setMetric] = useState("");
  const [unit, setUnit] = useState("");
  const [baseline, setBaseline] = useState("");
  const [observed, setObserved] = useState("");
  const [evidence, setEvidence] = useState("");
  const validRange = Boolean(from && to) && from < to;
  const data = metrics.data;

  const addOutcome = () => {
    createOutcome.mutateAsync({
      metric,
      unit,
      baseline: baseline ? Number(baseline) : null,
      observed: observed ? Number(observed) : null,
      window_start: new Date(`${from}T00:00:00Z`).toISOString(),
      window_end: new Date(`${to}T00:00:00Z`).toISOString(),
      evidence,
    }).then(() => {
      setMetric("");
      setUnit("");
      setBaseline("");
      setObserved("");
      setEvidence("");
    });
  };

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-6xl space-y-6 p-6">
        <div className="flex flex-wrap items-end gap-3">
          <label className="grid gap-1 text-caption text-muted-foreground">
            {t(($) => $.metrics.from)}
            <Input type="date" value={from} onChange={(event) => setFrom(event.target.value)} />
          </label>
          <label className="grid gap-1 text-caption text-muted-foreground">
            {t(($) => $.metrics.to)}
            <Input type="date" value={to} onChange={(event) => setTo(event.target.value)} />
          </label>
        </div>
        {!validRange ? (
          <Alert variant="destructive">
            <AlertCircle />
            <AlertTitle>{t(($) => $.metrics.invalid_range)}</AlertTitle>
          </Alert>
        ) : metrics.isLoading ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Skeleton className="h-32" />
            <Skeleton className="h-32" />
          </div>
        ) : metrics.isError || !data ? (
          <div className="rounded-lg border p-8 text-center">
            <p className="font-medium">{t(($) => $.states.metrics_error)}</p>
            <Button className="mt-3" variant="outline" onClick={() => metrics.refetch()}>
              <RefreshCw />
              {t(($) => $.actions.retry)}
            </Button>
          </div>
        ) : (
          <>
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <RatioCard
            title={t(($) => $.metrics.assignment_success)}
            ratio={data.assignment_success}
            note={t(($) => $.metrics.pending, { count: data.pending_assignments })}
          />
          <RatioCard title={t(($) => $.metrics.rework)} ratio={data.rework} />
          <RatioCard title={t(($) => $.metrics.knowledge_reuse)} ratio={data.knowledge_reuse} />
          <RatioCard title={t(($) => $.metrics.delivery_rate)} ratio={data.delivery_rate} />
        </div>
        <section className="space-y-3">
          <h3 className="text-title-sm font-semibold">{t(($) => $.metrics.cost_title)}</h3>
          {data.cost_per_accepted_assignment.length === 0 ? (
            <p className="text-body text-muted-foreground">{t(($) => $.metrics.unavailable)}</p>
          ) : (
            <div className="grid gap-3 sm:grid-cols-2">
              {data.cost_per_accepted_assignment.map((cost) => (
                <div key={cost.currency} className="rounded-lg border p-4">
                  <div className="flex items-center gap-2">
                    <p className="font-medium">{cost.currency}</p>
                    {cost.incomplete ? <Badge variant="outline">{t(($) => $.metrics.incomplete_spend)}</Badge> : null}
                  </div>
                  <p className="mt-2 text-title-lg font-semibold">
                    {cost.per_accepted_assignment === null
                      ? t(($) => $.metrics.unavailable)
                      : formatMemoryCost(
                          locale,
                          cost.currency,
                          cost.per_accepted_assignment,
                        )}
                  </p>
                  <p className="text-caption text-muted-foreground">
                    {t(($) => $.metrics.total, {
                      total:
                        cost.total === null
                          ? t(($) => $.metrics.unavailable)
                          : formatMemoryCost(
                              locale,
                              cost.currency,
                              cost.total,
                            ),
                    })}
                  </p>
                </div>
              ))}
            </div>
          )}
        </section>
        <section className="space-y-3">
          <h3 className="text-title-sm font-semibold">{t(($) => $.metrics.business_impact)}</h3>
          {data.business_impact.length === 0 ? (
            <p className="text-body text-muted-foreground">{t(($) => $.metrics.no_impact)}</p>
          ) : (
            <div className="space-y-2">
              {data.business_impact.map((impact) => (
                <div key={impact.id} className="rounded-lg border p-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{impact.metric}</span>
                    <Badge variant="outline">{impact.unit}</Badge>
                  </div>
                  <p className="mt-1 text-caption text-muted-foreground">
                    {impact.baseline ?? "—"} → {impact.observed ?? "—"} · {impact.window_start} – {impact.window_end}
                  </p>
                  {impact.evidence ? <p className="mt-2 text-body">{impact.evidence}</p> : null}
                </div>
              ))}
            </div>
          )}
          <div className="grid gap-3 rounded-lg border p-4 sm:grid-cols-2">
            <Input value={metric} onChange={(event) => setMetric(event.target.value)} placeholder={t(($) => $.metrics.metric_placeholder)} />
            <Input value={unit} onChange={(event) => setUnit(event.target.value)} placeholder={t(($) => $.metrics.unit_placeholder)} />
            <Input type="number" value={baseline} onChange={(event) => setBaseline(event.target.value)} placeholder={t(($) => $.metrics.baseline_placeholder)} />
            <Input type="number" value={observed} onChange={(event) => setObserved(event.target.value)} placeholder={t(($) => $.metrics.observed_placeholder)} />
            <Textarea className="sm:col-span-2" value={evidence} onChange={(event) => setEvidence(event.target.value)} placeholder={t(($) => $.metrics.evidence_placeholder)} />
            <Button className="sm:col-span-2 sm:justify-self-start" disabled={!metric.trim() || !unit.trim() || createOutcome.isPending} onClick={addOutcome}>
              <Plus />
              {t(($) => $.metrics.add_outcome)}
            </Button>
          </div>
        </section>
        <Alert>
          <Brain />
          <AlertTitle>{t(($) => $.metrics.overhead_title)}</AlertTitle>
          <AlertDescription>
            <span className="font-medium tabular-nums">
              {data.memory_processing_model_calls}
            </span>{" "}
            {t(($) => $.metrics.overhead_description)}
          </AlertDescription>
        </Alert>
          </>
        )}
      </div>
    </div>
  );
}

export function MemoryPage() {
  const { t } = useT("memory");
  const wsId = useWorkspaceId();
  const currentMember = useCurrentMember(wsId);
  const projects = useQuery(projectListOptions(wsId));
  const settings = useQuery(memorySettingsOptions(wsId));
  const [tab, setTab] = useState<MemoryTab>("review");
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const [status, setStatus] = useState("");
  const [projectId, setProjectId] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const params = useMemo(
    () => ({
      q: query || undefined,
      kind: kind || undefined,
      status: status || undefined,
      project_id: projectId || undefined,
      queue: tab === "review" ? ("review" as const) : undefined,
    }),
    [kind, projectId, query, status, tab],
  );
  const entries = useQuery({
    ...memoryEntriesOptions(wsId, params),
    enabled: tab !== "metrics" && Boolean(wsId),
  });
  const role = currentMember.role;
  const canEdit = role !== null && role !== "guest";
  const reviewRoles = settings.data?.settings.review_roles ?? ["owner", "admin"];
  const canReview = role !== null && reviewRoles.includes(role);
  const kindItems = [
    { value: "all", label: t(($) => $.filters.all_kinds) },
    ...ENTRY_KINDS.map((value) => ({ value, label: kindLabel(t, value) })),
  ];
  const statusItems = [
    { value: "all", label: t(($) => $.filters.all_statuses) },
    ...["draft", "approved", "rejected", "superseded", "retired"].map((value) => ({
      value,
      label: statusLabel(t, value),
    })),
  ];
  const projectItems = [
    { value: "all", label: t(($) => $.filters.all_projects) },
    ...(projects.data ?? []).map((project) => ({
      value: project.id,
      label: project.title,
    })),
  ];

  useEffect(() => {
    const first = entries.data?.entries[0]?.id ?? null;
    if (!selectedId || !entries.data?.entries.some((entry) => entry.id === selectedId)) {
      setSelectedId(first);
    }
  }, [entries.data, selectedId]);

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader>
        <Brain className="size-4 text-muted-foreground" />
        <h1 className="font-medium">{t(($) => $.title)}</h1>
      </PageHeader>
      <Tabs
        value={tab}
        className="min-h-0 flex-1 gap-0"
        onValueChange={(value) => setTab(value as MemoryTab)}
      >
        <div className={cn("flex shrink-0 flex-wrap items-center gap-3 border-b py-2", PAGE_GUTTER)}>
          <TabsList>
            <TabsTrigger value="review">{t(($) => $.tabs.review)}</TabsTrigger>
            <TabsTrigger value="knowledge">{t(($) => $.tabs.knowledge)}</TabsTrigger>
            <TabsTrigger value="metrics">{t(($) => $.tabs.metrics)}</TabsTrigger>
          </TabsList>
          {tab !== "metrics" ? (
            <>
              <label className="relative min-w-48 flex-1 sm:max-w-sm">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input className="pl-8" value={query} onChange={(event) => setQuery(event.target.value)} placeholder={t(($) => $.filters.search)} />
              </label>
              <Select
                items={kindItems}
                value={kind || "all"}
                onValueChange={(value) => setKind(value === "all" ? "" : (value ?? ""))}
              >
                <SelectTrigger size="sm" aria-label={t(($) => $.filters.kind)}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  {kindItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                items={statusItems}
                value={status || "all"}
                onValueChange={(value) => setStatus(value === "all" ? "" : (value ?? ""))}
              >
                <SelectTrigger size="sm" aria-label={t(($) => $.filters.status)}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  {statusItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                items={projectItems}
                value={projectId || "all"}
                onValueChange={(value) => setProjectId(value === "all" ? "" : (value ?? ""))}
              >
                <SelectTrigger size="sm" aria-label={t(($) => $.filters.project)}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  {projectItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </>
          ) : null}
        </div>
        <TabsContent value="review" className="min-h-0">
          <MemoryEntriesBody
            entries={entries}
            selectedId={selectedId}
            onSelect={setSelectedId}
            canEdit={canEdit}
            canReview={canReview}
          />
        </TabsContent>
        <TabsContent value="knowledge" className="min-h-0">
          <MemoryEntriesBody
            entries={entries}
            selectedId={selectedId}
            onSelect={setSelectedId}
            canEdit={canEdit}
            canReview={canReview}
          />
        </TabsContent>
        <TabsContent value="metrics" className="min-h-0"><MetricsTab /></TabsContent>
      </Tabs>
    </div>
  );
}

export function MemoryEntriesBody({
  entries,
  selectedId,
  onSelect,
  canEdit,
  canReview,
}: {
  entries: UseQueryResult<ListMemoryEntriesResponse, Error>;
  selectedId: string | null;
  onSelect: (id: string | null) => void;
  canEdit: boolean;
  canReview: boolean;
}) {
  const { t } = useT("memory");
  if (entries.isLoading) {
    return <div className="grid h-full grid-cols-[minmax(16rem,22rem)_1fr]"><div className="space-y-3 border-r p-4"><Skeleton className="h-20" /><Skeleton className="h-20" /></div><div className="p-6"><Skeleton className="h-48" /></div></div>;
  }
  if (entries.isError) {
    return (
      <div className="grid h-full place-items-center text-center">
        <div>
          <AlertCircle className="mx-auto mb-2 size-5 text-destructive" />
          <p className="font-medium">{t(($) => $.states.list_error)}</p>
          <Button className="mt-3" variant="outline" onClick={() => entries.refetch()}><RefreshCw />{t(($) => $.actions.retry)}</Button>
        </div>
      </div>
    );
  }
  if (!entries.data || entries.data.entries.length === 0) {
    return (
      <div className="grid h-full place-items-center p-8 text-center">
        <div className="max-w-sm">
          <Brain className="mx-auto mb-3 size-8 text-faint-foreground" />
          <h2 className="font-semibold">{t(($) => $.states.empty_title)}</h2>
          <p className="mt-1 text-body text-muted-foreground">{t(($) => $.states.empty_description)}</p>
        </div>
      </div>
    );
  }
  return (
    <div className="grid h-full min-h-0 grid-cols-1 md:grid-cols-[minmax(18rem,23rem)_1fr]">
      <aside className="min-h-0 border-r">
        <EntryList entries={entries.data.entries} selectedId={selectedId} onSelect={onSelect} />
      </aside>
      <main className="min-h-0">
        {selectedId ? <EntryDetail entryId={selectedId} canEdit={canEdit} canReview={canReview} /> : null}
      </main>
    </div>
  );
}
