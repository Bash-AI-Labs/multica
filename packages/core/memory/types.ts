export type MemoryEntryKind =
  | "decision"
  | "research"
  | "procedure"
  | "lesson"
  | "architecture";

export type MemoryEntryStatus =
  | "draft"
  | "approved"
  | "rejected"
  | "superseded"
  | "retired";

export type MemoryActorType = "user" | "agent" | string;

export interface MemoryLink {
  kind: string;
  url: string;
  label: string;
}

export interface MemoryAlternative {
  option: string;
  rejected_because: string;
}

export interface MemoryBody {
  problem: {
    goal: string;
    constraints: string;
  };
  decision: {
    choice: string;
    rationale: string;
    alternatives: MemoryAlternative[];
  };
  implementation: {
    summary: string;
    links: MemoryLink[];
  };
  failure: {
    symptom: string;
    cause: string;
    remedy: string;
    risks: string;
  };
  procedure: {
    steps: string[];
    applicability: string;
    evaluation_criteria: string;
    test_results: string;
  };
  outcome: {
    observed: string;
    evidence: string;
    observed_at: string | null;
  };
}

export interface MemoryEntrySummary {
  id: string;
  kind: MemoryEntryKind | string;
  title: string;
  summary: string;
  status: MemoryEntryStatus | string;
  revision: number;
  project_id: string | null;
  access_review_required: boolean;
  source_issue_ids: string[];
  supersedes_id: string | null;
  superseded_by_id: string | null;
  conflicts_with_ids: string[];
  created_by_type: MemoryActorType;
  created_by_id: string;
  reviewed_by: string | null;
  approved_at: string | null;
  updated_at: string;
}

export interface MemoryEntry extends MemoryEntrySummary {
  body: MemoryBody;
  source_capture_ids: string[];
  source_links: MemoryLink[];
  review_reason: string | null;
  created_at: string;
}

export interface MemoryEntryEvent {
  id: string;
  entry_id: string;
  revision: number;
  action: string;
  snapshot: MemoryEntry;
  actor_type: MemoryActorType;
  actor_id: string;
  reason: string | null;
  created_at: string;
}

export interface MemoryGap {
  code: string;
  detail?: string;
}

export interface ListMemoryEntriesParams {
  status?: string;
  kind?: string;
  project_id?: string;
  q?: string;
  queue?: "review";
  limit?: number;
  offset?: number;
}

export interface ListMemoryEntriesResponse {
  entries: MemoryEntrySummary[];
  total: number;
}

export interface MemoryEntryDetailResponse {
  entry: MemoryEntry;
  events: MemoryEntryEvent[];
  delivery_count: number;
  citation_count: number;
  gaps: MemoryGap[];
}

export interface MemoryRevisionResponse {
  revision: number;
  snapshot: MemoryEntry;
}

export interface CreateMemoryEntryRequest {
  kind: MemoryEntryKind;
  title: string;
  summary: string;
  body?: Partial<MemoryBody>;
  project_id?: string | null;
  source_capture_ids?: string[];
  source_issue_ids?: string[];
  source_links?: MemoryLink[];
  from_capture_id?: string;
}

export interface UpdateMemoryEntryRequest {
  expected_revision: number;
  kind?: MemoryEntryKind;
  title?: string;
  summary?: string;
  body?: MemoryBody;
  project_id?: string | null;
  source_capture_ids?: string[];
  source_issue_ids?: string[];
  source_links?: MemoryLink[];
  conflicts_with_ids?: string[];
}

export interface ReviewMemoryEntryRequest {
  expected_revision: number;
  reason: string;
}

export interface ReviseMemoryEntryRequest {
  kind?: MemoryEntryKind;
  title?: string;
  summary?: string;
  body?: MemoryBody;
}

export interface MemoryEntryResponse {
  entry: MemoryEntry;
}

export interface MemorySearchResult {
  entry: MemoryEntrySummary;
  score: number;
  explanation: string;
  snippet: string;
}

export interface MemorySearchResponse {
  results: MemorySearchResult[];
}

export interface MemoryMoney {
  currency: string;
  ticks: number | null;
  status: string;
}

export interface MemoryCredits {
  currency: string;
  micros: number;
}

export interface MemoryCapture {
  id: string;
  task_id: string;
  issue_id: string | null;
  project_id: string | null;
  agent_id: string | null;
  assignment_id: string;
  parent_task_id: string | null;
  attempt: number;
  resolution_cycle: number;
  outcome: string | null;
  failure_reason: string | null;
  started_at: string | null;
  finished_at: string | null;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost: MemoryMoney;
  credits: MemoryCredits | null;
  cost_usd_ticks: number | null;
  credits_micros: number | null;
  cost_status: string;
  closeout: MemoryBody;
  human_edited_fields: string[];
  revision: number;
  created_at: string;
  updated_at: string;
  gaps: MemoryGap[];
}

export interface MemoryDelivery {
  entry_id: string;
  entry_revision: number;
  title: string;
  rank: number;
  explanation: string;
}

export interface MemoryCitation {
  entry_id: string;
  entry_revision: number;
  note: string;
}

export interface MemoryIssueAttempt extends MemoryCapture {
  deliveries: MemoryDelivery[];
  citations: MemoryCitation[];
}

export interface MemoryIssueAssignment {
  assignment_id: string;
  resolution_cycle: number;
  attempts: MemoryIssueAttempt[];
}

export interface IssueMemoryResponse {
  assignments: MemoryIssueAssignment[];
  related_entries: MemoryEntrySummary[];
  gaps: MemoryGap[];
}

export interface UpdateMemoryCaptureRequest {
  expected_revision: number;
  closeout: MemoryBody;
}

export interface MemoryRatio {
  numerator: number;
  denominator: number;
  value: number | null;
}

export interface MemoryCostMetric {
  currency: string;
  total: number | null;
  per_accepted_assignment: number | null;
  accepted_assignments: number;
  incomplete: boolean;
}

export interface MemoryBusinessImpact {
  id: string;
  entry_id: string | null;
  issue_id: string | null;
  project_id: string | null;
  metric: string;
  unit: string;
  baseline: number | null;
  observed: number | null;
  window_start: string;
  window_end: string;
  evidence: string;
  actor_type: MemoryActorType;
  actor_id: string;
  created_at: string;
}

export interface MemoryMetrics {
  from: string;
  to: string;
  assignment_success: MemoryRatio;
  pending_assignments: number;
  rework: MemoryRatio;
  cost_per_accepted_assignment: MemoryCostMetric[];
  knowledge_reuse: MemoryRatio;
  delivery_rate: MemoryRatio;
  business_impact: MemoryBusinessImpact[];
  memory_processing_overhead: MemoryMoney[];
  memory_processing_model_calls: number;
}

export interface MemoryMetricsParams {
  from: string;
  to: string;
  project_id?: string;
}

export interface CreateMemoryOutcomeRequest {
  entry_id?: string | null;
  issue_id?: string | null;
  project_id?: string | null;
  metric: string;
  unit: string;
  baseline?: number | null;
  observed?: number | null;
  window_start: string;
  window_end: string;
  evidence: string;
}

export interface MemoryOutcomesResponse {
  outcomes: MemoryBusinessImpact[];
}

export interface MemorySettings {
  capture_enabled: boolean;
  capture_enabled_at: string | null;
  retrieval_enabled: boolean;
  retrieval_max_results: number;
  retrieval_max_tokens: number;
  retrieval_timeout_ms: number;
  retention_days: number | null;
  review_roles: string[];
}

export interface MemoryHealth {
  last_sweep_at: string | null;
  last_error: string | null;
  pending_failures: number;
  gave_up: number;
}

export interface MemorySettingsResponse {
  settings: MemorySettings;
  health: MemoryHealth;
}

export type UpdateMemorySettingsRequest = Partial<
  Pick<
    MemorySettings,
    | "capture_enabled"
    | "retrieval_enabled"
    | "retrieval_max_results"
    | "retrieval_max_tokens"
    | "retrieval_timeout_ms"
    | "retention_days"
    | "review_roles"
  >
>;

export interface MemoryReconcileResponse {
  queued: boolean;
}

export interface MemoryImportRequest {
  from: string;
  to: string;
  project_id?: string;
}

export interface MemoryImportPreviewResponse {
  tasks: number;
  issues: number;
  already_captured: number;
}

export interface MemoryImportResponse {
  imported: number;
  skipped: number;
  checkpoint: string;
}
