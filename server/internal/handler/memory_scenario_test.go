package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectaccess"
)

func TestOrganizationalMemoryLifecycleAndSixMonthScenario(t *testing.T) {
	if testPool == nil {
		t.Skip("database not available")
	}
	ctx := t.Context()
	now := time.Date(2026, 1, 2, 0, 5, 0, 0, time.UTC)
	testHandler.MemoryService.Now = func() time.Time { return now }
	t.Cleanup(func() {
		testHandler.MemoryBeforeRender = nil
		testHandler.MemoryService.Now = time.Now
	})

	type fixture struct {
		workspace pgtype.UUID
		user      pgtype.UUID
		agent     pgtype.UUID
		issue     pgtype.UUID
		firstTask pgtype.UUID
		retryTask pgtype.UUID
	}
	createFixture := func(label string, retrieval bool) fixture {
		t.Helper()
		var f fixture
		email := fmt.Sprintf("memory-%s-%d@example.com", label, time.Now().UnixNano())
		slug := fmt.Sprintf("memory-%s-%d", label, time.Now().UnixNano())
		settings := fmt.Sprintf(`{"memory":{"capture_enabled":true,"capture_enabled_at":"%s","retrieval_enabled":%t,"retrieval_max_results":3,"retrieval_max_tokens":1200,"retrieval_timeout_ms":800,"review_roles":["owner","admin"]}}`, now.Add(-time.Hour).Format(time.RFC3339), retrieval)
		if err := testPool.QueryRow(ctx, `INSERT INTO "user"(name,email) VALUES ($1,$2) RETURNING id`, label, email).Scan(&f.user); err != nil {
			t.Fatal(err)
		}
		if err := testPool.QueryRow(ctx, `INSERT INTO workspace(name,slug,settings,issue_prefix) VALUES ($1,$2,$3,'MEM') RETURNING id`, label, slug, settings).Scan(&f.workspace); err != nil {
			t.Fatal(err)
		}
		if _, err := testPool.Exec(ctx, `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'owner')`, f.workspace, f.user); err != nil {
			t.Fatal(err)
		}
		if err := testPool.QueryRow(ctx, `
			INSERT INTO agent(workspace_id,name,runtime_mode,runtime_config,owner_id)
			VALUES ($1,$2,'local','{}',$3) RETURNING id
		`, f.workspace, label+" agent", f.user).Scan(&f.agent); err != nil {
			t.Fatal(err)
		}
		if err := testPool.QueryRow(ctx, `
			INSERT INTO issue(workspace_id,title,description,status,priority,creator_type,creator_id,number,position)
			VALUES ($1,'Daily import uses UTC cutoff','Prevent duplicate records around midnight','in_progress','none','member',$2,1,1)
			RETURNING id
		`, f.workspace, f.user).Scan(&f.issue); err != nil {
			t.Fatal(err)
		}
		if err := testPool.QueryRow(ctx, `
			INSERT INTO agent_task_queue
			  (agent_id,issue_id,status,started_at,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id,created_at)
			VALUES ($1,$2,'failed',$3,$4,1,2,$5,$5,$3) RETURNING id
		`, f.agent, f.issue, now.Add(-40*time.Minute), now.Add(-30*time.Minute), f.user).Scan(&f.firstTask); err != nil {
			t.Fatal(err)
		}
		if err := testPool.QueryRow(ctx, `
			INSERT INTO agent_task_queue
			  (agent_id,issue_id,status,started_at,completed_at,attempt,max_attempts,retry_of_task_id,parent_task_id,originator_user_id,accountable_user_id,created_at)
			VALUES ($1,$2,'completed',$3,$4,2,2,$5,$5,$6,$6,$3) RETURNING id
		`, f.agent, f.issue, now.Add(-25*time.Minute), now.Add(-15*time.Minute), f.firstTask, f.user).Scan(&f.retryTask); err != nil {
			t.Fatal(err)
		}
		_, _ = testPool.Exec(ctx, `
			INSERT INTO task_usage(task_id,provider,model,input_tokens,output_tokens,cost_usd_ticks,updated_at)
			VALUES ($1,'test','ops',10,10,20000000000,$3),($2,'test','ops',10,10,30000000000,$3)
		`, f.firstTask, f.retryTask, now)
		t.Cleanup(func() {
			_, _ = testPool.Exec(context.Background(), `DELETE FROM knowledge_entry_event WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM knowledge_delivery WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM knowledge_citation WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM knowledge_outcome WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM memory_claim_retrieval WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM memory_capture_failure WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM memory_capture WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM knowledge_entry WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM memory_import_checkpoint WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM memory_sweep_state WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM project_member WHERE workspace_id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM workspace WHERE id=$1`, f.workspace)
			_, _ = testPool.Exec(context.Background(), `DELETE FROM "user" WHERE id=$1`, f.user)
		})
		return f
	}

	a := createFixture("workspace-a", true)
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			_, _ = testHandler.MemoryService.ReconcileWorkspace(ctx, a.workspace, false, nil, nil, pgtype.UUID{})
		}()
	}
	wg.Wait()
	var captures, assignments int
	if err := testPool.QueryRow(ctx, `
		SELECT count(*),count(DISTINCT assignment_id) FROM memory_capture WHERE workspace_id=$1
	`, a.workspace).Scan(&captures, &assignments); err != nil {
		t.Fatal(err)
	}
	if captures != 2 || assignments != 1 {
		t.Fatalf("captures=%d assignments=%d, want two attempts in one assignment", captures, assignments)
	}
	var attempts []int32
	rows, _ := testPool.Query(ctx, `SELECT attempt FROM memory_capture WHERE workspace_id=$1 ORDER BY attempt`, a.workspace)
	for rows.Next() {
		var attempt int32
		_ = rows.Scan(&attempt)
		attempts = append(attempts, attempt)
	}
	rows.Close()
	if fmt.Sprint(attempts) != "[1 2]" {
		t.Fatalf("attempts=%v", attempts)
	}
	historyReq := httptest.NewRequest(http.MethodGet, "/", nil)
	historyReq.Header.Set("X-Workspace-ID", uuidToString(a.workspace))
	historyReq.Header.Set("X-User-ID", uuidToString(a.user))
	historyReq = withURLParam(historyReq, "id", uuidToString(a.issue))
	historyRec := httptest.NewRecorder()
	testHandler.GetIssueMemory(historyRec, historyReq)
	if historyRec.Code != http.StatusOK {
		t.Fatalf("issue memory history status=%d body=%s", historyRec.Code, historyRec.Body.String())
	}
	var history struct {
		Assignments []struct {
			Attempts []map[string]any `json:"attempts"`
		} `json:"assignments"`
	}
	_ = json.Unmarshal(historyRec.Body.Bytes(), &history)
	if len(history.Assignments) != 1 || len(history.Assignments[0].Attempts) != 2 {
		t.Fatalf("issue memory history=%s, want one assignment with two attempts", historyRec.Body.String())
	}
	if _, err := testPool.Exec(ctx, `UPDATE issue SET status='done' WHERE id=$1`, a.issue); err != nil {
		t.Fatal(err)
	}

	var firstCapture pgtype.UUID
	if err := testPool.QueryRow(ctx, `SELECT id FROM memory_capture WHERE task_id=$1`, a.firstTask).Scan(&firstCapture); err != nil {
		t.Fatal(err)
	}
	var approvedEntry pgtype.UUID
	body := `{
	  "problem":{"goal":"prevent duplicate daily imports","constraints":"midnight boundary"},
	  "decision":{"choice":"use a UTC cutoff","rationale":"one canonical day boundary","alternatives":[{"option":"local dates","rejected_because":"duplicated records around midnight"}]},
	  "failure":{"symptom":"duplicate rows","cause":"local dates crossed two UTC days","remedy":"UTC cutoff plus replay check","risks":"timezone assumptions"},
	  "procedure":{"steps":["apply UTC cutoff","replay the same window"],"evaluation_criteria":"zero duplicate records","test_results":"replay produced zero duplicates"},
	  "outcome":{"observed":"duplicate import corrected","evidence":"replay test passed","observed_at":"2026-01-02T00:00:00Z"}
	}`
	if err := testPool.QueryRow(ctx, `
		INSERT INTO knowledge_entry
		  (workspace_id,kind,title,summary,body,status,source_capture_ids,source_issue_ids,source_links,
		   created_by_type,created_by_id)
		VALUES ($1,'decision','UTC cutoff for daily import',
		        'Use UTC cutoff and replay-check; local dates were rejected after midnight duplicates.',
		        $2,'draft',ARRAY[$3]::uuid[],ARRAY[$4]::uuid[],
		        '[{"kind":"run","url":"https://example.invalid/runs/utc-replay","label":"UTC replay source"}]',
		        'member',$5)
		RETURNING id
	`, a.workspace, body, firstCapture, a.issue, a.user).Scan(&approvedEntry); err != nil {
		t.Fatal(err)
	}
	approveReq := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"expected_revision":1,"reason":"UTC boundary and replay verified"}`))
	approveReq.Header.Set("X-Workspace-ID", uuidToString(a.workspace))
	approveReq.Header.Set("X-User-ID", uuidToString(a.user))
	approveReq = withURLParams(approveReq, "id", uuidToString(approvedEntry), "action", "approve")
	approveRec := httptest.NewRecorder()
	testHandler.ReviewMemoryEntry(approveRec, approveReq)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve scenario entry status=%d body=%s", approveRec.Code, approveRec.Body.String())
	}

	now = now.AddDate(0, 6, 0)
	var newTask pgtype.UUID
	if err := testPool.QueryRow(ctx, `
		INSERT INTO agent_task_queue
		  (agent_id,issue_id,status,attempt,max_attempts,originator_user_id,accountable_user_id,created_at,completed_at)
		VALUES ($1,$2,'completed',1,1,$3,$3,$4,$4) RETURNING id
	`, a.agent, a.issue, a.user, now).Scan(&newTask); err != nil {
		t.Fatal(err)
	}
	task, _ := testHandler.Queries.GetAgentTask(ctx, newTask)
	agent, _ := testHandler.Queries.GetAgent(ctx, a.agent)
	contextText, memoryPlan := testHandler.buildMemoryContext(ctx, task, agent, a.workspace)
	for _, want := range []string{"UTC cutoff", "local dates", "duplicate rows", "replay produced zero duplicates", "UTC replay source", uuidToString(approvedEntry)} {
		if !strings.Contains(contextText, want) {
			t.Fatalf("claim memory context missing %q:\n%s", want, contextText)
		}
	}
	var deliveries int
	_ = testPool.QueryRow(ctx, `SELECT count(*) FROM knowledge_delivery WHERE task_id=$1`, newTask).Scan(&deliveries)
	if deliveries != 0 {
		t.Fatalf("delivery persisted before claim finalization")
	}
	testHandler.persistClaimMemory(ctx, memoryPlan)
	_, duplicatePlan := testHandler.buildMemoryContext(ctx, task, agent, a.workspace)
	testHandler.persistClaimMemory(ctx, duplicatePlan)
	_ = testPool.QueryRow(ctx, `SELECT count(*) FROM knowledge_delivery WHERE task_id=$1`, newTask).Scan(&deliveries)
	if deliveries != 1 {
		t.Fatalf("duplicate retrieval logged %d deliveries, want 1", deliveries)
	}

	var replacement pgtype.UUID
	if err := testPool.QueryRow(ctx, `
		INSERT INTO knowledge_entry
		  (workspace_id,kind,title,summary,body,status,source_issue_ids,source_links,
		   supersedes_id,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
		VALUES ($1,'procedure','UTC cutoff v2','Use UTC cutoff v2 with replay check',$2,'approved',
		        ARRAY[$3]::uuid[],'[{"kind":"doc","url":"https://example.invalid/utc-v2","label":"v2 source"}]',
		        $4,'member',$5,$5,$6,$6) RETURNING id
	`, a.workspace, body, a.issue, approvedEntry, a.user, now).Scan(&replacement); err != nil {
		t.Fatal(err)
	}
	_, _ = testPool.Exec(ctx, `UPDATE knowledge_entry SET status='superseded',superseded_by_id=$1 WHERE id=$2`, replacement, approvedEntry)
	var supersedeTask pgtype.UUID
	_ = testPool.QueryRow(ctx, `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,attempt,max_attempts,originator_user_id,accountable_user_id,completed_at)
		VALUES ($1,$2,'completed',1,1,$3,$3,$4) RETURNING id
	`, a.agent, a.issue, a.user, now).Scan(&supersedeTask)
	task, _ = testHandler.Queries.GetAgentTask(ctx, supersedeTask)
	contextText, _ = testHandler.buildMemoryContext(ctx, task, agent, a.workspace)
	if !strings.Contains(contextText, "UTC cutoff v2") || strings.Contains(contextText, uuidToString(approvedEntry)) {
		var status, retrievalError string
		var candidates, matches, visibleMatches, resultCount int
		_ = testPool.QueryRow(ctx, `SELECT status FROM knowledge_entry WHERE id=$1`, replacement).Scan(&status)
		_ = testPool.QueryRow(ctx, `SELECT count(*) FROM knowledge_entry WHERE workspace_id=$1 AND status='approved' AND superseded_by_id IS NULL`, a.workspace).Scan(&candidates)
		_ = testPool.QueryRow(ctx, `SELECT count(*) FROM knowledge_entry WHERE id=$1 AND search_vector @@ to_tsquery('simple','daily | import | utc | cutoff')`, replacement).Scan(&matches)
		hidden, _ := projectaccess.ForPrincipals(ctx, testHandler.Queries, a.workspace, a.user)
		_ = testPool.QueryRow(ctx, `
			SELECT count(*) FROM knowledge_entry ke WHERE ke.id=$1
			  AND ($2::uuid[] IS NULL OR NOT COALESCE(ke.project_id,'00000000-0000-0000-0000-000000000000'::uuid)=ANY($2))
			  AND NOT EXISTS (SELECT 1 FROM unnest(ke.source_issue_ids) sid LEFT JOIN issue si ON si.id=sid AND si.workspace_id=ke.workspace_id
			    WHERE si.id IS NULL OR ($2::uuid[] IS NOT NULL AND COALESCE(si.project_id,'00000000-0000-0000-0000-000000000000'::uuid)=ANY($2)))
		`, replacement, hidden.Param()).Scan(&visibleMatches)
		_ = testPool.QueryRow(ctx, `SELECT COALESCE(error,''),result_count FROM memory_claim_retrieval WHERE task_id=$1`, supersedeTask).Scan(&retrievalError, &resultCount)
		t.Fatalf("supersession not enforced (replacement status=%s candidates=%d matches=%d visible=%d hidden=%v result_count=%d retrieval_error=%q):\n%s", status, candidates, matches, visibleMatches, hidden.Param(), resultCount, retrievalError, contextText)
	}
	for _, want := range []string{"local dates", "UTC cutoff plus replay check", "replay produced zero duplicates", "https://example.invalid/utc-v2", uuidToString(replacement)} {
		if !strings.Contains(contextText, want) {
			t.Fatalf("superseded claim context missing %q:\n%s", want, contextText)
		}
	}

	b := createFixture("workspace-b", true)
	_, _ = testPool.Exec(ctx, `UPDATE issue SET title='UTC cutoff for daily import',description='duplicate records around midnight' WHERE id=$1`, b.issue)
	var bTask pgtype.UUID
	_ = testPool.QueryRow(ctx, `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,attempt,max_attempts,originator_user_id,accountable_user_id,completed_at)
		VALUES ($1,$2,'completed',1,1,$3,$3,$4) RETURNING id
	`, b.agent, b.issue, b.user, now).Scan(&bTask)
	bTaskRow, _ := testHandler.Queries.GetAgentTask(ctx, bTask)
	bAgent, _ := testHandler.Queries.GetAgent(ctx, b.agent)
	if got, _ := testHandler.buildMemoryContext(ctx, bTaskRow, bAgent, b.workspace); got != "" {
		t.Fatalf("workspace B received workspace A memory: %s", got)
	}

	var privateProject, privateIssue, privateEntry, privateTask pgtype.UUID
	_ = testPool.QueryRow(ctx, `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Restricted','planned','private') RETURNING id`, a.workspace).Scan(&privateProject)
	_, _ = testPool.Exec(ctx, `INSERT INTO project_member(workspace_id,project_id,user_id,added_by) VALUES ($1,$2,$3,$3)`, a.workspace, privateProject, a.user)
	_ = testPool.QueryRow(ctx, `
		INSERT INTO issue(workspace_id,title,description,status,priority,creator_type,creator_id,number,position,project_id)
		VALUES ($1,'UTC cutoff restricted','duplicate records','todo','none','member',$2,2,2,$3) RETURNING id
	`, a.workspace, a.user, privateProject).Scan(&privateIssue)
	_ = testPool.QueryRow(ctx, `
		INSERT INTO knowledge_entry(workspace_id,project_id,kind,title,summary,body,status,source_issue_ids,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
		VALUES ($1,$2,'decision','Restricted UTC cutoff','restricted correction',$3,'approved',ARRAY[$4]::uuid[],
		        '[{"kind":"doc","url":"https://example.invalid/restricted","label":"restricted"}]',
		        'member',$5,$5,$6,$6) RETURNING id
	`, a.workspace, privateProject, body, privateIssue, a.user, now).Scan(&privateEntry)
	_ = testPool.QueryRow(ctx, `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,attempt,max_attempts,originator_user_id,accountable_user_id,completed_at)
		VALUES ($1,$2,'completed',1,1,$3,$3,$4) RETURNING id
	`, a.agent, privateIssue, a.user, now).Scan(&privateTask)
	privateTaskRow, _ := testHandler.Queries.GetAgentTask(ctx, privateTask)
	testHandler.MemoryBeforeRender = func(context.Context) {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM project_member WHERE project_id=$1 AND user_id=$2`, privateProject, a.user)
		testHandler.MemoryBeforeRender = nil
	}
	if got, _ := testHandler.buildMemoryContext(ctx, privateTaskRow, agent, a.workspace); strings.Contains(got, "Restricted UTC cutoff") || strings.Contains(got, uuidToString(privateEntry)) || strings.Contains(got, "example.invalid/restricted") {
		t.Fatalf("revoked private-project memory dispatched: %s", got)
	}

	_, _ = testPool.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings,'{memory,capture_enabled}','false') WHERE id=$1`, a.workspace)
	_, _ = testPool.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings,'{memory,retrieval_enabled}','false') WHERE id=$1`, a.workspace)
	_, _ = testPool.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings,'{memory,retention_days}',to_jsonb(30)) WHERE id=$1`, a.workspace)
	_, _ = testPool.Exec(ctx, `UPDATE memory_capture SET closeout='{"problem":{"goal":"expired"}}' WHERE id=$1`, firstCapture)
	var disabledTask pgtype.UUID
	_ = testPool.QueryRow(ctx, `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,started_at,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,$4,1,1,$5,$5) RETURNING id
	`, a.agent, a.issue, now.Add(-time.Minute), now, a.user).Scan(&disabledTask)
	disabledResult, disabledErr := testHandler.MemoryService.ReconcileWorkspace(ctx, a.workspace, false, nil, nil, pgtype.UUID{})
	if disabledErr != nil {
		t.Fatal(disabledErr)
	}
	var disabledCaptures int
	_ = testPool.QueryRow(ctx, `SELECT count(*) FROM memory_capture WHERE task_id=$1`, disabledTask).Scan(&disabledCaptures)
	var retainedPayloads int
	_ = testPool.QueryRow(ctx, `SELECT count(*) FROM memory_capture WHERE id=$1 AND closeout IS NOT NULL`, firstCapture).Scan(&retainedPayloads)
	disabledTaskRow, _ := testHandler.Queries.GetAgentTask(ctx, disabledTask)
	disabledContext, _ := testHandler.buildMemoryContext(ctx, disabledTaskRow, agent, a.workspace)
	if disabledCaptures != 0 || retainedPayloads != 0 || disabledContext != "" {
		settings, _ := testHandler.MemoryService.Settings(ctx, a.workspace)
		t.Fatalf("disabled settings/retention: captures=%d retained_payloads=%d context=%q result=%+v settings=%+v", disabledCaptures, retainedPayloads, disabledContext, disabledResult, settings)
	}

	_, _ = testPool.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings,'{memory,retrieval_enabled}','true') WHERE id=$1`, a.workspace)
	metricsReq := httptest.NewRequest(http.MethodGet,
		"/api/memory/metrics?from="+now.AddDate(0, -7, 0).Format(time.RFC3339)+"&to="+now.Add(time.Hour).Format(time.RFC3339), nil)
	metricsReq.Header.Set("X-Workspace-ID", uuidToString(a.workspace))
	metricsReq.Header.Set("X-User-ID", uuidToString(a.user))
	metricsRec := httptest.NewRecorder()
	testHandler.GetMemoryMetrics(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("metrics status=%d body=%s", metricsRec.Code, metricsRec.Body.String())
	}
	var metrics map[string]any
	_ = json.Unmarshal(metricsRec.Body.Bytes(), &metrics)
	success := metrics["assignment_success"].(map[string]any)["ratio"].(map[string]any)
	if success["numerator"].(float64) != 1 || success["denominator"].(float64) != 1 {
		t.Fatalf("assignment success=%v, want one accepted assignment", success)
	}
	cost := metrics["cost_per_accepted_assignment"].(map[string]any)["usd"].(map[string]any)
	total := cost["total"].(map[string]any)
	if total["ticks"].(float64) != 50_000_000_000 {
		t.Fatalf("total billed ticks=%v, want $5", total["ticks"])
	}
	credits := metrics["cost_per_accepted_assignment"].(map[string]any)["credits"].(map[string]any)
	creditTotal := credits["total"].(map[string]any)
	creditPerAccepted := credits["per_accepted"].(map[string]any)
	if creditTotal["micros"] != nil || creditPerAccepted["value"] != nil || credits["incomplete"] != false {
		t.Fatalf("credits without data must be unavailable: %v", credits)
	}

	var reviewEntry pgtype.UUID
	_ = testPool.QueryRow(ctx, `
		INSERT INTO knowledge_entry(workspace_id,kind,title,summary,body,status,source_links,created_by_type,created_by_id)
		VALUES ($1,'lesson','Concurrent review','review','{}','draft','[{"kind":"url","url":"https://example.invalid/evidence","label":"evidence"}]','member',$2)
		RETURNING id
	`, a.workspace, a.user).Scan(&reviewEntry)
	review := func() *httptest.ResponseRecorder {
		payload := bytes.NewBufferString(`{"expected_revision":1,"reason":"checked"}`)
		req := httptest.NewRequest(http.MethodPost, "/", payload)
		req.Header.Set("X-Workspace-ID", uuidToString(a.workspace))
		req.Header.Set("X-User-ID", uuidToString(a.user))
		req = withURLParams(req, "id", uuidToString(reviewEntry), "action", "approve")
		rec := httptest.NewRecorder()
		testHandler.ReviewMemoryEntry(rec, req)
		return rec
	}
	if first := review(); first.Code != http.StatusOK {
		t.Fatalf("first review status=%d body=%s", first.Code, first.Body.String())
	}
	if second := review(); second.Code != http.StatusConflict {
		t.Fatalf("second review status=%d body=%s, want 409", second.Code, second.Body.String())
	}
}
