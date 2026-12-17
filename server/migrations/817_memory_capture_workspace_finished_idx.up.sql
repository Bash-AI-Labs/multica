CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_memory_capture_workspace_finished ON memory_capture(workspace_id, finished_at DESC);
