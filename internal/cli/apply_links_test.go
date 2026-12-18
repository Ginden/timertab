package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
	"github.com/ginden/timertab/internal/systemd"
)

func linkTestJob(t *testing.T, id string) (config.Job, systemd.RenderedUnits) {
	t.Helper()
	job := config.Job{ID: id, When: config.ScheduleList{"@daily"}, Run: config.ShellCommand("echo " + id)}
	rendered, err := systemd.RenderJobUnits(1000, config.DefaultInstanceID, job)
	if err != nil {
		t.Fatal(err)
	}
	return job, rendered
}

func assertLink(t *testing.T, path, target string) {
	t.Helper()
	got, err := os.Readlink(path)
	if err != nil || got != target {
		t.Fatalf("link %s = %q, %v; want -> %q", path, got, err, target)
	}
}

func TestApplyRefusesLinkAtDesiredUnitName(t *testing.T) {
	for name, target := range map[string]func(t *testing.T, rendered systemd.RenderedUnits) string{
		"link to a generated file elsewhere": func(t *testing.T, rendered systemd.RenderedUnits) string {
			path := filepath.Join(t.TempDir(), rendered.TimerName)
			if err := os.WriteFile(path, []byte(rendered.TimerContent), 0o644); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"mask": func(*testing.T, systemd.RenderedUnits) string { return "/dev/null" },
	} {
		t.Run(name, func(t *testing.T) {
			unitDir := t.TempDir()
			job, rendered := linkTestJob(t, "demo")
			linkTarget := target(t, rendered)
			linkPath := filepath.Join(unitDir, rendered.TimerName)
			if err := os.Symlink(linkTarget, linkPath); err != nil {
				t.Fatal(err)
			}
			var targetBefore []byte
			if linkTarget != "/dev/null" {
				targetBefore, _ = os.ReadFile(linkTarget)
			}

			executor := &recordingExecutor{}
			defer stubApplyDeps(t, 1000, unitDir, executor)()
			cfg := &config.File{Version: 1, Jobs: []config.Job{job}}

			for _, run := range []func(context.Context, *config.File) (applyReport, error){previewEditedConfig, applyEditedConfig} {
				_, err := run(context.Background(), cfg)
				if err == nil || !strings.Contains(err.Error(), rendered.TimerName) || !strings.Contains(err.Error(), "refusing to replace") {
					t.Fatalf("error = %v, want a link conflict naming %s", err, rendered.TimerName)
				}
			}
			if len(executor.calls) != 0 {
				t.Fatalf("systemctl calls = %v, want none", executor.calls)
			}
			assertLink(t, linkPath, linkTarget)
			assertFileMissing(t, filepath.Join(unitDir, rendered.ServiceName))
			if linkTarget != "/dev/null" {
				if after, _ := os.ReadFile(linkTarget); string(after) != string(targetBefore) {
					t.Fatalf("link target changed")
				}
			}
		})
	}
}

func TestApplyLeavesUnrelatedNamespaceLinksAlone(t *testing.T) {
	unitDir := t.TempDir()
	job, rendered := linkTestJob(t, "demo")
	_, aliasRendered := linkTestJob(t, "alias")
	_, danglingRendered := linkTestJob(t, "dangling")

	aliasTarget := filepath.Join(t.TempDir(), "real.timer")
	if err := os.WriteFile(aliasTarget, []byte(aliasRendered.TimerContent), 0o644); err != nil {
		t.Fatal(err)
	}
	aliasPath := filepath.Join(unitDir, aliasRendered.TimerName)
	danglingPath := filepath.Join(unitDir, danglingRendered.ServiceName)
	if err := os.Symlink(aliasTarget, aliasPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent/timertab.service", danglingPath); err != nil {
		t.Fatal(err)
	}

	executor := &recordingExecutor{}
	defer stubApplyDeps(t, 1000, unitDir, executor)()
	if _, err := applyEditedConfig(context.Background(), &config.File{Version: 1, Jobs: []config.Job{job}}); err != nil {
		t.Fatalf("applyEditedConfig() error = %v", err)
	}

	for _, call := range executor.calls {
		if strings.Contains(call, aliasRendered.TimerName) || strings.Contains(call, danglingRendered.ServiceName) {
			t.Fatalf("systemctl call %q touched an operator link", call)
		}
	}
	assertLink(t, aliasPath, aliasTarget)
	assertLink(t, danglingPath, "/nonexistent/timertab.service")
	assertFileExists(t, filepath.Join(unitDir, rendered.TimerName))

	rows, err := collectDoctorRows(unitDir, 1000, config.DefaultInstanceID, []config.Job{job})
	if err != nil {
		t.Fatalf("collectDoctorRows() error = %v", err)
	}
	classes := make(map[string]string, len(rows))
	for _, row := range rows {
		classes[row.Unit] = row.Class
	}
	if classes[aliasRendered.TimerName] != "link" || classes[danglingRendered.ServiceName] != "dangling-link" || classes[rendered.TimerName] != "active-config" {
		t.Fatalf("doctor classes = %v", classes)
	}
}
