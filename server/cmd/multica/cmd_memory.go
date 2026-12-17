package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/multica-ai/multica/server/internal/cli"
)

var memoryCmd = &cobra.Command{
	Use:   "memory",
	Short: "Search and contribute organizational memory",
}

var memorySearchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Search approved memory entries",
	Args:  exactArgs(1),
	RunE:  runMemorySearch,
}

var memoryGetCmd = &cobra.Command{
	Use:   "get <entry-id>",
	Short: "Get a memory entry and its revision history",
	Args:  exactArgs(1),
	RunE:  runMemoryGet,
}

var memoryCloseoutCmd = &cobra.Command{
	Use:   "closeout",
	Short: "Submit structured closeout facts for a task",
	Args:  exactArgs(0),
	RunE:  runMemoryCloseout,
}

var memoryProposeCmd = &cobra.Command{
	Use:   "propose",
	Short: "Propose a draft memory entry",
	Args:  exactArgs(0),
	RunE:  runMemoryPropose,
}

var memoryReviseCmd = &cobra.Command{
	Use:   "revise <entry-id>",
	Short: "Propose a revision of an existing entry",
	Args:  exactArgs(1),
	RunE:  runMemoryRevise,
}

var memoryCiteCmd = &cobra.Command{
	Use:   "cite <entry-id>",
	Short: "Cite a memory entry from a task",
	Args:  exactArgs(1),
	RunE:  runMemoryCite,
}

var memoryOutcomeCmd = &cobra.Command{
	Use:   "outcome",
	Short: "Record an observed outcome",
	Args:  exactArgs(0),
	RunE:  runMemoryOutcome,
}

func init() {
	memoryCmd.AddCommand(
		memorySearchCmd,
		memoryGetCmd,
		memoryCloseoutCmd,
		memoryProposeCmd,
		memoryReviseCmd,
		memoryCiteCmd,
		memoryOutcomeCmd,
	)

	memorySearchCmd.Flags().String("issue", "", "Issue UUID used for direct-source ranking")
	memorySearchCmd.Flags().String("project", "", "Project UUID used for same-project ranking")
	memorySearchCmd.Flags().Int("limit", 20, "Maximum results (1-50)")
	addMemoryOutputFlag(memorySearchCmd)
	addMemoryOutputFlag(memoryGetCmd)

	memoryCloseoutCmd.Flags().String("task", "", "Task UUID (defaults to MULTICA_TASK_ID)")
	memoryCloseoutCmd.Flags().String("file", "", "Read the complete closeout JSON object from a file")
	memoryCloseoutCmd.Flags().String("goal", "", "Problem goal")
	memoryCloseoutCmd.Flags().String("constraints", "", "Problem constraints")
	memoryCloseoutCmd.Flags().String("decision", "", "Decision choice")
	memoryCloseoutCmd.Flags().String("rationale", "", "Decision rationale")
	memoryCloseoutCmd.Flags().String("implementation", "", "Implementation summary")
	memoryCloseoutCmd.Flags().String("failure-symptom", "", "Failure symptom")
	memoryCloseoutCmd.Flags().String("failure-cause", "", "Failure cause")
	memoryCloseoutCmd.Flags().String("failure-remedy", "", "Failure remedy")
	memoryCloseoutCmd.Flags().String("failure-risks", "", "Remaining risks")
	memoryCloseoutCmd.Flags().StringArray("procedure-step", nil, "Procedure step (may be repeated)")
	memoryCloseoutCmd.Flags().String("applicability", "", "Procedure applicability")
	memoryCloseoutCmd.Flags().String("evaluation-criteria", "", "Procedure evaluation criteria")
	memoryCloseoutCmd.Flags().String("test-results", "", "Procedure test results")
	memoryCloseoutCmd.Flags().String("outcome-observed", "", "Observed outcome")
	memoryCloseoutCmd.Flags().String("outcome-evidence", "", "Outcome evidence")
	memoryCloseoutCmd.Flags().String("observed-at", "", "Outcome observation time (RFC3339)")
	memoryCloseoutCmd.Flags().Bool("allow-external-file", false, "Allow --file outside the current working directory")
	addMemoryOutputFlag(memoryCloseoutCmd)

	memoryProposeCmd.Flags().String("kind", "", "Entry kind: decision, research, procedure, lesson, or architecture")
	memoryProposeCmd.Flags().String("title", "", "Entry title")
	memoryProposeCmd.Flags().String("summary", "", "Entry summary")
	memoryProposeCmd.Flags().String("from-capture", "", "Capture UUID to prefill and cite")
	memoryProposeCmd.Flags().String("body-file", "", "Read the entry body JSON object from a file")
	memoryProposeCmd.Flags().Bool("allow-external-file", false, "Allow --body-file outside the current working directory")
	addMemoryOutputFlag(memoryProposeCmd)

	memoryReviseCmd.Flags().String("kind", "", "Replacement entry kind")
	memoryReviseCmd.Flags().String("title", "", "Replacement title")
	memoryReviseCmd.Flags().String("summary", "", "Replacement summary")
	memoryReviseCmd.Flags().String("body-file", "", "Read the replacement body JSON object from a file")
	memoryReviseCmd.Flags().Bool("allow-external-file", false, "Allow --body-file outside the current working directory")
	addMemoryOutputFlag(memoryReviseCmd)

	memoryCiteCmd.Flags().String("task", "", "Task UUID (defaults to MULTICA_TASK_ID)")
	memoryCiteCmd.Flags().String("note", "", "Optional citation note")
	addMemoryOutputFlag(memoryCiteCmd)

	memoryOutcomeCmd.Flags().String("metric", "", "Outcome metric name")
	memoryOutcomeCmd.Flags().String("unit", "", "Outcome unit")
	memoryOutcomeCmd.Flags().Float64("baseline", 0, "Baseline value")
	memoryOutcomeCmd.Flags().Float64("observed", 0, "Observed value")
	memoryOutcomeCmd.Flags().String("window-start", "", "Observation window start (RFC3339)")
	memoryOutcomeCmd.Flags().String("window-end", "", "Observation window end (RFC3339)")
	memoryOutcomeCmd.Flags().String("evidence", "", "Evidence for the observation")
	memoryOutcomeCmd.Flags().String("entry", "", "Related memory entry UUID")
	memoryOutcomeCmd.Flags().String("issue", "", "Related issue UUID")
	addMemoryOutputFlag(memoryOutcomeCmd)
}

func addMemoryOutputFlag(cmd *cobra.Command) {
	cmd.Flags().String("output", "table", "Output format: table or json")
}

func memoryOutput(cmd *cobra.Command) (string, error) {
	output, _ := cmd.Flags().GetString("output")
	if output != "table" && output != "json" {
		return "", fmt.Errorf("invalid --output %q: expected table or json", output)
	}
	return output, nil
}

func memoryClientContext(cmd *cobra.Command) (*cli.APIClient, context.Context, context.CancelFunc, error) {
	client, err := newAPIClient(cmd)
	if err != nil {
		return nil, nil, nil, err
	}
	ctx, cancel := cli.APIContext(context.Background())
	return client, ctx, cancel, nil
}

func runMemorySearch(cmd *cobra.Command, args []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 1 || limit > 50 {
		return fmt.Errorf("--limit must be between 1 and 50")
	}
	params := url.Values{}
	params.Set("q", args[0])
	params.Set("limit", strconv.Itoa(limit))
	if issue, _ := cmd.Flags().GetString("issue"); strings.TrimSpace(issue) != "" {
		params.Set("issue_id", strings.TrimSpace(issue))
	}
	if project, _ := cmd.Flags().GetString("project"); strings.TrimSpace(project) != "" {
		params.Set("project_id", strings.TrimSpace(project))
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.GetJSON(ctx, "/api/memory/search?"+params.Encode(), &response); err != nil {
		return memoryAPIError("search memory", err)
	}
	results := anySliceValue(response["results"])
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	rows := make([][]string, 0, len(results))
	for _, raw := range results {
		result, _ := raw.(map[string]any)
		entry, _ := result["entry"].(map[string]any)
		rows = append(rows, []string{
			stringValue(entry["id"]),
			stringValue(entry["kind"]),
			stringValue(entry["title"]),
			stringValue(entry["status"]),
			numberString(result["score"]),
			stringValue(result["explanation"]),
		})
	}
	cli.PrintTable(os.Stdout, []string{"ID", "KIND", "TITLE", "STATUS", "SCORE", "MATCH"}, rows)
	return nil
}

func runMemoryGet(cmd *cobra.Command, args []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.GetJSON(ctx, "/api/memory/entries/"+url.PathEscape(args[0]), &response); err != nil {
		return memoryAPIError("get memory entry", err)
	}
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	entry, _ := response["entry"].(map[string]any)
	rows := [][]string{
		{"ID", stringValue(entry["id"])},
		{"KIND", stringValue(entry["kind"])},
		{"TITLE", stringValue(entry["title"])},
		{"SUMMARY", stringValue(entry["summary"])},
		{"STATUS", stringValue(entry["status"])},
		{"REVISION", numberString(entry["revision"])},
		{"PROJECT", stringValue(entry["project_id"])},
		{"BODY", compactJSON(entry["body"])},
		{"GAPS", joinValues(response["gaps"])},
	}
	cli.PrintTable(os.Stdout, []string{"FIELD", "VALUE"}, rows)
	return nil
}

func runMemoryCloseout(cmd *cobra.Command, _ []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	taskID, err := memoryTaskID(cmd)
	if err != nil {
		return err
	}
	closeout, err := memoryCloseoutBody(cmd)
	if err != nil {
		return err
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.PostJSON(ctx, "/api/memory/tasks/"+url.PathEscape(taskID)+"/closeout", map[string]any{"closeout": closeout}, &response); err != nil {
		return memoryAPIError("submit memory closeout", err)
	}
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	capture, _ := response["capture"].(map[string]any)
	cli.PrintTable(os.Stdout, []string{"ID", "TASK", "OUTCOME", "REVISION", "GAPS"}, [][]string{{
		stringValue(capture["id"]),
		stringValue(capture["task_id"]),
		stringValue(capture["outcome"]),
		numberString(capture["revision"]),
		joinValues(capture["gaps"]),
	}})
	return nil
}

func memoryTaskID(cmd *cobra.Command) (string, error) {
	taskID, _ := cmd.Flags().GetString("task")
	if taskID = strings.TrimSpace(taskID); taskID == "" {
		taskID = strings.TrimSpace(os.Getenv("MULTICA_TASK_ID"))
	}
	if taskID == "" {
		return "", fmt.Errorf("task id is required: pass --task <id> or run inside a task with MULTICA_TASK_ID set")
	}
	return taskID, nil
}

func memoryCloseoutBody(cmd *cobra.Command) (map[string]any, error) {
	filePath, _ := cmd.Flags().GetString("file")
	sectionFlags := []string{
		"goal", "constraints", "decision", "rationale", "implementation",
		"failure-symptom", "failure-cause", "failure-remedy", "failure-risks",
		"procedure-step", "applicability", "evaluation-criteria", "test-results",
		"outcome-observed", "outcome-evidence", "observed-at",
	}
	hasFlags := false
	for _, flag := range sectionFlags {
		if cmd.Flags().Changed(flag) {
			hasFlags = true
			break
		}
	}
	if strings.TrimSpace(filePath) != "" {
		if hasFlags {
			return nil, fmt.Errorf("--file cannot be combined with closeout section flags")
		}
		return readMemoryJSONObject(cmd, "file", filePath)
	}
	if !hasFlags {
		return nil, fmt.Errorf("provide --file or at least one closeout section flag")
	}

	closeout := map[string]any{}
	add := func(section, field, flag string) {
		if !cmd.Flags().Changed(flag) {
			return
		}
		value, _ := cmd.Flags().GetString(flag)
		object, _ := closeout[section].(map[string]any)
		if object == nil {
			object = map[string]any{}
			closeout[section] = object
		}
		object[field] = value
	}
	add("problem", "goal", "goal")
	add("problem", "constraints", "constraints")
	add("decision", "choice", "decision")
	add("decision", "rationale", "rationale")
	add("implementation", "summary", "implementation")
	add("failure", "symptom", "failure-symptom")
	add("failure", "cause", "failure-cause")
	add("failure", "remedy", "failure-remedy")
	add("failure", "risks", "failure-risks")
	add("procedure", "applicability", "applicability")
	add("procedure", "evaluation_criteria", "evaluation-criteria")
	add("procedure", "test_results", "test-results")
	add("outcome", "observed", "outcome-observed")
	add("outcome", "evidence", "outcome-evidence")
	if cmd.Flags().Changed("procedure-step") {
		steps, _ := cmd.Flags().GetStringArray("procedure-step")
		procedure, _ := closeout["procedure"].(map[string]any)
		if procedure == nil {
			procedure = map[string]any{}
			closeout["procedure"] = procedure
		}
		procedure["steps"] = steps
	}
	if cmd.Flags().Changed("observed-at") {
		value, _ := cmd.Flags().GetString("observed-at")
		if value != "" {
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				return nil, fmt.Errorf("--observed-at must be RFC3339: %w", err)
			}
		}
		outcome, _ := closeout["outcome"].(map[string]any)
		if outcome == nil {
			outcome = map[string]any{}
			closeout["outcome"] = outcome
		}
		if value == "" {
			outcome["observed_at"] = nil
		} else {
			outcome["observed_at"] = value
		}
	}
	return closeout, nil
}

func runMemoryPropose(cmd *cobra.Command, _ []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	kind, _ := cmd.Flags().GetString("kind")
	title, _ := cmd.Flags().GetString("title")
	summary, _ := cmd.Flags().GetString("summary")
	if strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" || strings.TrimSpace(summary) == "" {
		return fmt.Errorf("--kind, --title, and --summary are required")
	}
	body := map[string]any{}
	if path, _ := cmd.Flags().GetString("body-file"); strings.TrimSpace(path) != "" {
		body, err = readMemoryJSONObject(cmd, "body-file", path)
		if err != nil {
			return err
		}
	}
	payload := map[string]any{"kind": kind, "title": title, "summary": summary, "body": body}
	if capture, _ := cmd.Flags().GetString("from-capture"); strings.TrimSpace(capture) != "" {
		payload["from_capture_id"] = strings.TrimSpace(capture)
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.PostJSON(ctx, "/api/memory/entries", payload, &response); err != nil {
		return memoryAPIError("propose memory entry", err)
	}
	return printMemoryEntryResponse(output, response)
}

func runMemoryRevise(cmd *cobra.Command, args []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	payload := map[string]any{}
	for _, flag := range []string{"kind", "title", "summary"} {
		if cmd.Flags().Changed(flag) {
			value, _ := cmd.Flags().GetString(flag)
			payload[flag] = value
		}
	}
	if path, _ := cmd.Flags().GetString("body-file"); strings.TrimSpace(path) != "" {
		body, readErr := readMemoryJSONObject(cmd, "body-file", path)
		if readErr != nil {
			return readErr
		}
		payload["body"] = body
	}
	if len(payload) == 0 {
		return fmt.Errorf("provide at least one of --kind, --title, --summary, or --body-file")
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.PostJSON(ctx, "/api/memory/entries/"+url.PathEscape(args[0])+"/revise", payload, &response); err != nil {
		return memoryAPIError("revise memory entry", err)
	}
	return printMemoryEntryResponse(output, response)
}

func runMemoryCite(cmd *cobra.Command, args []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	taskID, err := memoryTaskID(cmd)
	if err != nil {
		return err
	}
	note, _ := cmd.Flags().GetString("note")
	payload := map[string]any{"task_id": taskID, "entry_id": args[0], "note": note}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.PostJSON(ctx, "/api/memory/citations", payload, &response); err != nil {
		return memoryAPIError("cite memory entry", err)
	}
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	cli.PrintTable(os.Stdout, []string{"ID", "CREATED"}, [][]string{{
		stringValue(response["id"]), strconv.FormatBool(boolValue(response["created"])),
	}})
	return nil
}

func runMemoryOutcome(cmd *cobra.Command, _ []string) error {
	output, err := memoryOutput(cmd)
	if err != nil {
		return err
	}
	metric, _ := cmd.Flags().GetString("metric")
	unit, _ := cmd.Flags().GetString("unit")
	if strings.TrimSpace(metric) == "" || strings.TrimSpace(unit) == "" {
		return fmt.Errorf("--metric and --unit are required")
	}
	payload := map[string]any{"metric": metric, "unit": unit}
	for _, flag := range []string{"window-start", "window-end"} {
		if !cmd.Flags().Changed(flag) {
			continue
		}
		value, _ := cmd.Flags().GetString(flag)
		if value != "" {
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				return fmt.Errorf("--%s must be RFC3339: %w", flag, err)
			}
			payload[strings.ReplaceAll(flag, "-", "_")] = value
		}
	}
	for _, flag := range []string{"evidence", "entry", "issue"} {
		if !cmd.Flags().Changed(flag) {
			continue
		}
		value, _ := cmd.Flags().GetString(flag)
		key := flag
		if flag == "entry" || flag == "issue" {
			key += "_id"
		}
		payload[key] = value
	}
	for _, flag := range []string{"baseline", "observed"} {
		if cmd.Flags().Changed(flag) {
			value, _ := cmd.Flags().GetFloat64(flag)
			payload[flag] = value
		}
	}
	client, ctx, cancel, err := memoryClientContext(cmd)
	if err != nil {
		return err
	}
	defer cancel()
	var response map[string]any
	if err := client.PostJSON(ctx, "/api/memory/outcomes", payload, &response); err != nil {
		return memoryAPIError("record memory outcome", err)
	}
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	outcome, _ := response["outcome"].(map[string]any)
	cli.PrintTable(os.Stdout, []string{"ID", "METRIC", "BASELINE", "OBSERVED", "UNIT"}, [][]string{{
		stringValue(outcome["id"]),
		stringValue(outcome["metric"]),
		numberString(outcome["baseline"]),
		numberString(outcome["observed"]),
		stringValue(outcome["unit"]),
	}})
	return nil
}

func readMemoryJSONObject(cmd *cobra.Command, flagName, path string) (map[string]any, error) {
	if err := ensureFileFlagWithinWorkdir(cmd, flagName, "memory", path); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read --%s: %w", flagName, err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("decode --%s JSON: %w", flagName, err)
	}
	if object == nil {
		return nil, fmt.Errorf("--%s must contain a JSON object", flagName)
	}
	return object, nil
}

func printMemoryEntryResponse(output string, response map[string]any) error {
	if output == "json" {
		return cli.PrintJSON(os.Stdout, response)
	}
	entry, _ := response["entry"].(map[string]any)
	cli.PrintTable(os.Stdout, []string{"ID", "KIND", "TITLE", "STATUS", "REVISION"}, [][]string{{
		stringValue(entry["id"]),
		stringValue(entry["kind"]),
		stringValue(entry["title"]),
		stringValue(entry["status"]),
		numberString(entry["revision"]),
	}})
	return nil
}

func anySliceValue(value any) []any {
	items, _ := value.([]any)
	return items
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func numberString(value any) string {
	if value == nil {
		return ""
	}
	switch number := value.(type) {
	case float64:
		return strconv.FormatFloat(number, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(number), 'f', -1, 32)
	default:
		return fmt.Sprint(value)
	}
}

func boolValue(value any) bool {
	result, _ := value.(bool)
	return result
}

func joinValues(value any) string {
	items := anySliceValue(value)
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, stringValue(item))
	}
	return strings.Join(values, ", ")
}

func compactJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func memoryAPIError(action string, err error) error {
	if err == nil {
		return nil
	}
	var httpErr *cli.HTTPError
	if !errors.As(err, &httpErr) {
		return fmt.Errorf("%s: %w", action, err)
	}
	reason := cli.ServerMessage(err)
	statusReason := ""
	switch httpErr.StatusCode {
	case http.StatusBadRequest:
		statusReason = "invalid_request"
	case http.StatusUnauthorized:
		statusReason = "unauthorized"
	case http.StatusForbidden:
		statusReason = "forbidden"
	case http.StatusNotFound:
		statusReason = "not_found"
	case http.StatusConflict:
		statusReason = "conflict"
	case http.StatusUnprocessableEntity:
		statusReason = "unprocessable_entity"
	}
	if reason == "" {
		reason = statusReason
	} else if statusReason == "forbidden" || statusReason == "unauthorized" || statusReason == "not_found" {
		reason = statusReason + ": " + reason
	}
	if reason == "" {
		return fmt.Errorf("%s: %w", action, err)
	}
	return cli.WithUserMessage(action+": "+reason, err)
}
