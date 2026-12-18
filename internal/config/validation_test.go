package config

import (
	"strings"
	"testing"
)

func TestScheduleValidationRejected(t *testing.T) {
	invalid := []struct {
		name    string
		pattern string
	}{
		{"@reboot with command", "@reboot command"},
		{"missing field", "0 12 * *"},
		{"too many fields", "0 12 * * * extra"},
		{"invalid month value", "0 0 * 13 *"},
		{"out of hour range", "0 24 * * *"},
		{"negative minute", "60 * * * *"},
		{"unsupported shorthand", "@every 5m"},
		{"double dash", "0 0-0- * * *"},
		{"whitespace in token", "0 12 * * mon tue"},
	}

	for _, p := range invalid {
		t.Run(p.name, func(t *testing.T) {
			err := validateSchedule(p.pattern)
			if err == nil {
				t.Fatalf("Expected error for %q but got none", p.pattern)
			}
			t.Logf("Correctly rejected: %q -> %v", p.pattern, err)
		})
	}
}

func TestValidateSystemdOverridesRejectsBadDirectives(t *testing.T) {
	base := func(systemd *Systemd) *File {
		return &File{
			Version: 1,
			Jobs: []Job{{
				ID:      "demo",
				When:    ScheduleList{"@daily"},
				Run:     ShellCommand("echo demo"),
				Systemd: systemd,
			}},
		}
	}

	cases := []struct {
		name    string
		systemd *Systemd
		wantErr string
	}{
		{
			name: "newline injection in map value",
			systemd: &Systemd{Service: &SystemdDirectiveSet{
				Map: map[string]string{"Nice": "10\nExecStartPre=/bin/rm -rf x"},
			}},
			wantErr: "must not contain newlines",
		},
		{
			name: "carriage return in list value",
			systemd: &Systemd{Timer: &SystemdDirectiveSet{
				Items: []SystemdDirective{{Name: "AccuracySec", Value: "1m\r"}},
			}},
			wantErr: "must not contain newlines",
		},
		{
			name: "directive name with space",
			systemd: &Systemd{Service: &SystemdDirectiveSet{
				Map: map[string]string{"Bad Name": "1"},
			}},
			wantErr: "directive name",
		},
		{
			name: "directive name with equals",
			systemd: &Systemd{Service: &SystemdDirectiveSet{
				Items: []SystemdDirective{{Name: "Nice=10", Value: "x"}},
			}},
			wantErr: "directive name",
		},
		{
			name: "directive name starting with bracket",
			systemd: &Systemd{Timer: &SystemdDirectiveSet{
				Map: map[string]string{"[Service]": "x"},
			}},
			wantErr: "directive name",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := base(tc.systemd).Validate()
			if err == nil {
				t.Fatalf("Validate() error = nil, want %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestValidateSystemdOverridesAcceptsSpecifiersAndDuplicates(t *testing.T) {
	cfg := &File{
		Version: 1,
		Jobs: []Job{{
			ID:   "demo",
			When: ScheduleList{"@daily"},
			Run:  ShellCommand("echo demo"),
			Systemd: &Systemd{Service: &SystemdDirectiveSet{
				Items: []SystemdDirective{
					{Name: "ExecStartPre", Value: "/bin/echo %h"},
					{Name: "ExecStartPre", Value: "/bin/echo again"},
				},
			}},
		}},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil", err)
	}
}

func TestValidateJobTimezone(t *testing.T) {
	cfg := &File{
		Version: 1,
		Jobs: []Job{{
			ID:   "demo",
			When: ScheduleList{"@daily"},
			TZ:   "America/New_York",
			Run:  ShellCommand("echo demo"),
		}},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil", err)
	}

	cfg.Jobs[0].TZ = "No/Such_Zone"
	err := cfg.Validate()
	if err == nil {
		t.Fatalf("Validate() error = nil, want invalid timezone")
	}
	if !strings.Contains(err.Error(), "tz") {
		t.Fatalf("Validate() error = %q, want tz mention", err.Error())
	}
}

func TestLoadFromBytesRejectsInvalidDirectiveNameViaSchema(t *testing.T) {
	input := `version: 1
jobs:
  - id: demo
    when: "@daily"
    run: echo demo
    systemd:
      service:
        "Bad Name": "1"
`
	if _, err := LoadFromBytes([]byte(input)); err == nil {
		t.Fatalf("LoadFromBytes() error = nil, want schema violation")
	}
}

func TestScheduleValidationAccepted(t *testing.T) {
	valid := []struct {
		name    string
		pattern string
	}{
		{"@hourly", "@hourly"},
		{"@daily", "@daily"},
		{"@weekly", "@weekly"},
		{"@monthly", "@monthly"},
		{"@yearly", "@yearly"},
		{"@annually", "@annually"},
		{"@reboot", "@reboot"},
		{"simple cron", "0 12 * * *"},
		{"step values", "*/15 * * * *"},
		{"ranges", "1,3,5-7 * * * *"},
		{"weekday range", "0 9 * * 1-5"},
		{"month names", "0 0 1 jan *"},
		{"weekday names", "0 0 * * mon"},
	}

	for _, p := range valid {
		t.Run(p.name, func(t *testing.T) {
			err := validateSchedule(p.pattern)
			if err != nil {
				t.Fatalf("Expected no error for %q but got: %v", p.pattern, err)
			}
			t.Logf("Correctly accepted: %q", p.pattern)
		})
	}
}

func TestValidateWorkingDirectory(t *testing.T) {
	for _, cwd := range []string{"/srv/weekly reports", `/srv/back\slash`, "/srv/100%", "~", "/tmp/./x", "/opt/only-on-target"} {
		if err := validateWorkingDirectory(cwd); err != nil {
			t.Errorf("validateWorkingDirectory(%q) = %v, want nil", cwd, err)
		}
	}
	for cwd, want := range map[string]string{
		"relative":     "absolute path",
		"~/projects":   "absolute path",
		"/srv/../etc":  `".."`,
		"/srv/a\nb":    "control characters",
		"/srv/a\tb":    "control characters",
		"/srv/trail ":  "end with whitespace",
		`/srv/trail\`:  "end with a backslash",
		"/srv/nul\x00": "control characters",
	} {
		err := validateWorkingDirectory(cwd)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("validateWorkingDirectory(%q) = %v, want error containing %q", cwd, err, want)
		}
	}

	cfg := &File{Version: 1, Jobs: []Job{{ID: "rel", When: ScheduleList{"@daily"}, Cwd: "relative", Run: ShellCommand("true")}}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "cwd:") {
		t.Fatalf("Validate() = %v, want cwd field error", err)
	}
}

func TestValidateListFormExecutable(t *testing.T) {
	for _, run := range []RunCommand{
		ExecCommand("/usr/bin/env", "bash"),
		ExecCommand("true"),
		ExecCommand("/opt/only-on-target/bin/check"),
		ExecCommand("/bin/echo", "-n", "+x", "@y"),
		ShellCommand("./check"),
	} {
		if err := run.Validate(); err != nil {
			t.Errorf("Validate(%v) = %v, want nil", run.Argv(), err)
		}
	}
	for _, executable := range []string{"./check", "bin/check", "-/bin/false", "@/bin/true", ":/bin/true", "+/bin/true", "!/bin/true", "!!/bin/true"} {
		if err := ExecCommand(executable).Validate(); err == nil {
			t.Errorf("Validate([%q]) = nil, want error", executable)
		}
	}

	_, err := LoadFromBytes([]byte("version: 1\njobs:\n  - id: rel\n    when: '@daily'\n    cwd: /srv\n    run: ['./check']\n"))
	if err == nil || !strings.Contains(err.Error(), "absolute path or a bare command name") {
		t.Fatalf("LoadFromBytes() error = %v, want relative executable error", err)
	}
}
