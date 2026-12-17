package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type memoryRegressionFixture struct {
	workspace pgtype.UUID
	user      pgtype.UUID
	agent     pgtype.UUID
}

func newMemoryRegressionFixture(t *testing.T, settings string) memoryRegressionFixture {
	t.Helper()
	ctx := t.Context()
	var f memoryRegressionFixture
	suffix := time.Now().UnixNano()
	if err := testPool.QueryRow(ctx, `
		INSERT INTO "user"(name,email) VALUES ('Memory regression',$1) RETURNING id
	`, fmt.Sprintf("memory-regression-%d@example.com", suffix)).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	if settings == "" {
		settings = `{}`
	}
	if err := testPool.QueryRow(ctx, `
		INSERT INTO workspace(name,slug,settings,issue_prefix)
		VALUES ('Memory regression',$1,$2,'MRG') RETURNING id
	`, fmt.Sprintf("memory-regression-%d", suffix), settings).Scan(&f.workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'owner')`, f.workspace, f.user); err != nil {
		t.Fatal(err)
	}
	if err := testPool.QueryRow(ctx, `
		INSERT INTO agent(workspace_id,name,runtime_mode,runtime_config,owner_id)
		VALUES ($1,'Memory regression agent','local','{}',$2) RETURNING id
	`, f.workspace, f.user).Scan(&f.agent); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		for _, table := range []string{
			"knowledge_entry_event", "knowledge_delivery", "knowledge_citation",
			"knowledge_outcome", "memory_claim_retrieval", "memory_capture_failure",
			"memory_capture", "knowledge_entry", "memory_import_checkpoint",
			"memory_sweep_state", "project_member",
		} {
			_, _ = testPool.Exec(bg, "DELETE FROM "+table+" WHERE workspace_id=$1", f.workspace)
		}
		_, _ = testPool.Exec(bg, `DELETE FROM workspace WHERE id=$1`, f.workspace)
		_, _ = testPool.Exec(bg, `DELETE FROM "user" WHERE id=$1`, f.user)
	})
	return f
}

func memoryRequest(method, target string, body []byte, f memoryRegressionFixture, user pgtype.UUID) *http.Request {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", uuidToString(f.workspace))
	req.Header.Set("X-User-ID", uuidToString(user))
	return req
}

func createMemoryRegressionIssue(t *testing.T, f memoryRegressionFixture, title, status string, projectID pgtype.UUID, number int) pgtype.UUID {
	t.Helper()
	var issueID pgtype.UUID
	if err := testPool.QueryRow(t.Context(), `
		INSERT INTO issue(workspace_id,title,description,status,priority,creator_type,creator_id,number,position,project_id)
		VALUES ($1,$2,$2,$3,'none','member',$4,$5,$6,$7) RETURNING id
	`, f.workspace, title, status, f.user, number, float64(number), nullablePGUUID(projectID)).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	return issueID
}

func TestMemoryCaptureSourcesUseCurrentTaskProjects(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, fmt.Sprintf(`{"memory":{"retrieval_enabled":true,"retrieval_timeout_ms":800,"retrieval_max_results":3,"retrieval_max_tokens":1200}}`))
	var privateProject, publicProject pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Private','planned','private') RETURNING id`, f.workspace).Scan(&privateProject)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Public','planned','workspace') RETURNING id`, f.workspace).Scan(&publicProject)
	contextJSON, _ := json.Marshal(map[string]any{"type": "quick_create", "project_id": uuidToString(privateProject)})

	makeSource := func(storedProject pgtype.UUID, title string) (pgtype.UUID, pgtype.UUID) {
		t.Helper()
		var taskID, captureID pgtype.UUID
		if err := testPool.QueryRow(t.Context(), `
			INSERT INTO agent_task_queue
			  (agent_id,status,context,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
			VALUES ($1,'completed',$2,$3,1,1,$4,$4) RETURNING id
		`, f.agent, contextJSON, now, f.user).Scan(&taskID); err != nil {
			t.Fatal(err)
		}

		if err := testPool.QueryRow(t.Context(), `
			INSERT INTO memory_capture
			  (workspace_id,task_id,project_id,agent_id,assignment_id,attempt,resolution_cycle,outcome,cost_status,finished_at)
			VALUES ($1,$2,$3,$4,$2,1,1,'completed','unavailable',$5) RETURNING id
		`, f.workspace, taskID, nullablePGUUID(storedProject), f.agent, now).Scan(&captureID); err != nil {
			t.Fatal(err)
		}
		if _, err := testPool.Exec(t.Context(), `
			INSERT INTO knowledge_entry
			  (workspace_id,kind,title,summary,body,status,source_capture_ids,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
			VALUES ($1,'lesson',$2,$2,'{}','approved',ARRAY[$3]::uuid[],
			        '[{"kind":"url","url":"https://example.invalid/private","label":"private"}]',
			        'member',$4,$4,$5,$5)
		`, f.workspace, title, captureID, f.user, now); err != nil {
			t.Fatal(err)
		}
		return taskID, captureID
	}
	_, nullProjectCapture := makeSource(pgtype.UUID{}, "Hidden null capture project")
	makeSource(publicProject, "Hidden stale capture project")

	listReq := memoryRequest(http.MethodGet, "/api/memory/entries", nil, f, f.user)
	listRec := httptest.NewRecorder()
	testHandler.ListMemoryEntries(listRec, listReq)
	if listRec.Code != http.StatusOK || !bytes.Contains(listRec.Body.Bytes(), []byte(`"total":0`)) {
		t.Fatalf("private run-only capture leaked from list: %d %s", listRec.Code, listRec.Body.String())
	}
	searchReq := memoryRequest(http.MethodGet, "/api/memory/search?q=hidden", nil, f, f.user)
	searchRec := httptest.NewRecorder()
	testHandler.SearchMemory(searchRec, searchReq)
	if searchRec.Code != http.StatusOK || !bytes.Contains(searchRec.Body.Bytes(), []byte(`"results":[]`)) {
		t.Fatalf("private run-only capture leaked from search: %d %s", searchRec.Code, searchRec.Body.String())
	}

	createBody := []byte(fmt.Sprintf(`{"kind":"lesson","title":"bad","source_capture_ids":[%q]}`, uuidToString(nullProjectCapture)))
	createRec := httptest.NewRecorder()
	testHandler.CreateMemoryEntry(createRec, memoryRequest(http.MethodPost, "/", createBody, f, f.user))
	if createRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("private capture accepted as a source: %d %s", createRec.Code, createRec.Body.String())
	}

	publicIssue := createMemoryRegressionIssue(t, f, "Hidden capture project", "todo", pgtype.UUID{}, 1)
	var claimTaskID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,1,1,$4,$4) RETURNING id
	`, f.agent, publicIssue, now, f.user).Scan(&claimTaskID)
	task, _ := testHandler.Queries.GetAgentTask(t.Context(), claimTaskID)
	agent, _ := testHandler.Queries.GetAgent(t.Context(), f.agent)
	if contextText, _ := testHandler.buildMemoryContext(t.Context(), task, agent, f.workspace); contextText != "" {
		t.Fatalf("private run-only capture leaked into claim context: %s", contextText)
	}
	if _, err := testHandler.MemoryService.ReconcileWorkspace(t.Context(), f.workspace, false, nil, nil, pgtype.UUID{}); err != nil {
		t.Fatal(err)
	}
	var flagged int
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM knowledge_entry WHERE workspace_id=$1 AND access_review_required`, f.workspace).Scan(&flagged)
	if flagged != 2 {
		t.Fatalf("current private task scopes flagged %d entries, want 2", flagged)
	}
}

func TestMemoryCaptureSourcesHonorChatAndPrivateDocScope(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, `{}`)
	var outsider pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `INSERT INTO "user"(name,email) VALUES ('Memory scope outsider',$1) RETURNING id`,
		fmt.Sprintf("memory-scope-outsider-%d@example.com", time.Now().UnixNano())).Scan(&outsider)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'admin')`, f.workspace, outsider)
	t.Cleanup(func() { _, _ = testPool.Exec(context.Background(), `DELETE FROM "user" WHERE id=$1`, outsider) })

	var chatID, docID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO chat_session(workspace_id,agent_id,creator_id,title,status)
		VALUES ($1,$2,$3,'Private chat','active') RETURNING id
	`, f.workspace, f.agent, f.user).Scan(&chatID)
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO doc(workspace_id,title,content,created_by_type,created_by_id,updated_by_type,updated_by_id,visibility,owner_id)
		VALUES ($1,'Private doc','secret','member',$2,'member',$2,'private',$2) RETURNING id
	`, f.workspace, f.user).Scan(&docID)
	type scopedCapture struct {
		taskID    pgtype.UUID
		captureID pgtype.UUID
	}
	makeScopedCapture := func(chat, doc pgtype.UUID, title string) scopedCapture {
		t.Helper()
		var taskID, captureID pgtype.UUID
		_ = testPool.QueryRow(t.Context(), `
			INSERT INTO agent_task_queue
			  (agent_id,status,chat_session_id,doc_id,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
			VALUES ($1,'completed',$2,$3,$4,1,1,$5,$5) RETURNING id
		`, f.agent, nullablePGUUID(chat), nullablePGUUID(doc), now, f.user).Scan(&taskID)
		_ = testPool.QueryRow(t.Context(), `
			INSERT INTO memory_capture(workspace_id,task_id,agent_id,assignment_id,attempt,resolution_cycle,outcome,cost_status,finished_at)
			VALUES ($1,$2,$3,$2,1,1,'completed','unavailable',$4) RETURNING id
		`, f.workspace, taskID, f.agent, now).Scan(&captureID)
		_, _ = testPool.Exec(t.Context(), `
			INSERT INTO knowledge_entry
			  (workspace_id,kind,title,summary,body,status,source_capture_ids,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
			VALUES ($1,'lesson',$2,$2,'{}','approved',ARRAY[$3]::uuid[],'[]','member',$4,$4,$5,$5)
		`, f.workspace, title, captureID, f.user, now)
		return scopedCapture{taskID: taskID, captureID: captureID}
	}
	chatCapture := makeScopedCapture(chatID, pgtype.UUID{}, "Private chat memory")
	docCapture := makeScopedCapture(pgtype.UUID{}, docID, "Private doc memory")

	listRec := httptest.NewRecorder()
	testHandler.ListMemoryEntries(listRec, memoryRequest(http.MethodGet, "/", nil, f, outsider))
	if listRec.Code != http.StatusOK || !bytes.Contains(listRec.Body.Bytes(), []byte(`"total":0`)) {
		t.Fatalf("private chat/doc memory leaked: %d %s", listRec.Code, listRec.Body.String())
	}
	for _, captureID := range []pgtype.UUID{chatCapture.captureID, docCapture.captureID} {
		req := memoryRequest(http.MethodGet, "/", nil, f, outsider)
		req = withURLParam(req, "id", uuidToString(captureID))
		rec := httptest.NewRecorder()
		testHandler.GetMemoryCapture(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("private task capture %s visible: %d %s", uuidToString(captureID), rec.Code, rec.Body.String())
		}
	}
	closeout := []byte(`{"closeout":{"failure":{"symptom":"leak"}}}`)
	closeoutReq := memoryRequest(http.MethodPost, "/", closeout, f, outsider)
	closeoutReq = withURLParam(closeoutReq, "taskId", uuidToString(chatCapture.taskID))
	closeoutRec := httptest.NewRecorder()
	testHandler.SubmitMemoryCloseout(closeoutRec, closeoutReq)
	if closeoutRec.Code != http.StatusNotFound {
		t.Fatalf("private chat closeout exposed: %d %s", closeoutRec.Code, closeoutRec.Body.String())
	}
}

func TestMemoryEntryProjectAndSupersessionAuthorization(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, `{}`)
	var privateProject, publicProject, outsider pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Private','planned','private') RETURNING id`, f.workspace).Scan(&privateProject)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Public','planned','workspace') RETURNING id`, f.workspace).Scan(&publicProject)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO "user"(name,email) VALUES ('Entry outsider',$1) RETURNING id`,
		fmt.Sprintf("entry-outsider-%d@example.com", time.Now().UnixNano())).Scan(&outsider)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'admin')`, f.workspace, outsider)
	t.Cleanup(func() { _, _ = testPool.Exec(context.Background(), `DELETE FROM "user" WHERE id=$1`, outsider) })

	privateBody := []byte(fmt.Sprintf(`{"kind":"lesson","title":"private","project_id":%q}`, uuidToString(privateProject)))
	privateRec := httptest.NewRecorder()
	testHandler.CreateMemoryEntry(privateRec, memoryRequest(http.MethodPost, "/", privateBody, f, outsider))
	if privateRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unauthorized project accepted: %d %s", privateRec.Code, privateRec.Body.String())
	}

	var oldPrivate pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,project_id,kind,title,summary,body,status,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
		VALUES ($1,$2,'lesson','Private old','old','{}','approved','[{"kind":"url","url":"https://example.invalid/old","label":"old"}]',
		        'member',$3,$3,$4,$4) RETURNING id
	`, f.workspace, privateProject, f.user, now).Scan(&oldPrivate)
	var maliciousDraft pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,project_id,kind,title,summary,body,status,source_links,supersedes_id,created_by_type,created_by_id)
		VALUES ($1,$2,'lesson','Public replacement','new','{}','draft','[{"kind":"url","url":"https://example.invalid/new","label":"new"}]',
		        $3,'member',$4) RETURNING id
	`, f.workspace, publicProject, oldPrivate, outsider).Scan(&maliciousDraft)
	reviewReq := memoryRequest(http.MethodPost, "/", []byte(`{"expected_revision":1,"reason":"probe"}`), f, outsider)
	reviewReq = withURLParams(reviewReq, "id", uuidToString(maliciousDraft), "action", "approve")
	reviewRec := httptest.NewRecorder()
	testHandler.ReviewMemoryEntry(reviewRec, reviewReq)
	if reviewRec.Code != http.StatusNotFound {
		t.Fatalf("hidden superseded entry was not revalidated: %d %s", reviewRec.Code, reviewRec.Body.String())
	}

	createBody := []byte(fmt.Sprintf(`{"kind":"lesson","title":"Client lineage","project_id":%q,"supersedes_id":%q}`,
		uuidToString(publicProject), uuidToString(oldPrivate)))
	createRec := httptest.NewRecorder()
	testHandler.CreateMemoryEntry(createRec, memoryRequest(http.MethodPost, "/", createBody, f, outsider))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("ordinary create failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var response map[string]map[string]any
	_ = json.Unmarshal(createRec.Body.Bytes(), &response)
	newID, _ := util.ParseUUID(fmt.Sprint(response["entry"]["id"]))
	var supersedes pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `SELECT supersedes_id FROM knowledge_entry WHERE id=$1`, newID).Scan(&supersedes)
	if supersedes.Valid {
		t.Fatalf("general create accepted client supersedes_id=%s", uuidToString(supersedes))
	}
}

func TestMemoryEntryHistoryFiltersPrivateRevisionSnapshots(t *testing.T) {
	f := newMemoryRegressionFixture(t, `{}`)
	var privateProject, publicProject, outsider pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Private history','planned','private') RETURNING id`, f.workspace).Scan(&privateProject)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Public history','planned','workspace') RETURNING id`, f.workspace).Scan(&publicProject)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO project_member(workspace_id,project_id,user_id,added_by) VALUES ($1,$2,$3,$3)`, f.workspace, privateProject, f.user)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO "user"(name,email) VALUES ('History outsider',$1) RETURNING id`,
		fmt.Sprintf("history-outsider-%d@example.com", time.Now().UnixNano())).Scan(&outsider)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'admin')`, f.workspace, outsider)
	t.Cleanup(func() { _, _ = testPool.Exec(context.Background(), `DELETE FROM "user" WHERE id=$1`, outsider) })

	var entryID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,project_id,kind,title,summary,body,status,revision,source_links,created_by_type,created_by_id)
		VALUES ($1,$2,'lesson','Public current','public','{}','draft',2,'[]','member',$3) RETURNING id
	`, f.workspace, publicProject, f.user).Scan(&entryID)
	privateSnapshot, _ := json.Marshal(map[string]any{
		"id": entryID, "workspace_id": f.workspace, "project_id": privateProject,
		"kind": "lesson", "title": "Secret historical title", "summary": "secret-private",
		"body":             map[string]any{"problem": map[string]any{"goal": "secret-private"}},
		"source_issue_ids": []string{}, "source_capture_ids": []string{}, "source_links": []any{},
	})
	publicSnapshot, _ := json.Marshal(map[string]any{
		"id": entryID, "workspace_id": f.workspace, "project_id": publicProject,
		"kind": "lesson", "title": "Public current", "summary": "public", "body": map[string]any{},
		"source_issue_ids": []string{}, "source_capture_ids": []string{}, "source_links": []any{},
	})
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO knowledge_entry_event(workspace_id,entry_id,revision,action,snapshot,actor_type)
		VALUES ($1,$2,1,'created',$3,'member'),($1,$2,2,'edited',$4,'member')
	`, f.workspace, entryID, privateSnapshot, publicSnapshot)

	req := memoryRequest(http.MethodGet, "/", nil, f, outsider)
	req = withURLParam(req, "id", uuidToString(entryID))
	rec := httptest.NewRecorder()
	testHandler.GetMemoryEntry(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("entry detail failed: %d %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("secret-private")) || bytes.Contains(rec.Body.Bytes(), []byte("Secret historical title")) {
		t.Fatalf("private historical snapshot leaked: %s", rec.Body.String())
	}
	var detail struct {
		Events []map[string]any `json:"events"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	var privateMetadataFound, publicSnapshotFound bool
	for _, event := range detail.Events {
		switch intNumber(event["revision"]) {
		case 1:
			privateMetadataFound = event["snapshot"] == nil
		case 2:
			publicSnapshotFound = event["snapshot"] != nil
		}
	}
	if !privateMetadataFound || !publicSnapshotFound {
		t.Fatalf("unexpected filtered events: %s", rec.Body.String())
	}
	for revision, want := range map[int]int{1: http.StatusNotFound, 2: http.StatusOK} {
		revisionReq := memoryRequest(http.MethodGet, "/", nil, f, outsider)
		revisionReq = withURLParams(revisionReq, "id", uuidToString(entryID), "revision", fmt.Sprint(revision))
		revisionRec := httptest.NewRecorder()
		testHandler.GetMemoryEntryRevision(revisionRec, revisionReq)
		if revisionRec.Code != want {
			t.Fatalf("revision %d status=%d want=%d body=%s", revision, revisionRec.Code, want, revisionRec.Body.String())
		}
	}
}

func TestMemoryOutcomeRequiresIssueProjectIntersection(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, `{}`)
	var privateProject, publicProject, outsider pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Private','planned','private') RETURNING id`, f.workspace).Scan(&privateProject)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO project(workspace_id,title,status,visibility) VALUES ($1,'Public','planned','workspace') RETURNING id`, f.workspace).Scan(&publicProject)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO project_member(workspace_id,project_id,user_id,added_by) VALUES ($1,$2,$3,$3)`, f.workspace, privateProject, f.user)
	_ = testPool.QueryRow(t.Context(), `INSERT INTO "user"(name,email) VALUES ('Outcome outsider',$1) RETURNING id`, fmt.Sprintf("outcome-outsider-%d@example.com", time.Now().UnixNano())).Scan(&outsider)
	_, _ = testPool.Exec(t.Context(), `INSERT INTO member(workspace_id,user_id,role) VALUES ($1,$2,'admin')`, f.workspace, outsider)
	t.Cleanup(func() { _, _ = testPool.Exec(context.Background(), `DELETE FROM "user" WHERE id=$1`, outsider) })

	privateIssue := createMemoryRegressionIssue(t, f, "Private outcome", "done", privateProject, 1)
	body := []byte(fmt.Sprintf(`{"issue_id":%q,"project_id":%q,"metric":"rows","unit":"count","observed":1,"evidence":"probe"}`, uuidToString(privateIssue), uuidToString(publicProject)))
	rec := httptest.NewRecorder()
	testHandler.CreateMemoryOutcome(rec, memoryRequest(http.MethodPost, "/", body, f, f.user))
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte("project_id_mismatch")) {
		t.Fatalf("mismatched outcome project accepted: %d %s", rec.Code, rec.Body.String())
	}
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO knowledge_outcome(workspace_id,issue_id,project_id,metric,unit,observed,evidence,actor_type,actor_id,created_at)
		VALUES ($1,$2,$3,'rows','count',1,'malicious','member',$4,$5)
	`, f.workspace, privateIssue, publicProject, f.user, now)

	publicIssue := createMemoryRegressionIssue(t, f, "Public metric cohort", "done", pgtype.UUID{}, 2)
	var taskID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,started_at,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,$4,1,1,$5,$5) RETURNING id
	`, f.agent, publicIssue, now.Add(-time.Minute), now, f.user).Scan(&taskID)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO memory_capture(workspace_id,task_id,issue_id,agent_id,assignment_id,attempt,resolution_cycle,outcome,started_at,finished_at,cost_status)
		VALUES ($1,$2,$3,$4,$2,1,1,'completed',$5,$6,'unavailable')
	`, f.workspace, taskID, publicIssue, f.agent, now.Add(-time.Minute), now)

	listRec := httptest.NewRecorder()
	testHandler.ListMemoryOutcomes(listRec, memoryRequest(http.MethodGet, "/", nil, f, outsider))
	if listRec.Code != http.StatusOK || !bytes.Contains(listRec.Body.Bytes(), []byte(`"outcomes":[]`)) {
		t.Fatalf("mismatched private outcome leaked from list: %d %s", listRec.Code, listRec.Body.String())
	}
	metricsReq := memoryRequest(http.MethodGet,
		"/?from="+now.Add(-time.Hour).Format(time.RFC3339)+"&to="+now.Add(time.Hour).Format(time.RFC3339), nil, f, outsider)
	metricsRec := httptest.NewRecorder()
	testHandler.GetMemoryMetrics(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK || !bytes.Contains(metricsRec.Body.Bytes(), []byte(`"business_impact":[]`)) {
		t.Fatalf("mismatched private outcome leaked from metrics: %d %s", metricsRec.Code, metricsRec.Body.String())
	}
}

func TestMemoryDeliveryWaitsForClaimFinalization(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, `{"memory":{"retrieval_enabled":true,"retrieval_timeout_ms":800,"retrieval_max_results":3,"retrieval_max_tokens":1200}}`)
	issueID := createMemoryRegressionIssue(t, f, "Finalize delivery probe", "todo", pgtype.UUID{}, 1)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,kind,title,summary,body,status,source_issue_ids,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
		VALUES ($1,'lesson','Finalize delivery probe','probe','{}','approved',ARRAY[$2]::uuid[],
		        '[{"kind":"url","url":"https://example.invalid/probe","label":"probe"}]',
		        'member',$3,$3,$4,$4)
	`, f.workspace, issueID, f.user, now)
	var taskID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,1,1,$4,$4) RETURNING id
	`, f.agent, issueID, now, f.user).Scan(&taskID)
	task, _ := testHandler.Queries.GetAgentTask(t.Context(), taskID)
	agent, _ := testHandler.Queries.GetAgent(t.Context(), f.agent)
	contextText, plan := testHandler.buildMemoryContext(t.Context(), task, agent, f.workspace)
	if contextText == "" || plan == nil {
		t.Fatal("expected a pending memory delivery")
	}
	var deliveries, retrievals int
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM knowledge_delivery WHERE task_id=$1`, taskID).Scan(&deliveries)
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM memory_claim_retrieval WHERE task_id=$1`, taskID).Scan(&retrievals)
	if deliveries != 0 || retrievals != 0 {
		t.Fatalf("memory persisted before claim finalization: deliveries=%d retrievals=%d", deliveries, retrievals)
	}
	expired := *plan
	expired.Deadline = time.Now().Add(-time.Millisecond)
	testHandler.persistClaimMemory(t.Context(), &expired)
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM knowledge_delivery WHERE task_id=$1`, taskID).Scan(&deliveries)
	if deliveries != 1 {
		t.Fatal("post-finalization delivery incorrectly reused the expired retrieval deadline")
	}
	testHandler.persistClaimMemory(t.Context(), plan)
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM knowledge_delivery WHERE task_id=$1`, taskID).Scan(&deliveries)
	if deliveries != 1 {
		t.Fatalf("successful claim persisted %d deliveries, want 1", deliveries)
	}
}

func TestAgentCloseoutDoesNotOverwriteConcurrentHumanEdit(t *testing.T) {
	now := time.Now().UTC()
	f := newMemoryRegressionFixture(t, `{}`)
	issueID := createMemoryRegressionIssue(t, f, "Closeout race", "todo", pgtype.UUID{}, 1)
	var taskID, captureID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,1,1,$4,$4) RETURNING id
	`, f.agent, issueID, now, f.user).Scan(&taskID)
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO memory_capture(workspace_id,task_id,issue_id,agent_id,assignment_id,attempt,resolution_cycle,outcome,cost_status,closeout,finished_at)
		VALUES ($1,$2,$3,$4,$2,1,1,'completed','unavailable','{}',$5) RETURNING id
	`, f.workspace, taskID, issueID, f.agent, now).Scan(&captureID)

	tx, err := testPool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT id FROM memory_capture WHERE id=$1 FOR UPDATE`, captureID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := memoryRequest(http.MethodPost, "/", []byte(`{"closeout":{"decision":{"choice":"agent choice"},"failure":{"symptom":"agent detail"}}}`), f, f.user)
		req.Header.Set("X-Actor-Source", "task_token")
		req.Header.Set("X-Task-ID", uuidToString(taskID))
		req.Header.Set("X-Agent-ID", uuidToString(f.agent))
		req = withURLParam(req, "taskId", uuidToString(taskID))
		rec := httptest.NewRecorder()
		testHandler.SubmitMemoryCloseout(rec, req)
		done <- rec
	}()
	if _, err := tx.Exec(t.Context(), `
		UPDATE memory_capture SET
		  closeout='{"decision":{"choice":"human choice"}}',
		  human_edited_fields=ARRAY['decision.choice'],
		  revision=revision+1
		WHERE id=$1
	`, captureID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != http.StatusOK {
		t.Fatalf("agent closeout failed: %d %s", rec.Code, rec.Body.String())
	}
	var closeout []byte
	_ = testPool.QueryRow(t.Context(), `SELECT closeout FROM memory_capture WHERE id=$1`, captureID).Scan(&closeout)
	var value map[string]any
	_ = json.Unmarshal(closeout, &value)
	decision := value["decision"].(map[string]any)
	failure := value["failure"].(map[string]any)
	if decision["choice"] != "human choice" || failure["symptom"] != "agent detail" {
		t.Fatalf("agent overwrote concurrent human edit: %s", closeout)
	}
}

func TestMemoryBatchClaimsShareRetrievalBudget(t *testing.T) {
	now := time.Now().UTC()
	firstSettings := []byte(`{"memory":{"retrieval_enabled":true,"retrieval_timeout_ms":5000,"retrieval_max_results":3,"retrieval_max_tokens":1200}}`)
	smallerSettings := []byte(`{"memory":{"retrieval_enabled":true,"retrieval_timeout_ms":120,"retrieval_max_results":3,"retrieval_max_tokens":1200}}`)
	f := newMemoryRegressionFixture(t, string(firstSettings))
	issueID := createMemoryRegressionIssue(t, f, "Shared batch budget", "todo", pgtype.UUID{}, 1)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,kind,title,summary,body,status,source_issue_ids,source_links,created_by_type,created_by_id,reviewed_by,reviewed_at,approved_at)
		VALUES ($1,'lesson','Shared batch budget','probe','{}','approved',ARRAY[$2]::uuid[],'[]','member',$3,$3,$4,$4)
	`, f.workspace, issueID, f.user, now)
	makeTask := func() db.AgentTaskQueue {
		var taskID pgtype.UUID
		_ = testPool.QueryRow(t.Context(), `
			INSERT INTO agent_task_queue(agent_id,issue_id,status,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
			VALUES ($1,$2,'completed',$3,1,1,$4,$4) RETURNING id
		`, f.agent, issueID, now, f.user).Scan(&taskID)
		task, _ := testHandler.Queries.GetAgentTask(t.Context(), taskID)
		return task
	}
	first, second, third := makeTask(), makeTask(), makeTask()
	agent, _ := testHandler.Queries.GetAgent(t.Context(), f.agent)
	var deadline time.Time
	parentDeadline := time.Now().Add(2 * time.Second)
	parentCtx, cancel := context.WithDeadline(t.Context(), parentDeadline)
	defer cancel()
	ctx := withMemoryBatchDeadline(parentCtx, &deadline)
	if got, _ := testHandler.buildMemoryContext(ctx, first, agent, f.workspace, claimMemoryOptions{
		WorkspaceSettings: firstSettings, RuntimeOwner: f.user,
	}); got == "" {
		t.Fatal("first batch task should receive memory")
	}
	if deadline.After(parentDeadline.Add(-memoryBatchFinalizationReserve)) {
		t.Fatalf("memory deadline %s consumed finalization reserve before %s", deadline, parentDeadline)
	}
	smallerStarted := time.Now()
	if got, _ := testHandler.buildMemoryContext(ctx, second, agent, f.workspace, claimMemoryOptions{
		WorkspaceSettings: smallerSettings, RuntimeOwner: f.user,
	}); got == "" {
		t.Fatal("second batch task should receive memory within its smaller budget")
	}
	if deadline.After(smallerStarted.Add(125 * time.Millisecond)) {
		t.Fatalf("later workspace timeout did not tighten shared deadline: %s", deadline.Sub(smallerStarted))
	}
	time.Sleep(130 * time.Millisecond)
	started := time.Now()
	if got, plan := testHandler.buildMemoryContext(ctx, third, agent, f.workspace, claimMemoryOptions{
		WorkspaceSettings: firstSettings, RuntimeOwner: f.user,
	}); got != "" || plan != nil {
		t.Fatalf("task beyond shared batch budget received memory: %q", got)
	}
	if elapsed := time.Since(started); elapsed > 50*time.Millisecond {
		t.Fatalf("expired shared batch budget still spent %s on retrieval", elapsed)
	}
}

func TestMemoryReconcilePreservesGaveUpAndCountsOnlyReopens(t *testing.T) {
	now := time.Now().UTC()
	settings := fmt.Sprintf(`{"memory":{"capture_enabled":true,"capture_enabled_at":"%s"}}`, now.Add(-time.Hour).Format(time.RFC3339))
	f := newMemoryRegressionFixture(t, settings)
	issueID := createMemoryRegressionIssue(t, f, "Resolution cycle", "todo", pgtype.UUID{}, 1)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO activity_log(workspace_id,issue_id,actor_type,action,details,created_at)
		VALUES
		  ($1,$2,'system','status_changed','{"from":"done","to":"cancelled"}',$3),
		  ($1,$2,'system','status_changed','{"from":"cancelled","to":"todo"}',$4)
	`, f.workspace, issueID, now.Add(-40*time.Minute), now.Add(-30*time.Minute))
	var capturedTask, gaveUpTask pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,started_at,completed_at,created_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'completed',$3,$4,$3,1,1,$5,$5) RETURNING id
	`, f.agent, issueID, now.Add(-20*time.Minute), now.Add(-10*time.Minute), f.user).Scan(&capturedTask)
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO agent_task_queue(agent_id,issue_id,status,started_at,completed_at,created_at,attempt,max_attempts,originator_user_id,accountable_user_id)
		VALUES ($1,$2,'failed',$3,$4,$3,1,1,$5,$5) RETURNING id
	`, f.agent, issueID, now.Add(-15*time.Minute), now.Add(-5*time.Minute), f.user).Scan(&gaveUpTask)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO memory_capture_failure(workspace_id,task_id,attempts,last_error,gave_up)
		VALUES ($1,$2,1,'retry',$4),($1,$3,5,'gave up',true)
	`, f.workspace, capturedTask, gaveUpTask, false)
	if _, err := testHandler.MemoryService.ReconcileWorkspace(t.Context(), f.workspace, false, nil, nil, pgtype.UUID{}); err != nil {
		t.Fatal(err)
	}
	var cycle int
	_ = testPool.QueryRow(t.Context(), `SELECT resolution_cycle FROM memory_capture WHERE task_id=$1`, capturedTask).Scan(&cycle)
	if cycle != 2 {
		t.Fatalf("resolution_cycle=%d, want 2 (closed→closed is not a reopen)", cycle)
	}
	var capturedFailure, gaveUpFailure, gaveUpCapture int
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM memory_capture_failure WHERE task_id=$1`, capturedTask).Scan(&capturedFailure)
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM memory_capture_failure WHERE task_id=$1 AND gave_up`, gaveUpTask).Scan(&gaveUpFailure)
	_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM memory_capture WHERE task_id=$1`, gaveUpTask).Scan(&gaveUpCapture)
	if capturedFailure != 0 || gaveUpFailure != 1 || gaveUpCapture != 0 {
		t.Fatalf("failure cleanup captured=%d gave_up=%d gave_up_capture=%d", capturedFailure, gaveUpFailure, gaveUpCapture)
	}
}

func TestMemoryReworkUsesAssignmentFirstAttemptCohort(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f := newMemoryRegressionFixture(t, `{}`)
	oldNow := testHandler.MemoryService.Now
	testHandler.MemoryService.Now = func() time.Time { return now }
	t.Cleanup(func() { testHandler.MemoryService.Now = oldNow })
	issueOutside := createMemoryRegressionIssue(t, f, "Outside cohort", "todo", pgtype.UUID{}, 1)
	issueInside := createMemoryRegressionIssue(t, f, "Inside cohort", "cancelled", pgtype.UUID{}, 2)
	insertTaskCapture := func(issueID, assignmentID pgtype.UUID, started time.Time, attempt int) pgtype.UUID {
		t.Helper()
		var taskID pgtype.UUID
		_ = testPool.QueryRow(t.Context(), `
			INSERT INTO agent_task_queue(agent_id,issue_id,status,started_at,completed_at,attempt,max_attempts,originator_user_id,accountable_user_id)
			VALUES ($1,$2,'completed',$3,$4,$5,2,$6,$6) RETURNING id
		`, f.agent, issueID, started, started.Add(time.Minute), attempt, f.user).Scan(&taskID)
		if !assignmentID.Valid {
			assignmentID = taskID
		}
		_, _ = testPool.Exec(t.Context(), `
			INSERT INTO memory_capture(workspace_id,task_id,issue_id,agent_id,assignment_id,attempt,resolution_cycle,outcome,started_at,finished_at,cost_status)
			VALUES ($1,$2,$3,$4,$5,$6,1,'completed',$7,$8,'unavailable')
		`, f.workspace, taskID, issueID, f.agent, assignmentID, attempt, started, started.Add(time.Minute))
		return taskID
	}
	outsideRoot := insertTaskCapture(issueOutside, pgtype.UUID{}, time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC), 1)
	insertTaskCapture(issueOutside, outsideRoot, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), 2)
	insertTaskCapture(issueInside, pgtype.UUID{}, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), 1)
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO activity_log(workspace_id,issue_id,actor_type,action,details,created_at)
		VALUES
		  ($1,$2,'system','status_changed','{"from":"todo","to":"done"}','2026-01-02T01:00:00Z'),
		  ($1,$2,'system','status_changed','{"from":"done","to":"todo"}','2026-01-03T01:00:00Z'),
		  ($1,$3,'system','status_changed','{"from":"todo","to":"done"}','2026-01-06T01:00:00Z'),
		  ($1,$3,'system','status_changed','{"from":"done","to":"cancelled"}','2026-01-07T01:00:00Z')
	`, f.workspace, issueOutside, issueInside)
	req := memoryRequest(http.MethodGet, "/?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z", nil, f, f.user)
	rec := httptest.NewRecorder()
	testHandler.GetMemoryMetrics(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics failed: %d %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Rework ratioResponse `json:"rework"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &response)
	if response.Rework.Numerator != 0 || response.Rework.Denominator != 1 {
		var activities int
		_ = testPool.QueryRow(t.Context(), `SELECT count(*) FROM activity_log WHERE issue_id=$1`, issueInside).Scan(&activities)
		t.Fatalf("rework=%+v, want 0/1 activities=%d: %s", response.Rework, activities, rec.Body.String())
	}
}

func TestAnonymizeMemoryActorScrubsEntrySnapshots(t *testing.T) {
	f := newMemoryRegressionFixture(t, `{}`)
	var entryID pgtype.UUID
	_ = testPool.QueryRow(t.Context(), `
		INSERT INTO knowledge_entry(workspace_id,kind,title,summary,body,status,source_links,created_by_type,created_by_id,reviewed_by)
		VALUES ($1,'lesson','Anonymize','Anonymize','{}','approved','[]','member',$2,$2) RETURNING id
	`, f.workspace, f.user).Scan(&entryID)
	snapshot, _ := json.Marshal(map[string]any{
		"id": uuidToString(entryID), "workspace_id": uuidToString(f.workspace),
		"created_by_id": uuidToString(f.user), "reviewed_by": uuidToString(f.user),
	})
	_, _ = testPool.Exec(t.Context(), `
		INSERT INTO knowledge_entry_event(workspace_id,entry_id,revision,action,snapshot,actor_type,actor_id)
		VALUES ($1,$2,1,'approved',$3,'member',$4)
	`, f.workspace, entryID, snapshot, f.user)
	if err := testHandler.Queries.AnonymizeMemoryActor(t.Context(), f.user); err != nil {
		t.Fatal(err)
	}
	var createdBy, reviewedBy pgtype.UUID
	var scrubbed []byte
	_ = testPool.QueryRow(t.Context(), `SELECT created_by_id,reviewed_by FROM knowledge_entry WHERE id=$1`, entryID).Scan(&createdBy, &reviewedBy)
	_ = testPool.QueryRow(t.Context(), `SELECT snapshot FROM knowledge_entry_event WHERE entry_id=$1`, entryID).Scan(&scrubbed)
	var decoded map[string]any
	_ = json.Unmarshal(scrubbed, &decoded)
	if createdBy.Valid || reviewedBy.Valid || decoded["created_by_id"] != nil || decoded["reviewed_by"] != nil {
		t.Fatalf("actor ids survived anonymization: row=(%v,%v) snapshot=%s", createdBy, reviewedBy, scrubbed)
	}
}
