package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
	"github.com/ginden/timertab/internal/systemctl"
)

// batchShowFake answers `systemctl show` like systemd: one block per queried
// unit, in argument order, separated by blank lines.
type batchShowFake struct {
	calls     int
	props     func(unit string) string
	failBatch bool
}

func (f *batchShowFake) show(_ context.Context, args ...string) (string, string, error) {
	f.calls++
	var units []string
	for _, arg := range args {
		if strings.HasSuffix(arg, ".service") || strings.HasSuffix(arg, ".timer") {
			units = append(units, arg)
		}
	}
	if f.failBatch && len(units) > 1 {
		return "", "Unit x.timer could not be found.", errors.New("exit status 1")
	}
	blocks := make([]string, 0, len(units))
	for _, unit := range units {
		blocks = append(blocks, f.props(unit))
	}
	return strings.Join(blocks, "\n\n") + "\n", "", nil
}

func stubShow(t *testing.T, fake *batchShowFake) {
	t.Helper()
	original := runSystemctlShow
	t.Cleanup(func() { runSystemctlShow = original })
	runSystemctlShow = fake.show
}

func manyJobs(n int) []config.Job {
	jobs := make([]config.Job, 0, n)
	for i := 0; i < n; i++ {
		jobs = append(jobs, config.Job{ID: fmt.Sprintf("job-%03d", i), When: config.ScheduleList{"@daily"}, Run: config.ShellCommand("true")})
	}
	return jobs
}

func TestHealthyApplyAndStatusBatchPropertyQueries(t *testing.T) {
	unitDir := t.TempDir()
	jobs := manyJobs(100)
	cfg := &config.File{Version: 1, Jobs: jobs}

	executor := &recordingExecutor{}
	t.Cleanup(stubApplyDeps(t, 1000, unitDir, executor))
	fake := &batchShowFake{props: func(string) string {
		return "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nNeedDaemonReload=no"
	}}
	stubShow(t, fake)

	if _, err := applyEditedConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	executor.calls = nil
	fake.calls = 0
	if _, err := applyEditedConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if fake.calls > 4 {
		t.Fatalf("healthy apply issued %d property queries for 200 units, want a few batches", fake.calls)
	}
	if len(executor.calls) != 0 {
		t.Fatalf("healthy apply mutated the manager: %v", executor.calls)
	}

	fake.calls = 0
	rows, err := collectStatusRows(context.Background(), systemctl.UserScope, 1000, config.DefaultInstanceID, jobs)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls > 4 {
		t.Fatalf("status issued %d property queries, want a few batches", fake.calls)
	}
	for idx, row := range rows {
		if row.ID != jobs[idx].ID {
			t.Fatalf("rows[%d] = %q, want config order", idx, row.ID)
		}
	}
}

func TestBatchedStatusAttributesStateToTheRightJob(t *testing.T) {
	jobs := manyJobs(5)
	missingTimer := "job-001"
	failedService := "job-003"

	for _, failBatch := range []bool{false, true} {
		t.Run(fmt.Sprintf("fallback=%v", failBatch), func(t *testing.T) {
			fake := &batchShowFake{failBatch: failBatch, props: func(unit string) string {
				switch {
				case strings.Contains(unit, missingTimer) && strings.HasSuffix(unit, ".timer"):
					return "LoadState=not-found\nLastTriggerUSec=n/a\nNextElapseUSecRealtime=n/a"
				case strings.HasSuffix(unit, ".timer"):
					return "LoadState=loaded\nLastTriggerUSec=Fri 2026-03-06 10:00:00 CET\nLastTriggerUSecMonotonic=5\nNextElapseUSecRealtime=Sat 2026-03-07 10:00:00 CET"
				case strings.Contains(unit, failedService):
					return "LoadState=loaded\nResult=exit-code\nExecMainStartTimestampMonotonic=0"
				default:
					return "LoadState=loaded\nResult=success\nExecMainStartTimestampMonotonic=0"
				}
			}}
			stubShow(t, fake)

			rows, err := collectStatusRows(context.Background(), systemctl.UserScope, 1000, config.DefaultInstanceID, jobs)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				wantResult, wantNext := "pass", "Sat 2026-03-07 10:00 CET"
				switch row.ID {
				case missingTimer:
					wantResult, wantNext = "never ran", "unknown"
				case failedService:
					wantResult = "fail"
				}
				if row.Result != wantResult || row.NextTrigger != wantNext {
					t.Errorf("%s: result=%q next=%q, want %q %q", row.ID, row.Result, row.NextTrigger, wantResult, wantNext)
				}
			}
			if failBatch && fake.calls != 2+2*len(jobs) {
				t.Errorf("fallback issued %d calls, want 2 failed batches plus one per unit", fake.calls)
			}
		})
	}
}

func TestBatchedApplyReloadsForPendingServiceOfOneJob(t *testing.T) {
	unitDir := t.TempDir()
	jobs := manyJobs(3)
	cfg := &config.File{Version: 1, Jobs: jobs}

	executor := &recordingExecutor{}
	t.Cleanup(stubApplyDeps(t, 1000, unitDir, executor))
	healthy := "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nNeedDaemonReload=no"
	stubShow(t, &batchShowFake{props: func(string) string { return healthy }})
	if _, err := applyEditedConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}

	stubShow(t, &batchShowFake{props: func(unit string) string {
		if strings.Contains(unit, "job-001") && strings.HasSuffix(unit, ".service") {
			return strings.Replace(healthy, "NeedDaemonReload=no", "NeedDaemonReload=yes", 1)
		}
		return healthy
	}})
	executor.calls = nil
	report, err := applyEditedConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !report.ReloadedDaemon || strings.Join(executor.calls, ",") != "daemon-reload" {
		t.Fatalf("report=%#v calls=%v, want only a daemon-reload", report, executor.calls)
	}
	if entries, _ := os.ReadDir(unitDir); len(entries) != 6 {
		t.Fatalf("unit dir has %d entries, want the 6 unit files", len(entries))
	}
}
