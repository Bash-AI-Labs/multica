CREATE TABLE memory_capture (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    task_id UUID NOT NULL,
    issue_id UUID,
    project_id UUID,
    agent_id UUID,
    assignment_id UUID NOT NULL,
    parent_task_id UUID,
    attempt INT NOT NULL DEFAULT 1,
    resolution_cycle INT NOT NULL DEFAULT 1,
    outcome TEXT CHECK (outcome IS NULL OR outcome IN ('completed', 'failed', 'cancelled')),
    failure_reason TEXT,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    cache_write_tokens BIGINT NOT NULL DEFAULT 0,
    cost_usd_ticks BIGINT,
    credits_micros BIGINT,
    cost_status TEXT NOT NULL DEFAULT 'unavailable'
        CHECK (cost_status IN ('billed', 'partial', 'unavailable')),
    usage_synced_at TIMESTAMPTZ,
    closeout JSONB,
    human_edited_fields TEXT[] NOT NULL DEFAULT '{}',
    closeout_updated_by_type TEXT,
    closeout_updated_by_id UUID,
    closeout_updated_at TIMESTAMPTZ,
    revision INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, task_id)
);
CREATE TABLE memory_capture_failure (
    workspace_id UUID NOT NULL,
    task_id UUID NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_attempt_at TIMESTAMPTZ,
    gave_up BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (workspace_id, task_id)
);

CREATE TABLE knowledge_entry (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    project_id UUID,
    kind TEXT NOT NULL CHECK (kind IN ('decision', 'research', 'procedure', 'lesson', 'architecture')),
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    body JSONB NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'approved', 'rejected', 'superseded', 'retired')),
    revision INT NOT NULL DEFAULT 1,
    access_review_required BOOLEAN NOT NULL DEFAULT FALSE,
    access_review_reason TEXT,
    source_capture_ids UUID[] NOT NULL DEFAULT '{}',
    source_issue_ids UUID[] NOT NULL DEFAULT '{}',
    source_links JSONB NOT NULL DEFAULT '[]',
    supersedes_id UUID,
    superseded_by_id UUID,
    conflicts_with_ids UUID[] NOT NULL DEFAULT '{}',
    created_by_type TEXT NOT NULL CHECK (created_by_type IN ('member', 'agent', 'system')),
    created_by_id UUID,
    reviewed_by UUID,
    reviewed_at TIMESTAMPTZ,
    review_reason TEXT,
    approved_at TIMESTAMPTZ,
    search_vector TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', coalesce(title, '')), 'A') ||
        setweight(to_tsvector('simple', coalesce(summary, '')), 'B') ||
        setweight(to_tsvector('simple', coalesce(body::text, '')), 'C')
    ) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE knowledge_entry_event (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    revision INT NOT NULL,
    action TEXT NOT NULL CHECK (action IN (
        'created', 'edited', 'approved', 'rejected', 'superseded', 'retired',
        'revised', 'access_flagged', 'access_cleared'
    )),
    snapshot JSONB NOT NULL,
    actor_type TEXT NOT NULL,
    actor_id UUID,
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE knowledge_delivery (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    task_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    entry_revision INT NOT NULL,
    rank INT NOT NULL,
    score DOUBLE PRECISION NOT NULL,
    explanation TEXT NOT NULL,
    delivered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, entry_id)
);

CREATE TABLE knowledge_citation (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    task_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    entry_revision INT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL,
    actor_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, entry_id)
);

CREATE TABLE knowledge_outcome (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    entry_id UUID,
    issue_id UUID,
    project_id UUID,
    metric TEXT NOT NULL,
    unit TEXT NOT NULL,
    baseline NUMERIC,
    observed NUMERIC,
    window_start TIMESTAMPTZ,
    window_end TIMESTAMPTZ,
    evidence TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL,
    actor_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE memory_claim_retrieval (
    workspace_id UUID NOT NULL,
    task_id UUID NOT NULL,
    enabled BOOLEAN NOT NULL,
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    result_count INT NOT NULL DEFAULT 0,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    error TEXT,
    PRIMARY KEY (workspace_id, task_id)
);

CREATE TABLE memory_import_checkpoint (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    range_start TIMESTAMPTZ NOT NULL,
    range_end TIMESTAMPTZ NOT NULL,
    project_id UUID,
    last_task_id UUID,
    imported INT NOT NULL DEFAULT 0,
    skipped INT NOT NULL DEFAULT 0,
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
