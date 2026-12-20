package migrations

// Fork-only tables from 051_integrations, already applied in production. Their
// CASCADE / SET NULL keys still clean up after upstream's in-code deletes.
func init() {
	legacyForeignKeys = append(legacyForeignKeys,
		"external_issue_link(issue_id) -> issue CASCADE",
		"external_issue_link(workspace_id) -> workspace CASCADE",
		"workspace_integration(default_agent_id) -> agent SET NULL",
		"workspace_integration(workspace_id) -> workspace CASCADE",
	)
}
