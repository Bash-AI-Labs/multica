package migrations

// Fork-only tables from 051_integrations, already applied in production. Their
// CASCADE / SET NULL keys still clean up after upstream's in-code deletes.
var forkForeignKeys = []string{
	"external_issue_link(issue_id) -> issue",
	"external_issue_link(workspace_id) -> workspace",
	"workspace_integration(default_agent_id) -> agent",
	"workspace_integration(workspace_id) -> workspace",
}
