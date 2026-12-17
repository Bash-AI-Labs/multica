CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_knowledge_entry_search ON knowledge_entry USING GIN(search_vector);
