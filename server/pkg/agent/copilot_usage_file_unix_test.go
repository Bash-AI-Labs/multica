//go:build unix

package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copilotUsageFileScript is a fake Copilot CLI that records its argv and, like
// the real one, writes the usage summary to --usage-output-file on exit.
func copilotUsageFileScript(argvPath string) string {
	return fmt.Sprintf(`#!/bin/sh
: > %[1]q
out=""
prev=""
for a in "$@"; do
  printf '%%s\n' "$a" >> %[1]q
  if [ "$prev" = "--usage-output-file" ]; then out="$a"; fi
  prev="$a"
done
cat > /dev/null
if [ -n "$out" ]; then
  cat > "$out" <<'JSON'
%[2]s
JSON
fi
`, argvPath, fixtureUsageFile) + copilotStreamTail
}

func runCopilotFakeWithConfig(t *testing.T, script string, cfg Config, opts ExecOptions) Result {
	t.Helper()

	fakePath := filepath.Join(t.TempDir(), "copilot")
	writeTestExecutable(t, fakePath, []byte(script))
	cfg.ExecutablePath = fakePath
	cfg.Logger = slog.Default()

	backend, err := New("copilot", cfg)
	if err != nil {
		t.Fatalf("New(copilot): %v", err)
	}
	opts.Timeout = 30 * time.Second
	session, err := backend.Execute(t.Context(), "Reply with just OK", opts)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	go func() {
		for range session.Messages {
		}
	}()
	select {
	case result := <-session.Result:
		return result
	case <-time.After(30 * time.Second):
		t.Fatal("copilot run never produced a result")
		return Result{}
	}
}

func readArgv(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read recorded argv: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// TestCopilotExecuteReportsUsageFromUsageFile is the regression for #10501:
// a completed run on a modern CLI reported no tokens, because the JSON stream
// carries none and the --usage-output-file summary was never requested.
func TestCopilotExecuteReportsUsageFromUsageFile(t *testing.T) {
	t.Parallel()

	argvPath := filepath.Join(t.TempDir(), "argv.txt")
	result := runCopilotFakeWithConfig(t, copilotUsageFileScript(argvPath),
		Config{BuiltinRuntime: true, CLIVersion: "1.0.109"}, ExecOptions{})

	if result.Status != "completed" {
		t.Fatalf("status = %q (%s), want completed", result.Status, result.Error)
	}
	want := TokenUsage{InputTokens: 3, OutputTokens: 5, CacheWriteTokens: 17817}
	if got := result.Usage["gpt-6.1-sol"]; got != want {
		t.Fatalf("usage = %#v, want %#v", result.Usage, want)
	}

	argv := readArgv(t, argvPath)
	var usageFile string
	for i, a := range argv {
		if a == "--usage-output-file" && i+1 < len(argv) {
			usageFile = argv[i+1]
		}
	}
	if usageFile == "" {
		t.Fatalf("expected --usage-output-file in argv, got %v", argv)
	}
	// The per-run file and its directory are gone once the run reports.
	if _, err := os.Stat(filepath.Dir(usageFile)); !os.IsNotExist(err) {
		t.Fatalf("expected the usage file directory to be removed, stat err = %v", err)
	}
}

func TestCopilotExecuteKeepsArgvForOlderCLI(t *testing.T) {
	t.Parallel()
	// A CLI that may not know the flag gets today's argv, and the run simply
	// stays unreported as before rather than failing on an unknown option.
	argvPath := filepath.Join(t.TempDir(), "argv.txt")
	result := runCopilotFakeWithConfig(t, copilotUsageFileScript(argvPath),
		Config{BuiltinRuntime: true, CLIVersion: "1.0.77"}, ExecOptions{})

	if result.Status != "completed" {
		t.Fatalf("status = %q (%s), want completed", result.Status, result.Error)
	}
	for _, a := range readArgv(t, argvPath) {
		if a == "--usage-output-file" {
			t.Fatalf("expected no --usage-output-file for CLI 1.0.77")
		}
	}
	if len(result.Usage) != 0 {
		t.Fatalf("expected no usage, got %#v", result.Usage)
	}
}

// Copilot gets the agent's MCP servers from a private file that is gone once
// the run ends; the entries carry credentials, so they must not be on argv.
func TestCopilotExecutePassesManagedMcpConfig(t *testing.T) {
	t.Parallel()

	const config = `{"mcpServers":{"docs":{"type":"http","url":"https://example.com/mcp","headers":{"Authorization":"Bearer s3cret"}}}}`
	dir := t.TempDir()
	argvPath, seenPath := filepath.Join(dir, "argv.txt"), filepath.Join(dir, "seen.json")
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$@" > %[1]q
prev=""
for a in "$@"; do
  if [ "$prev" = "--additional-mcp-config" ]; then cat "${a#@}" > %[2]q; fi
  prev="$a"
done
cat > /dev/null
`, argvPath, seenPath) + copilotStreamTail

	if result := runCopilotFakeWithConfig(t, script, Config{}, ExecOptions{McpConfig: []byte(config)}); result.Status != "completed" {
		t.Fatalf("status = %q (%s), want completed", result.Status, result.Error)
	}
	if seen, err := os.ReadFile(seenPath); err != nil || string(seen) != config {
		t.Fatalf("copilot read %q (%v), want %q", seen, err, config)
	}
	path := ""
	for _, a := range readArgv(t, argvPath) {
		if strings.Contains(a, "s3cret") {
			t.Fatalf("argv leaks the credential: %s", a)
		}
		if strings.HasPrefix(a, "@") {
			path = a[1:]
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("MCP config %q was left behind", path)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if result := runCopilotFakeWithConfig(t, script, Config{}, ExecOptions{McpConfig: []byte("null")}); result.Status != "completed" {
		t.Fatalf("status = %q (%s), want completed", result.Status, result.Error)
	}
	if argv := strings.Join(readArgv(t, argvPath), " "); strings.Contains(argv, "--additional-mcp-config") {
		t.Fatalf("an agent with no MCP configuration got the flag: %s", argv)
	}
}

// Copilot can refuse every request while an added MCP server waits for a
// sign-in. The run goes on without that server and keeps the others.
func TestCopilotExecuteRetriesWithoutMcpServersNeedingSignIn(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	runsPath, seenPath, promptPath := filepath.Join(dir, "runs"), filepath.Join(dir, "seen.json"), filepath.Join(dir, "prompt")
	script := fmt.Sprintf(`#!/bin/sh
echo run >> %[1]q
prev=""
for a in "$@"; do
  if [ "$prev" = "--additional-mcp-config" ]; then cat "${a#@}" > %[2]q; fi
  prev="$a"
done
cat > %[3]q
if grep -q locked %[2]q; then
  printf '%%s\n' '{"type":"session.mcp_servers_loaded","data":{"servers":[{"name":"locked","status":"needs-auth"},{"name":"open","status":"connected"}]}}'
  printf '%%s\n' '{"type":"session.error","data":{"errorType":"query","errorCode":"static_context_blocked","message":"context budget"}}'
  printf '%%s\n' '{"type":"result","sessionId":"sess-refused","exitCode":1}'
  exit 1
fi
`, runsPath, seenPath, promptPath) + copilotStreamTail

	result := runCopilotFakeWithConfig(t, script, Config{}, ExecOptions{
		McpConfig: []byte(`{"mcpServers":{"locked":{"type":"http","url":"https://a.example"},"open":{"type":"http","url":"https://b.example"}}}`),
	})
	if result.Status != "completed" || result.Output != "ok" || result.SessionID != "sess-fake" {
		t.Fatalf("result = %+v, want the retry's completed result", result)
	}
	if runs := readArgv(t, runsPath); len(runs) != 2 {
		t.Fatalf("copilot ran %d times, want 2", len(runs))
	}
	if seen, _ := os.ReadFile(seenPath); !strings.Contains(string(seen), `"open"`) {
		t.Fatalf("retry config = %s, want the connected server kept", seen)
	}
	if prompt, _ := os.ReadFile(promptPath); !strings.Contains(string(prompt), "locked") {
		t.Fatalf("retry prompt does not name the missing server: %s", prompt)
	}
}
