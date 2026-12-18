package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/ginden/timertab/internal/config"
)

func runRender(t *testing.T, dir, crontab string) error {
	t.Helper()
	cmd := NewRootCommand()
	cmd.SetIn(strings.NewReader(crontab))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"render", "--stdin", "--output", dir})
	return cmd.Execute()
}

func unitFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, pattern := range []string{"*.service", "*.timer"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range matches {
			out = append(out, filepath.Base(match))
		}
	}
	sort.Strings(out)
	return out
}

func unitsListedByYAML(t *testing.T, dir string) []string {
	t.Helper()
	cfg, err := config.LoadFromFile(filepath.Join(dir, "timertab.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := os.ReadFile(filepath.Join(dir, "REPORT.md"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, job := range cfg.Jobs {
		for _, suffix := range []string{".service", ".timer"} {
			matches, _ := filepath.Glob(filepath.Join(dir, "*-"+job.ID+"-*"+suffix))
			if len(matches) != 1 {
				t.Fatalf("job %q: units %v, want exactly one %s", job.ID, matches, suffix)
			}
			name := filepath.Base(matches[0])
			if !strings.Contains(string(report), "`"+name+"`") {
				t.Fatalf("REPORT.md does not list %s", name)
			}
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func TestRenderRefreshKeepsUnitsInSyncWithYAML(t *testing.T) {
	dir := t.TempDir()
	unrelated := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, crontab := range []string{
		"# old job\n@daily /opt/old-job\n",
		"# new job\n@hourly /opt/new-job\n",
		"",
	} {
		if err := runRender(t, dir, crontab); err != nil {
			t.Fatalf("render %q: %v", crontab, err)
		}
		got, want := unitFiles(t, dir), unitsListedByYAML(t, dir)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("after rendering %q: unit files %v, want %v", crontab, got, want)
		}
	}
	if len(unitFiles(t, dir)) != 0 {
		t.Fatalf("empty crontab left units: %v", unitFiles(t, dir))
	}
	if data, err := os.ReadFile(unrelated); err != nil || string(data) != "keep" {
		t.Fatalf("unrelated file changed: %q, %v", data, err)
	}
}

func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().IsRegular() {
			data, _ := os.ReadFile(path)
			out[entry.Name()] = string(data)
		} else {
			out[entry.Name()] = info.Mode().Type().String()
		}
	}
	return out
}

func TestRenderRefreshFailsBeforeChangingPreviousBundle(t *testing.T) {
	newCrontab := "# new job\n@hourly /opt/new-job\n"
	probe := t.TempDir()
	if err := runRender(t, probe, newCrontab); err != nil {
		t.Fatal(err)
	}
	newUnits := unitFiles(t, probe)

	cases := map[string]func(t *testing.T, dir string){
		"directory at a later file": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "REPORT.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(dir, "REPORT.md"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"foreign unit with the same name": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, newUnits[0]), []byte("[Service]\nExecStart=/bin/true\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"symlink at timertab.yaml": func(t *testing.T, dir string) {
			target := filepath.Join(t.TempDir(), "elsewhere.yaml")
			if err := os.WriteFile(target, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "timertab.yaml")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(dir, "timertab.yaml")); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if data, err := os.ReadFile(target); err != nil || string(data) != "mine" {
					t.Errorf("symlink target changed: %q, %v", data, err)
				}
			})
		},
	}

	for name, collide := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := runRender(t, dir, "# old job\n@daily /opt/old-job\n"); err != nil {
				t.Fatal(err)
			}
			collide(t, dir)
			before := snapshotDir(t, dir)

			err := runRender(t, dir, newCrontab)
			if err == nil || !strings.Contains(err.Error(), "refusing to") {
				t.Fatalf("render error = %v, want a collision diagnostic", err)
			}
			after := snapshotDir(t, dir)
			if len(after) != len(before) {
				t.Fatalf("directory entries changed:\nbefore %v\nafter  %v", before, after)
			}
			for entry, content := range before {
				if after[entry] != content {
					t.Fatalf("%s changed after failed render", entry)
				}
			}
		})
	}
}

func TestRenderWritesPrivateBundleFiles(t *testing.T) {
	oldUmask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(oldUmask) })

	crontab := "SECRET_TOKEN=distinctive-value\n@daily /opt/report\n"

	fresh := filepath.Join(t.TempDir(), "bundle")
	if err := runRender(t, fresh, crontab); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(fresh); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("new output directory mode = %v, %v; want 0700", info.Mode().Perm(), err)
	}

	// An existing readable directory and artifacts from an older render.
	existing := t.TempDir()
	if err := os.Chmod(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "timertab.yaml"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runRender(t, existing, crontab); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(existing); info.Mode().Perm() != 0o755 {
		t.Fatalf("existing output directory mode changed to %v", info.Mode().Perm())
	}

	for _, dir := range []string{fresh, existing} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 5 {
			t.Fatalf("%s: entries %v, want yaml, report, manifest and a unit pair", dir, entries)
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s mode = %v, want 0600", entry.Name(), info.Mode().Perm())
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, "timertab.yaml"))
		if err != nil || !strings.Contains(string(data), "distinctive-value") {
			t.Fatalf("owner cannot read the exported YAML: %v", err)
		}
	}
}
