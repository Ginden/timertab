package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run the real entry point in a child process so stdout and stderr
// are genuine, separate process streams rather than writers set on a command.

func TestMain(m *testing.M) {
	if os.Getenv("TIMERTAB_TEST_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type cliResult struct {
	stdout, stderr string
	exitCode       int
}

func runCLI(t *testing.T, configDir string, args ...string) cliResult {
	t.Helper()

	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(),
		"TIMERTAB_TEST_RUN_MAIN=1",
		"TIMERTAB_CONFIG_DIR="+configDir,
		"XDG_CONFIG_HOME="+filepath.Join(configDir, "xdg"),
		"NO_COLOR=1",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	result := cliResult{stdout: stdout.String(), stderr: stderr.String()}
	if exitErr, ok := err.(*exec.ExitError); ok {
		result.exitCode = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return result
}

func writeConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "timertab.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadOnlyCommandsWriteResultsToStdout(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeConfig(t, dir, "version: 1\njobs:\n  - id: demo\n    when: \"@daily\"\n    run: \"true\"\n")

	for _, args := range [][]string{{"print-path"}, {"--print-path"}} {
		got := runCLI(t, dir, args...)
		if got.exitCode != 0 || got.stdout != cfgPath+"\n" || got.stderr != "" {
			t.Errorf("%v = %+v, want config path on stdout only", args, got)
		}
	}

	if got := runCLI(t, dir, "validate"); got.exitCode != 0 || got.stdout != "ok\n" || got.stderr != "" {
		t.Errorf("validate = %+v, want ok on stdout only", got)
	}

	got := runCLI(t, dir, "diff")
	if got.exitCode != 0 || !strings.Contains(got.stdout, "would create ") || !strings.Contains(got.stdout, "summary: create=2") {
		t.Errorf("diff = %+v, want plan on stdout", got)
	}
}

func TestStatusJSONIsParseableWithoutJobs(t *testing.T) {
	missing := t.TempDir()
	empty := t.TempDir()
	writeConfig(t, empty, "version: 1\njobs: []\n")

	for name, dir := range map[string]string{"missing": missing, "empty": empty} {
		got := runCLI(t, dir, "status", "--json")
		var payload struct {
			Jobs []json.RawMessage `json:"jobs"`
		}
		if got.exitCode != 0 || json.Unmarshal([]byte(got.stdout), &payload) != nil || payload.Jobs == nil || len(payload.Jobs) != 0 {
			t.Errorf("%s config: status --json = %+v, want an empty jobs array on stdout", name, got)
		}
	}

	if got := runCLI(t, missing, "status"); got.exitCode != 0 || got.stdout != "" || !strings.Contains(got.stderr, "no timertab config found") {
		t.Errorf("missing config: status = %+v, want notice on stderr", got)
	}
}

func TestDetailedStatusRejectsJSONRegardlessOfConfig(t *testing.T) {
	missing := t.TempDir()
	present := t.TempDir()
	writeConfig(t, present, "version: 1\njobs:\n  - id: demo\n    when: \"@daily\"\n    run: \"true\"\n")

	for name, dir := range map[string]string{"missing": missing, "present": present} {
		got := runCLI(t, dir, "status", "demo", "--json")
		if got.exitCode == 0 || got.stdout != "" || !strings.Contains(got.stderr, "--json is only supported for summary status") {
			t.Errorf("%s config: status demo --json = %+v, want error on stderr", name, got)
		}
	}
}
