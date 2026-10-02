package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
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
