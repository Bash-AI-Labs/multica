CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_knowledge_entry_source_issues ON knowledge_entry USING GIN(source_issue_ids);
