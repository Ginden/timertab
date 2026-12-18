package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
	"github.com/ginden/timertab/internal/systemd"
)

type retryReloadExecutor struct {
	recordingExecutor
	failReload bool
}

func (e *retryReloadExecutor) DaemonReload(ctx context.Context) error {
	_ = e.recordingExecutor.DaemonReload(ctx)
	if e.failReload {
		e.failReload = false
		return errors.New("manager unavailable")
	}
	return nil
}

func TestApplyRetriesFailedReloadWithUnchangedFiles(t *testing.T) {
	for _, staleExtension := range []string{".service", ".timer"} {
		t.Run(staleExtension, func(t *testing.T) {
			executor := &retryReloadExecutor{failReload: true}
			t.Cleanup(stubApplyDeps(t, 1000, t.TempDir(), executor))
			originalShow := runSystemctlShow
			t.Cleanup(func() { runSystemctlShow = originalShow })
			runSystemctlShow = func(_ context.Context, args ...string) (string, string, error) {
				props := "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nNeedDaemonReload=no\n"
				for _, arg := range args {
					if strings.HasSuffix(arg, staleExtension) {
						props = strings.ReplaceAll(props, "NeedDaemonReload=no", "NeedDaemonReload=yes")
					}
				}
				return props, "", nil
			}
			cfg := &config.File{Version: 1, Jobs: []config.Job{{
				ID: "retry", When: config.ScheduleList{"@daily"}, Run: config.ShellCommand("echo ok"),
			}}}
			if _, err := applyEditedConfig(context.Background(), cfg); err == nil {
				t.Fatal("expected first apply to fail during daemon-reload")
			}
			executor.calls = nil
			report, err := applyEditedConfig(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Created)+len(report.Modified) != 0 {
				t.Fatalf("retry unexpectedly rewrote files: %#v", report)
			}
			if !report.ReloadedDaemon || len(executor.calls) != 1 || executor.calls[0] != "daemon-reload" {
				t.Fatalf("retry left the manager stale: report=%#v, calls=%v", report, executor.calls)
			}
		})
	}
}

// failingExecutor fails the named operations once each, recording every call.
type failingExecutor struct {
	recordingExecutor
	failOnce map[string]bool
}

func (e *failingExecutor) fail(op string) error {
	if e.failOnce[op] {
		e.failOnce[op] = false
		return errors.New("manager rejected " + op)
	}
	return nil
}

func (e *failingExecutor) DaemonReload(ctx context.Context) error {
	_ = e.recordingExecutor.DaemonReload(ctx)
	return e.fail("daemon-reload")
}

func (e *failingExecutor) DisableTimer(ctx context.Context, unit string) error {
	_ = e.recordingExecutor.DisableTimer(ctx, unit)
	return e.fail("disable")
}

func (e *failingExecutor) StopTimer(ctx context.Context, unit string) error {
	_ = e.recordingExecutor.StopTimer(ctx, unit)
	return e.fail("stop")
}

func healthyShow(t *testing.T) {
	t.Helper()
	originalShow := runSystemctlShow
	t.Cleanup(func() { runSystemctlShow = originalShow })
	runSystemctlShow = func(context.Context, ...string) (string, string, error) {
		return "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nNeedDaemonReload=no\n", "", nil
	}
}

func installJobs(t *testing.T, unitDir string, jobs ...config.Job) map[string][]string {
	t.Helper()
	executor := &recordingExecutor{}
	restore := stubApplyDeps(t, 1000, unitDir, executor)
	defer restore()
	if _, err := applyEditedConfig(context.Background(), &config.File{Version: 1, Jobs: jobs}); err != nil {
		t.Fatalf("initial apply: %v", err)
	}
	files := make(map[string][]string, len(jobs))
	for _, job := range jobs {
		rendered, err := systemd.RenderJobUnits(1000, config.DefaultInstanceID, job)
		if err != nil {
			t.Fatal(err)
		}
		files[job.ID] = []string{filepath.Join(unitDir, rendered.ServiceName), filepath.Join(unitDir, rendered.TimerName)}
	}
	return files
}

func recoveryJob(id string) config.Job {
	return config.Job{ID: id, When: config.ScheduleList{"@daily"}, Run: config.ShellCommand("echo " + id)}
}

func TestPruneKeepsDefinitionsWhenQuiescingFails(t *testing.T) {
	for _, op := range []string{"disable", "stop"} {
		t.Run(op, func(t *testing.T) {
			unitDir := t.TempDir()
			healthyShow(t)
			files := installJobs(t, unitDir, recoveryJob("gone"), recoveryJob("kept"))

			executor := &failingExecutor{failOnce: map[string]bool{op: true}}
			t.Cleanup(stubApplyDeps(t, 1000, unitDir, executor))
			cfg := &config.File{Version: 1, Jobs: []config.Job{recoveryJob("kept")}}
			if _, err := applyEditedConfig(context.Background(), cfg); err == nil {
				t.Fatalf("apply succeeded although %s failed", op)
			}
			for _, path := range append(files["gone"], files["kept"]...) {
				assertFileExists(t, path)
			}

			if _, err := applyEditedConfig(context.Background(), cfg); err != nil {
				t.Fatalf("retry: %v", err)
			}
			for _, path := range files["gone"] {
				assertFileMissing(t, path)
			}
			for _, path := range files["kept"] {
				assertFileExists(t, path)
			}
		})
	}
}

func TestApplyFinishesReloadAfterRemovingLastJob(t *testing.T) {
	unitDir := t.TempDir()
	healthyShow(t)
	files := installJobs(t, unitDir, recoveryJob("last"))

	executor := &failingExecutor{failOnce: map[string]bool{"daemon-reload": true}}
	t.Cleanup(stubApplyDeps(t, 1000, unitDir, executor))
	empty := &config.File{Version: 1, Jobs: []config.Job{}}
	if _, err := applyEditedConfig(context.Background(), empty); err == nil {
		t.Fatal("expected the reload after pruning to fail")
	}
	for _, path := range files["last"] {
		assertFileMissing(t, path)
	}

	// A fresh process sees no unit files, yet still owes the manager a reload.
	executor.calls = nil
	executor.failOnce["daemon-reload"] = true
	if _, err := applyEditedConfig(context.Background(), empty); err == nil {
		t.Fatal("retry must not succeed while the manager rejects the reload")
	}
	executor.calls = nil
	report, err := applyEditedConfig(context.Background(), empty)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if !report.ReloadedDaemon || strings.Join(executor.calls, ",") != "daemon-reload" {
		t.Fatalf("retry report=%#v calls=%v, want a single daemon-reload", report, executor.calls)
	}

	executor.calls = nil
	if _, err := applyEditedConfig(context.Background(), empty); err != nil {
		t.Fatal(err)
	}
	if len(executor.calls) != 0 {
		t.Fatalf("settled apply issued %v, want nothing", executor.calls)
	}
}

func TestPruneRemovesStaleServiceWithoutTimerAndRespectsOwnership(t *testing.T) {
	unitDir := t.TempDir()
	healthyShow(t)
	files := installJobs(t, unitDir, recoveryJob("orphan"), recoveryJob("kept"))
	orphanService, orphanTimer := files["orphan"][0], files["orphan"][1]
	if err := os.Remove(orphanTimer); err != nil {
		t.Fatal(err)
	}

	foreign := filepath.Join(unitDir, "timertab-u1000-foreign-0000000000.service")
	if err := os.WriteFile(foreign, []byte("[Service]\nExecStart=/bin/true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherInstance := filepath.Join(unitDir, "timertab-other-u1000-x-0000000000.service")
	if err := os.WriteFile(otherInstance, []byte(managedUnitContent(1000, "other", "x")), 0o644); err != nil {
		t.Fatal(err)
	}
	otherUID := filepath.Join(unitDir, "timertab-u1001-x-0000000000.service")
	if err := os.WriteFile(otherUID, []byte(managedUnitContent(1001, config.DefaultInstanceID, "x")), 0o644); err != nil {
		t.Fatal(err)
	}

	executor := &recordingExecutor{}
	t.Cleanup(stubApplyDeps(t, 1000, unitDir, executor))
	if _, err := applyEditedConfig(context.Background(), &config.File{Version: 1, Jobs: []config.Job{recoveryJob("kept")}}); err != nil {
		t.Fatal(err)
	}
	assertFileMissing(t, orphanService)
	for _, path := range append([]string{foreign, otherInstance, otherUID}, files["kept"]...) {
		assertFileExists(t, path)
	}
	for _, call := range executor.calls {
		if strings.HasPrefix(call, "disable") || strings.HasPrefix(call, "stop") {
			t.Fatalf("pruning a lone service issued %q", call)
		}
	}
}
