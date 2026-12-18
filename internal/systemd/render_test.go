package systemd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
)

func TestRenderJobUnitsGolden(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		uid               uint32
		job               config.Job
		wantBaseName      string
		wantServiceGolden string
		wantTimerGolden   string
	}{
		{
			name: "hookless job",
			uid:  1000,
			job: config.Job{
				ID:   "npm-cache-verify",
				When: config.ScheduleList{"@hourly"},
				Run:  config.ShellCommand("npm --global cache verify"),
			},
			wantBaseName:      "timertab-u1000-npm-cache-verify-3e70124b9a",
			wantServiceGolden: "hookless.service.golden",
			wantTimerGolden:   "hookless.timer.golden",
		},
		{
			name: "hook-enabled job",
			uid:  1001,
			job: config.Job{
				ID:   "journal-scan",
				When: config.ScheduleList{"15 2 * * 1-5"},
				Run:  config.ShellCommand("echo run && date"),
				Env: map[string]string{
					"LANG": "C.UTF-8",
					"TZ":   "UTC",
				},
				Cwd: "/var/lib/timertab jobs",
				OnSuccess: &config.Hook{
					Command: "echo success",
					Env: map[string]string{
						"OK": "yes",
					},
				},
				OnFailure: &config.Hook{
					Command: `journalctl -u "$TIMERTAB_UNIT" -n 100 --no-pager`,
					Env: map[string]string{
						"FAIL_REASON": "job failed",
					},
				},
			},
			wantBaseName:      "timertab-u1001-journal-scan-c03dc4fac9",
			wantServiceGolden: "hooks-enabled.service.golden",
			wantTimerGolden:   "hooks-enabled.timer.golden",
		},
		{
			name: "percent specifiers",
			uid:  1002,
			job: config.Job{
				ID:   "percent-specifiers",
				When: config.ScheduleList{"@daily"},
				Run:  config.ShellCommand("date +%F && echo pct=100%"),
				Env: map[string]string{
					"DATE_FORMAT": "%Y-%m-%d",
					"LITERAL":     "100%",
				},
				Cwd: "/var/lib/timertab%jobs",
				Systemd: &config.Systemd{
					Service: &config.SystemdDirectiveSet{
						Map: map[string]string{
							"SyslogIdentifier": "raw-%n",
						},
					},
				},
				OnSuccess: &config.Hook{
					Command: "printf '%s\\n' done",
					Env: map[string]string{
						"HOOK_FORMAT": "%s",
					},
				},
			},
			wantBaseName:      "timertab-u1002-percent-specifiers-653fd0a73b",
			wantServiceGolden: "percent-specifiers.service.golden",
			wantTimerGolden:   "percent-specifiers.timer.golden",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := RenderJobUnits(tc.uid, config.DefaultInstanceID, tc.job)
			if err != nil {
				t.Fatalf("RenderJobUnits() error = %v", err)
			}

			if got.BaseName != tc.wantBaseName {
				t.Fatalf("BaseName = %q, want %q", got.BaseName, tc.wantBaseName)
			}

			if got.ServiceName != tc.wantBaseName+".service" {
				t.Fatalf("ServiceName = %q, want %q", got.ServiceName, tc.wantBaseName+".service")
			}

			if got.TimerName != tc.wantBaseName+".timer" {
				t.Fatalf("TimerName = %q, want %q", got.TimerName, tc.wantBaseName+".timer")
			}

			wantService := readRenderGolden(t, tc.wantServiceGolden)
			if strings.TrimRight(got.ServiceContent, "\n") != wantService {
				t.Fatalf("ServiceContent mismatch\nwant:\n%s\n\ngot:\n%s", wantService, strings.TrimRight(got.ServiceContent, "\n"))
			}

			wantTimer := readRenderGolden(t, tc.wantTimerGolden)
			if strings.TrimRight(got.TimerContent, "\n") != wantTimer {
				t.Fatalf("TimerContent mismatch\nwant:\n%s\n\ngot:\n%s", wantTimer, strings.TrimRight(got.TimerContent, "\n"))
			}
		})
	}
}

func TestRenderJobUnitsErrors(t *testing.T) {
	t.Parallel()

	_, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		When: config.ScheduleList{"@hourly"},
		Run:  config.ShellCommand("echo hi"),
	})
	if err == nil {
		t.Fatalf("RenderJobUnits() error = nil for empty id")
	}

	_, err = RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "ok-id",
		When: config.ScheduleList{"@every-second"},
		Run:  config.ShellCommand("echo hi"),
	})
	if err == nil {
		t.Fatalf("RenderJobUnits() error = nil for unsupported shorthand")
	}
}

func TestRenderJobUnitsWarnsAgainstDirectEdits(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "managed-job",
		When: config.ScheduleList{"@hourly"},
		Run:  config.ShellCommand("echo hi"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	for name, content := range map[string]string{
		units.ServiceName: units.ServiceContent,
		units.TimerName:   units.TimerContent,
	} {
		for _, line := range []string{generatedWarningLine, automationWarningLine, editInstructionLine} {
			if !strings.Contains(content, line+"\n") {
				t.Errorf("%s missing warning %q:\n%s", name, line, content)
			}
		}
	}
}

func TestRenderJobUnitsUsesOnBootSecForRebootSchedule(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "reboot-job",
		When: config.ScheduleList{"@reboot"},
		Run:  config.ShellCommand("echo hi"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.Contains(units.TimerContent, "OnBootSec=0\n") {
		t.Fatalf("TimerContent missing OnBootSec=0:\n%s", units.TimerContent)
	}
	if strings.Contains(units.TimerContent, "OnCalendar=@reboot") {
		t.Fatalf("TimerContent should not use OnCalendar for @reboot:\n%s", units.TimerContent)
	}
}

func TestRenderJobUnitsIncludesPersistentForEnabledPersistentTimers(t *testing.T) {
	t.Parallel()

	persistent := true
	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:         "persistent-job",
		When:       config.ScheduleList{"@daily"},
		Run:        config.ShellCommand("echo hi"),
		Persistent: &persistent,
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.Contains(units.TimerContent, "Persistent=true\n") {
		t.Fatalf("TimerContent missing Persistent=true:\n%s", units.TimerContent)
	}
}

func TestRenderJobUnitsOmitsPersistentByDefault(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "default-persistent",
		When: config.ScheduleList{"@daily"},
		Run:  config.ShellCommand("echo hi"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if strings.Contains(units.TimerContent, "Persistent=true") {
		t.Fatalf("TimerContent should not include Persistent=true by default:\n%s", units.TimerContent)
	}
}

func TestRenderJobUnitsRendersJitterAsSystemdTimespan(t *testing.T) {
	t.Parallel()

	cases := []struct {
		jitter string
		want   string
		micros int64
	}{
		{"5m", "5min", 300_000_000},
		{"1h", "1h", 3_600_000_000},
		{"5000000000ns", "5s", 5_000_000},
		{"1.5s", "1s 500ms", 1_500_000},
		{"1h30m0.000250s", "1h 30min 250us", 5_400_000_250},
	}

	_, analyzeErr := exec.LookPath("systemd-analyze")
	for _, tc := range cases {
		units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
			ID:     "jitter-job",
			When:   config.ScheduleList{"@daily"},
			Run:    config.ShellCommand("echo hi"),
			Jitter: tc.jitter,
		})
		if err != nil {
			t.Fatalf("RenderJobUnits(%q) error = %v", tc.jitter, err)
		}
		if !strings.Contains(units.TimerContent, "RandomizedDelaySec="+tc.want+"\n") {
			t.Fatalf("jitter %q: TimerContent missing RandomizedDelaySec=%s:\n%s", tc.jitter, tc.want, units.TimerContent)
		}

		if analyzeErr != nil {
			continue
		}
		output, err := exec.Command("systemd-analyze", "timespan", tc.want).CombinedOutput()
		if err != nil {
			t.Fatalf("systemd-analyze timespan %q failed: %v\n%s", tc.want, err, output)
		}
		if want := fmt.Sprintf("μs: %d\n", tc.micros); !strings.Contains(string(output), want) {
			t.Fatalf("systemd-analyze timespan %q = %s, want %s", tc.want, output, want)
		}
	}
}

func TestRenderJobUnitsAppendsTimezoneToCalendarSchedules(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "zoned-job",
		When: config.ScheduleList{"0 9 * * Mon", "@reboot"},
		TZ:   "America/New_York",
		Run:  config.ShellCommand("echo hi"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.Contains(units.TimerContent, "OnCalendar=Mon *-*-* 09:00:00 America/New_York\n") {
		t.Fatalf("TimerContent missing timezone calendar:\n%s", units.TimerContent)
	}
	if !strings.Contains(units.TimerContent, "OnBootSec=0\n") {
		t.Fatalf("TimerContent missing reboot schedule:\n%s", units.TimerContent)
	}
	if strings.Contains(units.TimerContent, "OnBootSec=0 America/New_York") {
		t.Fatalf("TimerContent should not append timezone to OnBootSec:\n%s", units.TimerContent)
	}
}

func TestRenderJobUnitsIncludesServiceLimits(t *testing.T) {
	t.Parallel()

	ioWeight := 500
	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "limited-job",
		When: config.ScheduleList{"@daily"},
		Run:  config.ShellCommand("echo hi"),
		Limits: &config.Limits{
			MemoryMax: "512M",
			CPUQuota:  "60%",
			IOWeight:  &ioWeight,
		},
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.Contains(units.ServiceContent, "MemoryMax=512M\n") {
		t.Fatalf("ServiceContent missing MemoryMax=512M:\n%s", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, "CPUQuota=60%\n") {
		t.Fatalf("ServiceContent missing CPUQuota=60%%:\n%s", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, "IOWeight=500\n") {
		t.Fatalf("ServiceContent missing IOWeight=500:\n%s", units.ServiceContent)
	}
}

func TestRenderJobUnitsIncludesRawSystemdOverridesFromMap(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "raw-map",
		When: config.ScheduleList{"@daily"},
		Run:  config.ShellCommand("echo hi"),
		Systemd: &config.Systemd{
			Service: &config.SystemdDirectiveSet{
				Map: map[string]string{
					"Restart":    "on-failure",
					"RestartSec": "20s",
				},
			},
			Timer: &config.SystemdDirectiveSet{
				Map: map[string]string{
					"AccuracySec": "2m",
					"WakeSystem":  "false",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.Contains(units.ServiceContent, "Restart=on-failure\n") {
		t.Fatalf("ServiceContent missing Restart override:\n%s", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, "RestartSec=20s\n") {
		t.Fatalf("ServiceContent missing RestartSec override:\n%s", units.ServiceContent)
	}
	if !strings.Contains(units.TimerContent, "AccuracySec=2m\n") {
		t.Fatalf("TimerContent missing AccuracySec override:\n%s", units.TimerContent)
	}
	if !strings.Contains(units.TimerContent, "WakeSystem=false\n") {
		t.Fatalf("TimerContent missing WakeSystem override:\n%s", units.TimerContent)
	}
}

func TestRenderJobUnitsPreservesRawSystemdOverrideOrderForList(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "raw-list",
		When: config.ScheduleList{"@daily"},
		Run:  config.ShellCommand("echo hi"),
		Systemd: &config.Systemd{
			Service: &config.SystemdDirectiveSet{
				Items: []config.SystemdDirective{
					{Name: "RestartSec", Value: "20s"},
					{Name: "Restart", Value: "on-failure"},
				},
			},
			Timer: &config.SystemdDirectiveSet{
				Items: []config.SystemdDirective{
					{Name: "WakeSystem", Value: "false"},
					{Name: "AccuracySec", Value: "2m"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	restartSecIdx := strings.Index(units.ServiceContent, "RestartSec=20s\n")
	restartIdx := strings.Index(units.ServiceContent, "Restart=on-failure\n")
	if restartSecIdx < 0 || restartIdx < 0 || restartSecIdx > restartIdx {
		t.Fatalf("ServiceContent does not preserve provided service override order:\n%s", units.ServiceContent)
	}

	wakeSystemIdx := strings.Index(units.TimerContent, "WakeSystem=false\n")
	accuracyIdx := strings.Index(units.TimerContent, "AccuracySec=2m\n")
	if wakeSystemIdx < 0 || accuracyIdx < 0 || wakeSystemIdx > accuracyIdx {
		t.Fatalf("TimerContent does not preserve provided timer override order:\n%s", units.TimerContent)
	}
}

func TestIsManagedUnitContentForUID(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# timertab-managed: true",
		"# timertab-uid: 1000",
		"# timertab-instance-id: timertab",
		"# timertab-job-id: sample",
		"[Unit]",
		"Description=sample",
	}, "\n")

	if !IsManagedUnitContentForUID(content, 1000, config.DefaultInstanceID) {
		t.Fatalf("IsManagedUnitContentForUID() = false, want true")
	}
	if IsManagedUnitContentForUID(content, 1001, config.DefaultInstanceID) {
		t.Fatalf("IsManagedUnitContentForUID() = true for wrong uid")
	}
	if IsManagedUnitContentForUID(strings.Replace(content, "# timertab-job-id: sample", "# timertab-job-id: ", 1), 1000, config.DefaultInstanceID) {
		t.Fatalf("IsManagedUnitContentForUID() = true for empty job id marker")
	}
}

func TestIsManagedUnitContentForUIDAcceptsLegacyDefaultInstanceUnits(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# timertab-managed: true",
		"# timertab-uid: 1000",
		"# timertab-job-id: sample",
		"[Unit]",
		"Description=sample",
	}, "\n")

	if !IsManagedUnitContentForUID(content, 1000, config.DefaultInstanceID) {
		t.Fatalf("IsManagedUnitContentForUID() = false for legacy default-instance markers")
	}
	if IsManagedUnitContentForUID(content, 1000, "work") {
		t.Fatalf("IsManagedUnitContentForUID() = true for custom instance without marker")
	}
}

func TestRenderJobUnitsSupportsMultilineCommandWithoutBreakingDirectiveLine(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "trim-test",
		When: config.ScheduleList{"@hourly"},
		Run:  config.ShellCommand("echo hello\n"),
		OnSuccess: &config.Hook{
			Command: "echo ok\n",
		},
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if strings.Contains(units.ServiceContent, "ExecStart=/bin/sh -lc \"echo hello\n\"") {
		t.Fatalf("service content contains raw newline in ExecStart directive: %q", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, "ExecStart=/bin/sh -lc \"echo hello\\n\"") {
		t.Fatalf("service content missing escaped multiline ExecStart command: %q", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, "echo ok\\n") {
		t.Fatalf("service content missing escaped multiline hook command: %q", units.ServiceContent)
	}
}

func TestRenderJobUnitsExecutesExplicitArgvWithoutShellWrapper(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, config.DefaultInstanceID, config.Job{
		ID:   "argv-job",
		When: config.ScheduleList{"@hourly"},
		Run:  config.ExecCommand("/usr/bin/env", "bash", "-lc", "date +%F"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if strings.Contains(units.ServiceContent, `ExecStart=/bin/sh -lc`) {
		t.Fatalf("ServiceContent unexpectedly used shell shorthand:\n%s", units.ServiceContent)
	}
	if !strings.Contains(units.ServiceContent, `ExecStart="/usr/bin/env" "bash" "-lc" "date +%%F"`) {
		t.Fatalf("ServiceContent missing explicit argv ExecStart:\n%s", units.ServiceContent)
	}
}

func TestRenderJobUnitsPrefixesCustomInstanceID(t *testing.T) {
	t.Parallel()

	units, err := RenderJobUnits(1000, "work", config.Job{
		ID:   "trim-test",
		When: config.ScheduleList{"@hourly"},
		Run:  config.ShellCommand("echo hello"),
	})
	if err != nil {
		t.Fatalf("RenderJobUnits() error = %v", err)
	}

	if !strings.HasPrefix(units.BaseName, "timertab-work-u1000-") {
		t.Fatalf("BaseName = %q, want custom instance prefix", units.BaseName)
	}
	if !strings.Contains(units.ServiceContent, "# timertab-instance-id: work\n") {
		t.Fatalf("ServiceContent missing custom instance marker:\n%s", units.ServiceContent)
	}
}

func TestSystemdQuotedEscapesControlCharacters(t *testing.T) {
	t.Parallel()

	got := systemdQuoted("line1\nline2\ttab%")
	want := "\"line1\\nline2\\ttab%%\""
	if got != want {
		t.Fatalf("systemdQuoted() = %q, want %q", got, want)
	}
}

func TestSystemdPathEscapesWhitespaceWithoutQuotes(t *testing.T) {
	t.Parallel()

	got := systemdPath(`/var/lib/timertab jobs\current%done`)
	want := `/var/lib/timertab\x20jobs\\current%%done`
	if got != want {
		t.Fatalf("systemdPath() = %q, want %q", got, want)
	}
}

func readRenderGolden(t *testing.T, name string) string {
	t.Helper()

	path := filepath.Join("testdata", "render", name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %q: %v", path, err)
	}

	return strings.TrimRight(string(b), "\n")
}
