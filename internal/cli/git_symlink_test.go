package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ginden/timertab/internal/config"
)

func TestAutoCommitRecordsSymlinkTargetContents(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "timertab test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "timertab test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")

	dir := t.TempDir()
	target := filepath.Join(dir, "actual.yaml")
	aliasDir := t.TempDir()
	alias := filepath.Join(aliasDir, "timertab.yaml")
	if err := os.WriteFile(target, []byte("version: 1\njobs: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	cfg := &config.File{Version: 1, Jobs: []config.Job{}}
	var stderr bytes.Buffer
	ctx := context.Background()
	for _, contents := range []string{"# first save\nversion: 1\njobs: []", "# second save\nversion: 1\njobs: []"} {
		if err := writeConfigFile(alias, []byte(contents+"\n")); err != nil {
			t.Fatal(err)
		}
		maybeAutoCommitConfig(ctx, &stderr, alias, cfg, "timertab: update config")
		committed, err := runGitCommand(ctx, dir, "show", "HEAD:actual.yaml")
		if err != nil {
			t.Fatalf("config target was not committed: %v\n%s", err, stderr.String())
		}
		if committed != contents {
			t.Fatalf("committed config = %q, want %q", committed, contents)
		}
	}
	if _, err := os.Stat(filepath.Join(aliasDir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("auto-commit created a repository beside the symlink: %v", err)
	}
}
