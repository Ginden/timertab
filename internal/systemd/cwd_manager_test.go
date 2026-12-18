package systemd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ginden/timertab/internal/config"
)

// TestWorkingDirectoryParsedByUserManager loads rendered services into the
// invoking user's manager and checks the working directory of a harmless
// process. It installs transient units under $XDG_RUNTIME_DIR, so it only runs
// when TIMERTAB_TEST_USER_MANAGER=1.
func TestWorkingDirectoryParsedByUserManager(t *testing.T) {
	if os.Getenv("TIMERTAB_TEST_USER_MANAGER") != "1" {
		t.Skip("set TIMERTAB_TEST_USER_MANAGER=1 to run against the user manager")
	}
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		t.Skip("XDG_RUNTIME_DIR is not set")
	}
	unitDir := filepath.Join(runtimeDir, "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	systemctl := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("systemctl --user %v: %v\n%s", args, err, out)
		}
	}

	base := t.TempDir()
	for idx, name := range []string{"weekly reports", `back\slash`, "pct%x"} {
		cwd := filepath.Join(base, name)
		if err := os.Mkdir(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		outFile := filepath.Join(base, "pwd-"+string(rune('a'+idx)))
		units, err := RenderJobUnits(uint32(os.Getuid()), "cwdprobe", config.Job{
			ID:   "cwd-probe-" + string(rune('a'+idx)),
			When: config.ScheduleList{"@daily"},
			Cwd:  cwd,
			Run:  config.ExecCommand("/bin/sh", "-c", `pwd > "$1"`, "sh", outFile),
		})
		if err != nil {
			t.Fatal(err)
		}
		servicePath := filepath.Join(unitDir, units.ServiceName)
		if err := os.WriteFile(servicePath, []byte(units.ServiceContent), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Remove(servicePath)
			_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		})

		systemctl("daemon-reload")
		systemctl("start", units.ServiceName)

		got, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSuffix(string(got), "\n") != cwd {
			t.Errorf("service ran in %q, want %q", strings.TrimSpace(string(got)), cwd)
		}
	}
}
