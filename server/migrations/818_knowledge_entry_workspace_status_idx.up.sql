CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_knowledge_entry_workspace_status ON knowledge_entry(workspace_id, status, updated_at DESC);
