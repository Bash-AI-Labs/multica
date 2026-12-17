package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/multica-ai/multica/server/internal/cli"
)

func newMemorySearchTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "search", Args: exactArgs(1), RunE: runMemorySearch, SilenceErrors: true, SilenceUsage: true}
	cmd.Flags().String("issue", "", "")
	cmd.Flags().String("project", "", "")
	cmd.Flags().Int("limit", 20, "")
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryGetTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "get", Args: exactArgs(1), RunE: runMemoryGet, SilenceErrors: true, SilenceUsage: true}
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryCloseoutTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "closeout", Args: exactArgs(0), RunE: runMemoryCloseout, SilenceErrors: true, SilenceUsage: true}
	cmd.Flags().String("task", "", "")
	cmd.Flags().String("file", "", "")
	for _, name := range []string{
		"goal", "constraints", "decision", "rationale", "implementation",
		"failure-symptom", "failure-cause", "failure-remedy", "failure-risks",
		"applicability", "evaluation-criteria", "test-results",
		"outcome-observed", "outcome-evidence", "observed-at",
	} {
		cmd.Flags().String(name, "", "")
	}
	cmd.Flags().StringArray("procedure-step", nil, "")
	cmd.Flags().Bool("allow-external-file", false, "")
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryProposeTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "propose", Args: exactArgs(0), RunE: runMemoryPropose, SilenceErrors: true, SilenceUsage: true}
	for _, name := range []string{"kind", "title", "summary", "from-capture", "body-file"} {
		cmd.Flags().String(name, "", "")
	}
	cmd.Flags().Bool("allow-external-file", false, "")
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryReviseTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "revise", Args: exactArgs(1), RunE: runMemoryRevise, SilenceErrors: true, SilenceUsage: true}
	for _, name := range []string{"kind", "title", "summary", "body-file"} {
		cmd.Flags().String(name, "", "")
	}
	cmd.Flags().Bool("allow-external-file", false, "")
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryCiteTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "cite", Args: exactArgs(1), RunE: runMemoryCite, SilenceErrors: true, SilenceUsage: true}
	cmd.Flags().String("task", "", "")
	cmd.Flags().String("note", "", "")
	addMemoryOutputFlag(cmd)
	return cmd
}

func newMemoryOutcomeTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "outcome", Args: exactArgs(0), RunE: runMemoryOutcome, SilenceErrors: true, SilenceUsage: true}
	cmd.Flags().String("metric", "", "")
	cmd.Flags().String("unit", "", "")
	cmd.Flags().Float64("baseline", 0, "")
	cmd.Flags().Float64("observed", 0, "")
	for _, name := range []string{"window-start", "window-end", "evidence", "entry", "issue"} {
		cmd.Flags().String(name, "", "")
	}
	addMemoryOutputFlag(cmd)
	return cmd
}

func TestMemoryCommandsUseRESTContract(t *testing.T) {
	clearDaemonTaskEnv(t)
	var requests []struct {
		method string
		path   string
		query  string
		body   map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		requests = append(requests, struct {
			method string
			path   string
			query  string
			body   map[string]any
		}{r.Method, r.URL.Path, r.URL.RawQuery, body})
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/memory/search":
			fmt.Fprint(w, `{"results":[{"entry":{"id":"entry-1","kind":"lesson","title":"Retry safely","status":"approved"},"score":4.5,"explanation":"same project"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/memory/entries/entry-1":
			fmt.Fprint(w, `{"entry":{"id":"entry-1","kind":"lesson","title":"Retry safely","summary":"Use an idempotency key","status":"approved","revision":2,"body":{}},"events":[],"gaps":["outcome_unknown"]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/memory/tasks/task-1/closeout":
			fmt.Fprint(w, `{"capture":{"id":"capture-1","task_id":"task-1","revision":1,"gaps":["cost_unavailable"]}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/memory/entries":
			fmt.Fprint(w, `{"entry":{"id":"entry-2","kind":"lesson","title":"New lesson","status":"draft","revision":1}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/memory/entries/entry-1/revise":
			fmt.Fprint(w, `{"entry":{"id":"entry-3","kind":"lesson","title":"Revised lesson","status":"draft","revision":1}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/memory/citations":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":"citation-1","created":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/memory/outcomes":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"outcome":{"id":"outcome-1","metric":"latency","unit":"ms","baseline":240,"observed":120}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	setCLITestServerEnv(t, srv.URL)

	run := func(cmd *cobra.Command, args ...string) map[string]any {
		t.Helper()
		cmd.SetArgs(args)
		out, err := captureStdout(t, cmd.Execute)
		if err != nil {
			t.Fatalf("%s failed: %v", cmd.Use, err)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("%s output is not JSON: %v (%q)", cmd.Use, err, out)
		}
		return payload
	}

	run(newMemorySearchTestCmd(), "retry", "--issue", "issue-1", "--project", "project-1", "--limit", "4", "--output", "json")
	run(newMemoryGetTestCmd(), "entry-1", "--output", "json")

	t.Setenv("MULTICA_TASK_ID", "task-1")
	t.Setenv("MULTICA_AGENT_ID", "agent-1")
	t.Setenv("MULTICA_TOKEN", "mat_test")
	run(newMemoryCloseoutTestCmd(),
		"--goal", "Fix retries", "--decision", "Use an idempotency key",
		"--procedure-step", "Add the key", "--procedure-step", "Replay",
		"--test-results", "Replay created no duplicate", "--output", "json")
	run(newMemoryCiteTestCmd(), "entry-1", "--note", "Applied the retry procedure", "--output", "json")

	run(newMemoryProposeTestCmd(),
		"--kind", "lesson", "--title", "New lesson", "--summary", "Retry safely",
		"--from-capture", "capture-1", "--output", "json")
	run(newMemoryReviseTestCmd(), "entry-1", "--title", "Revised lesson", "--output", "json")
	run(newMemoryOutcomeTestCmd(),
		"--metric", "latency", "--unit", "ms", "--baseline", "240", "--observed", "120",
		"--window-start", "2026-01-01T00:00:00Z", "--window-end", "2026-01-08T00:00:00Z",
		"--evidence", "dashboard", "--entry", "entry-1", "--issue", "issue-1", "--output", "json")

	if len(requests) != 7 {
		t.Fatalf("requests = %d, want 7: %#v", len(requests), requests)
	}
	if got := requests[0]; got.method != http.MethodGet || got.path != "/api/memory/search" ||
		!strings.Contains(got.query, "q=retry") || !strings.Contains(got.query, "issue_id=issue-1") ||
		!strings.Contains(got.query, "project_id=project-1") || !strings.Contains(got.query, "limit=4") {
		t.Errorf("search request = %#v", got)
	}
	wantCloseout := map[string]any{"closeout": map[string]any{
		"problem":   map[string]any{"goal": "Fix retries"},
		"decision":  map[string]any{"choice": "Use an idempotency key"},
		"procedure": map[string]any{"steps": []any{"Add the key", "Replay"}, "test_results": "Replay created no duplicate"},
	}}
	if !reflect.DeepEqual(requests[2].body, wantCloseout) {
		t.Errorf("closeout body = %#v, want %#v", requests[2].body, wantCloseout)
	}
	if got := requests[3].body; got["task_id"] != "task-1" || got["entry_id"] != "entry-1" || got["note"] != "Applied the retry procedure" {
		t.Errorf("citation body = %#v", got)
	}
	if got := requests[4].body; got["from_capture_id"] != "capture-1" || got["kind"] != "lesson" {
		t.Errorf("proposal body = %#v", got)
	}
	if got := requests[5].body; !reflect.DeepEqual(got, map[string]any{"title": "Revised lesson"}) {
		t.Errorf("revision body = %#v", got)
	}
	if got := requests[6].body; got["metric"] != "latency" || got["entry_id"] != "entry-1" || got["issue_id"] != "issue-1" ||
		got["baseline"] != float64(240) || got["observed"] != float64(120) {
		t.Errorf("outcome body = %#v", got)
	}
}

func TestMemoryCloseoutReadsJSONFile(t *testing.T) {
	clearDaemonTaskEnv(t)
	workdir := t.TempDir()
	t.Chdir(workdir)
	if err := os.WriteFile("closeout.json", []byte(`{"implementation":{"summary":"No GitHub artifact required"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"capture":{"id":"capture-1","task_id":"task-1","revision":1,"gaps":[]}}`)
	}))
	defer srv.Close()
	setCLITestServerEnv(t, srv.URL)

	cmd := newMemoryCloseoutTestCmd()
	cmd.SetArgs([]string{"--task", "task-1", "--file", "closeout.json", "--output", "json"})
	if _, err := captureStdout(t, cmd.Execute); err != nil {
		t.Fatalf("closeout failed: %v", err)
	}
	want := map[string]any{"closeout": map[string]any{"implementation": map[string]any{"summary": "No GitHub artifact required"}}}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("body = %#v, want %#v", body, want)
	}
}

func TestMemoryErrorsPreserveMachineReason(t *testing.T) {
	clearDaemonTaskEnv(t)
	for _, tc := range []struct {
		name   string
		status int
		body   string
		reason string
	}{
		{name: "revision conflict", status: http.StatusConflict, body: `{"error":"revision_conflict","current_revision":4}`, reason: "revision_conflict"},
		{name: "forbidden", status: http.StatusForbidden, body: `{"error":"agents may edit only their own drafts"}`, reason: "forbidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			setCLITestServerEnv(t, srv.URL)

			cmd := newMemoryReviseTestCmd()
			cmd.SetArgs([]string{"entry-1", "--title", "new"})
			_, err := captureStdout(t, cmd.Execute)
			var httpErr *cli.HTTPError
			if !errors.As(err, &httpErr) || httpErr.StatusCode != tc.status {
				t.Fatalf("error = %v, want HTTP %d", err, tc.status)
			}
			if got := cli.FormatError(err, false); !strings.Contains(got, tc.reason) {
				t.Fatalf("formatted error = %q, want %s", got, tc.reason)
			}
		})
	}
}

func TestMemoryCLIHasNoApprovalSurface(t *testing.T) {
	for _, child := range memoryCmd.Commands() {
		if child.Name() == "approve" || child.Name() == "reject" {
			t.Fatalf("memory CLI must not expose %q", child.Name())
		}
	}
}
