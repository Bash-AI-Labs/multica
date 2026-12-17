CREATE TABLE memory_sweep_state (
    workspace_id UUID PRIMARY KEY,
    last_sweep_at TIMESTAMPTZ,
    last_error TEXT
);
