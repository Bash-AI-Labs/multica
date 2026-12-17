# Organizational memory implementation note

Baseline: `1e1ddb61b`.

Organizational memory is workspace-owned, default-off, and implemented without
model calls. It stores factual run captures separately from human-reviewed
knowledge entries. It never stores raw prompts, transcripts, private reasoning,
unfiltered logs, or secrets.

## Lifecycle map

| Stage | Existing path and symbols | Memory integration |
| --- | --- | --- |
| Enqueue | `internal/service/issue.go:maybeEnqueueOnAssign`; `internal/service/task.go:EnqueueTaskForIssue*` | Reused unchanged. Retry/rerun lineage and `attempt` determine `assignment_id`. |
| Claim | `internal/service/task.go:ClaimTask` / `claimTask`; `internal/handler/daemon.go:buildClaimedTaskResponse` | Extended at the shared response builder. Approved, accessible entries are ranked, access is rechecked, deliveries are logged, and `memory_context` is returned. |
| Daemon prompt | `internal/handler/agent.go:AgentTaskResponse`; `internal/daemon/types.go:Task`; `internal/daemon/prompt.go:perTurnContextBlocks` | Extended with `memory_context`, rendered after the cached prefix as quoted untrusted reference material. |
| Terminal run | `CompleteTaskWithTransition`, `failTaskWithTransition`, `CancelTaskWithResult` | Reused unchanged. Capture is intentionally outside terminal transactions. |
| Usage | `task_usage`; `ReportTaskUsage` | Extended by the reconciler, including late corrections and separate USD ticks/credit micros. |
| Issue resolution | `internal/handler/issue.go:UpdateIssue`; `activity_log`; `issuestatus.Effective` | Reused for assignment evaluation and resolution-cycle evidence. |
| Reconciliation | `cmd/server/runtime_sweeper.go` pattern | Added `cmd/server/memory_sweeper.go`, every 30 seconds, plus `POST /api/memory/reconcile`. |
| Cleanup | workspace deletion graph, issue deletion transaction, account deletion cleanup | Extended for every memory table. Deleted issues remove captures/deliveries/citations and flag derived entries for access review. |

Two attempts on one issue produce two `memory_capture` rows. Retry lineage puts
both under one `assignment_id`; each row retains its own `attempt`. Closing the
issue affects assignment evaluation, not the factual run outcome. A new agent
first receives reviewed context in `buildClaimedTaskResponse`. The regression
fixture is `internal/handler/memory_scenario_test.go`.

## Transaction boundaries and events

- Task completion, failure, cancellation, and retry creation retain their
  existing atomic boundaries.
- Capture runs later and is idempotent on `(workspace_id, task_id)`. A sweeper
  outage delays memory but never blocks task completion.
- Entry writes and their `knowledge_entry_event` audit snapshots commit in one
  transaction. Revision-checked writes return `409 revision_conflict`.
- Existing task events remain `task:completed`, `task:failed`, and
  `task:cancelled`. Memory writes broadcast `memory:changed` with
  `{entity:"entry"|"capture"|"settings", id}`.

## Storage

Reused: `workspace.settings`, `agent_task_queue`, `task_usage`, `issue`,
`activity_log`, project membership, task-token authentication, the event bus,
and PostgreSQL full-text search.

Extended: claim payloads, daemon prompt rendering, deletion manifests, issue
deletion, account deletion, and workspace teardown.

Added: `memory_capture`, `memory_capture_failure`, `knowledge_entry`,
`knowledge_entry_event`, `knowledge_delivery`, `knowledge_citation`,
`knowledge_outcome`, `memory_claim_retrieval`, and
`memory_import_checkpoint`, plus `memory_sweep_state` for operator health.

## Operations and privacy

Retrieval and capture default off. To roll back, first disable
`retrieval_enabled`, then `capture_enabled`. Let the sweeper finish any current
round; no new capture jobs are enqueued, and authorized history remains
available for review. Retention removes expired closeout payloads while keeping
permitted factual and audit metadata.

Access is computed at read and dispatch time from the intersection of all source
permissions. Entries with deleted or inaccessible sources are excluded until a
reviewer clears them by approving again. Revocation cannot retract context
already sent to an external runtime; operators must rotate or terminate that
runtime under their normal incident procedure.

## Limits

Initial retrieval uses PostgreSQL text search and deterministic ranking. There
is no vector database or model-generated summary. Text is capped and secret
redacted. Retrieval timeout or authorization uncertainty never blocks an
ordinary claim; the claim continues without memory.

## Using memory from agents and the CLI

Agents can search and read approved entries, cite what they used, submit a
structured closeout, propose or revise a draft, and record an observed outcome.
Inside a daemon task, `memory closeout` and `memory cite` default `--task` from
`MULTICA_TASK_ID`. Agents cannot approve or reject entries through the CLI,
MCP, or task-token REST calls.

### Engineering fix

```bash
multica memory search "duplicate retry" --issue "$ISSUE_ID" --output json
multica memory cite "$ENTRY_ID" --note "Used the prior idempotency-key correction"
multica memory closeout \
  --goal "Prevent duplicate jobs after a timeout" \
  --decision "Reuse one idempotency key across retries" \
  --failure-cause "Each retry generated a new key" \
  --failure-remedy "Persist the key before dispatch" \
  --procedure-step "Trigger a timeout after dispatch" \
  --procedure-step "Replay with the same key" \
  --test-results "The replay created no duplicate job"
multica memory propose --kind lesson --title "Keep retry keys stable" \
  --summary "Persist one key before dispatch and verify by replay" \
  --from-capture "$CAPTURE_ID"
```

### Product experiment

```bash
multica memory propose --kind research --title "Shorter onboarding experiment" \
  --summary "Compare completion rate for the shorter flow" \
  --body-file ./experiment-memory.json
multica memory outcome --metric completion_rate --unit percent \
  --baseline 42 --observed 51 \
  --window-start 2026-04-01T00:00:00Z \
  --window-end 2026-04-15T00:00:00Z \
  --evidence "Experiment dashboard cohort A" \
  --entry "$ENTRY_ID" --issue "$ISSUE_ID"
```

The outcome records the supplied measurement and evidence; it does not claim
that a citation caused the change.

### Operations procedure

```bash
multica memory search "restore queue consumer" --project "$PROJECT_ID"
multica memory cite "$ENTRY_ID" --note "Followed the reviewed recovery procedure"
multica memory closeout --file ./operations-closeout.json
multica memory revise "$ENTRY_ID" \
  --title "Queue consumer recovery with replay check" \
  --body-file ./revised-procedure.json
```

The JSON closeout/body shape supports `problem`, `decision`, `implementation`,
`failure`, `procedure`, and `outcome` sections. An assignment does not need a
pull request or other GitHub artifact to submit a closeout or citation.
