package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// bundleManifestName lists the files a render wrote, so the next render into
// the same directory can remove unit pairs that are no longer part of the
// bundle without touching anything else in the directory.
const bundleManifestName = ".timertab-bundle"

const bundleManifestHeader = "# timertab review bundle: files written by the last render\n"

type bundleFile struct {
	name    string
	content []byte
}

// writeBundle replaces the bundle in dir with files. Bundle files contain
// imported commands and environment values, so they are written owner-only.
//
// Every destination is checked before anything changes, and all content is
// staged in temporary files first, so a failed refresh leaves the previous
// bundle intact. Staged files are then renamed into place and unit files
// listed by the previous manifest but absent from this bundle are removed.
// Renaming works inside a bind-mounted directory; the directory itself is never
// replaced, and its permissions stay under the user's control.
func writeBundle(dir string, files []bundleFile) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	names := make(map[string]struct{}, len(files)+1)
	for _, file := range files {
		names[file.name] = struct{}{}
	}
	files = append(files, bundleFile{name: bundleManifestName, content: bundleManifest(files)})

	for _, file := range files {
		if err := checkBundleDestination(dir, file.name); err != nil {
			return err
		}
	}
	previous, err := readBundleManifest(dir)
	if err != nil {
		return err
	}

	owner := bundleOwner(dir)
	staged := make([]string, 0, len(files))
	cleanup := func() {
		for _, path := range staged {
			_ = os.Remove(path)
		}
	}
	for _, file := range files {
		path, err := stageBundleFile(dir, file.content, owner)
		if err != nil {
			cleanup()
			return fmt.Errorf("write %s: %w", filepath.Join(dir, file.name), err)
		}
		staged = append(staged, path)
	}

	for idx, file := range files {
		if err := os.Rename(staged[idx], filepath.Join(dir, file.name)); err != nil {
			cleanup()
			return fmt.Errorf("replace %s: %w", filepath.Join(dir, file.name), err)
		}
		staged[idx] = ""
	}

	for _, name := range previous {
		if _, kept := names[name]; kept || !isBundleUnitName(name) {
			continue
		}
		path := filepath.Join(dir, name)
		if isRenderedUnitFile(path) {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove obsolete %s: %w", path, err)
			}
		}
	}

	return nil
}

func bundleManifest(files []bundleFile) []byte {
	var b strings.Builder
	b.WriteString(bundleManifestHeader)
	for _, file := range files {
		b.WriteString(file.name)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// readBundleManifest returns the file names listed by a previous render. A
// directory without a manifest has no previous bundle files to clean up.
func readBundleManifest(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, bundleManifestName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read previous bundle manifest: %w", err)
	}

	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "#") || name != filepath.Base(name) || name == ".." {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// checkBundleDestination refuses to replace anything that is not a file from
// a previous render: links (whose targets must survive), directories, and unit
// files that timertab did not render.
func checkBundleDestination(dir, name string) error {
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace %s: it is not a regular file; move it away or choose another output directory", path)
	}
	if isBundleUnitName(name) && !isRenderedUnitFile(path) {
		return fmt.Errorf("refusing to overwrite %s: it is not a timertab-rendered unit; move it away or choose another output directory", path)
	}
	return nil
}

func isBundleUnitName(name string) bool {
	return strings.HasSuffix(name, ".service") || strings.HasSuffix(name, ".timer")
}

func isRenderedUnitFile(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return parseUnitMarkers(string(content)).managed
}

type fileOwner struct {
	uid, gid int
}

// bundleOwner reports who should own the bundle files. Rendering as root into
// a directory owned by someone else, as in a rootful Docker bind mount, hands
// the private files to that directory's owner so they can read them.
func bundleOwner(dir string) *fileOwner {
	if os.Geteuid() != 0 {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid == 0 {
		return nil
	}
	return &fileOwner{uid: int(stat.Uid), gid: int(stat.Gid)}
}

func stageBundleFile(dir string, content []byte, owner *fileOwner) (string, error) {
	tmp, err := os.CreateTemp(dir, ".timertab-render-*")
	if err != nil {
		return "", err
	}
	path := tmp.Name()
	fail := func(err error) (string, error) {
		_ = tmp.Close()
		_ = os.Remove(path)
		return "", err
	}

	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if owner != nil {
		if err := tmp.Chown(owner.uid, owner.gid); err != nil {
			return fail(err)
		}
	}
	if _, err := tmp.Write(content); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}
