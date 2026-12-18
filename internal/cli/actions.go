package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/ginden/timertab/internal/config"
	"github.com/ginden/timertab/internal/progress"
	"github.com/ginden/timertab/internal/systemctl"
)

var runSystemctlApply = applyEditedConfig
var runDryRunPlan = previewEditedConfig

const warningPrefix = "⚠️"
const errorPrefix = "🚨"

func listConfig(cmd *cobra.Command, cfgPath string) error {
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "# no timertab file found")
			return nil
		}
		return err
	}

	var out bytes.Buffer
	fmt.Fprintf(&out, "# %s\n", cfgPath)
	out.Write(data)
	if len(data) == 0 || data[len(data)-1] != '\n' {
		out.WriteString("\n")
	}

	_, err = io.WriteString(cmd.OutOrStdout(), highlightForCommand(cmd, "yaml", out.String()))
	if err != nil {
		return err
	}

	return nil
}

func editConfig(cmd *cobra.Command, cfgPath string, noApply, dryRun, noCommit bool) error {
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp("", "timertab-edit-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	defer os.Remove(tmpName)

	var beforeConfig *config.File
	existing, err := os.ReadFile(cfgPath)
	if err == nil {
		beforeConfig = parseConfigForAutoCommit(existing)
		if _, err := tmpFile.Write(existing); err != nil {
			_ = tmpFile.Close()
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		_ = tmpFile.Close()
		return err
	} else {
		if _, err := io.WriteString(tmpFile, config.DefaultTemplate); err != nil {
			_ = tmpFile.Close()
			return err
		}
	}

	if err := tmpFile.Close(); err != nil {
		return err
	}

	editor, err := resolveEditor()
	if err != nil {
		return err
	}

	for {
		// Run via shell so values like EDITOR=\"code --wait\" work.
		editCmd := exec.CommandContext(cmd.Context(), "sh", "-lc", `$EDITOR_CMD "$1"`, "timertab-editor", tmpName)
		editCmd.Env = append(os.Environ(), "EDITOR_CMD="+editor)
		// Passing a buffered reader to exec.Cmd causes os/exec to copy (and consume)
		// it before the editor exits. Keep such input for the invalid-config prompt;
		// an actual terminal remains available to interactive editors.
		if input, ok := cmd.InOrStdin().(*os.File); ok {
			editCmd.Stdin = input
		}
		editCmd.Stdout = cmd.OutOrStdout()
		editCmd.Stderr = cmd.ErrOrStderr()
		if err := editCmd.Run(); err != nil {
			return fmt.Errorf("editor failed: %w", err)
		}

		editedRaw, err := os.ReadFile(tmpName)
		if err != nil {
			return err
		}

		progress.Printf(cmd.Context(), "timertab: validating edited config")
		loaded, out, err := prepareEditedConfigForSave(editedRaw)
		if err != nil {
			printEditValidationError(cmd, err)
			again, promptErr := promptEditAgain(cmd)
			if promptErr != nil {
				return promptErr
			}
			if !again {
				return errors.New("edit aborted; invalid config discarded")
			}
			continue
		}

		configChanged := !bytes.Equal(existing, out)

		if dryRun {
			progress.Printf(cmd.Context(), "timertab: building reconcile preview")
			report, err := runDryRunPlan(cmd.Context(), loaded)
			if err != nil {
				return err
			}
			printDryRunReport(cmd, report)
			return nil
		}

		progress.Printf(cmd.Context(), "timertab: saving config to %s", cfgPath)
		if err := writeConfigFile(cfgPath, out); err != nil {
			return err
		}

		if noApply {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "timertab: saved %s (no apply)\n", cfgPath)
			if !noCommit {
				maybeAutoCommitEditedConfig(cmd.Context(), cmd.ErrOrStderr(), cfgPath, beforeConfig, loaded, configChanged)
			}
			return nil
		}

		progress.Printf(cmd.Context(), "timertab: reconciling systemd units")
		report, err := runSystemctlApply(cmd.Context(), loaded)
		if err != nil {
			return err
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "timertab: saved %s\n", cfgPath)
		printApplyReport(cmd, report)

		if !noCommit {
			maybeAutoCommitEditedConfig(cmd.Context(), cmd.ErrOrStderr(), cfgPath, beforeConfig, loaded, configChanged)
		}

		return nil
	}
}

func prepareEditedConfigForSave(raw []byte) (*config.File, []byte, error) {
	loaded, err := config.LoadFromBytes(raw)
	if err != nil {
		return nil, nil, err
	}

	originalIDs := snapshotJobIDs(loaded.Jobs)
	if err := loaded.NormalizeIDs(); err != nil {
		return nil, nil, err
	}

	// Preserve the user's hand-edited layout whenever normalization is a no-op.
	// Reformatting only to prove validity would make repeated edit cycles noisy.
	if !jobIDsChanged(originalIDs, loaded.Jobs) {
		// Keep exact user formatting/comments when IDs are already present.
		return loaded, raw, nil
	}

	out, err := injectGeneratedIDsIntoYAML(raw, loaded)
	if err == nil && configYAMLMatches(out, loaded) {
		return loaded, out, nil
	}

	// Fallback to canonical marshaling if node-based patching fails.
	out, marshalErr := loaded.MarshalYAML()
	if marshalErr != nil {
		return nil, nil, marshalErr
	}

	return loaded, out, nil
}

func snapshotJobIDs(jobs []config.Job) []string {
	ids := make([]string, len(jobs))
	for idx, job := range jobs {
		ids[idx] = job.ID
	}
	return ids
}

func jobIDsChanged(before []string, after []config.Job) bool {
	if len(before) != len(after) {
		return true
	}
	for idx, job := range after {
		if before[idx] != job.ID {
			return true
		}
	}
	return false
}

func injectGeneratedIDsIntoYAML(raw []byte, normalized *config.File) ([]byte, error) {
	// Patch only the missing ids back into the original node tree so comments and
	// field ordering survive automatic ID generation.
	return patchConfigYAML(raw, func(doc *yaml.Node) error {
		jobsNode, err := jobsSequenceNode(doc)
		if err != nil {
			return err
		}
		return patchMissingJobIDs(jobsNode, normalized.Jobs)
	})
}

func mappingNodeValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for idx := 0; idx+1 < len(node.Content); idx += 2 {
		keyNode := node.Content[idx]
		if keyNode.Kind == yaml.ScalarNode && keyNode.Value == key {
			return node.Content[idx+1]
		}
	}
	return nil
}

func parseConfigForAutoCommit(buf []byte) *config.File {
	if len(buf) == 0 {
		return nil
	}

	loaded, err := config.LoadFromBytes(buf)
	if err != nil {
		return nil
	}
	if err := loaded.NormalizeIDs(); err != nil {
		return nil
	}

	return loaded
}

func printDryRunReport(cmd *cobra.Command, report applyReport) {
	for _, path := range report.Created {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "would create %s\n", path)
	}
	for _, path := range report.Modified {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "would modify %s\n", path)
	}
	for _, path := range report.Deleted {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "would delete %s\n", path)
	}

	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "summary: create=%d modify=%d delete=%d\n", len(report.Created), len(report.Modified), len(report.Deleted))
}

func printApplyReport(cmd *cobra.Command, report applyReport) {
	for _, path := range report.Created {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "created %s\n", path)
	}
	for _, path := range report.Modified {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "modified %s\n", path)
	}
	for _, path := range report.Deleted {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "deleted %s\n", path)
	}
	for _, unit := range report.DisabledTimers {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "disabled %s\n", unit)
	}
	for _, unit := range report.StoppedTimers {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "stopped %s\n", unit)
	}
	if report.ReloadedDaemon {
		label := strings.TrimSpace(report.DaemonLabel)
		if label == "" {
			label = systemctl.UserScope.DaemonLabel()
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "reloaded %s\n", label)
	}
	for _, unit := range report.EnabledTimers {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "enabled %s\n", unit)
	}
	for _, unit := range report.StartedTimers {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "started %s\n", unit)
	}
	for _, warning := range report.Warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s %s\n", warningPrefix, warning)
	}
}

func printEditValidationError(cmd *cobra.Command, err error) {
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s timertab: config is invalid: %v\n", errorPrefix, err)
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s timertab: choose edit again or quit and discard\n", errorPrefix)
}

func promptEditAgain(cmd *cobra.Command) (bool, error) {
	for {
		_, _ = fmt.Fprint(cmd.ErrOrStderr(), "timertab: invalid config; (e)dit again or (q)uit and discard? [e/q] ")
		var answer string
		if _, err := fmt.Fscanln(cmd.InOrStdin(), &answer); err != nil {
			if errors.Is(err, io.EOF) {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr())
				return false, nil
			}
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "e", "edit":
			return true, nil
		case "q", "quit":
			return false, nil
		}
	}
}

func resolveEditor() (string, error) {
	for _, key := range []string{"VISUAL", "EDITOR"} {
		value := strings.TrimSpace(os.Getenv(key))
		if value != "" {
			return value, nil
		}
	}

	if _, err := exec.LookPath("editor"); err == nil {
		return "editor", nil
	}
	if _, err := exec.LookPath("vi"); err == nil {
		return "vi", nil
	}

	return "", errors.New("no editor found; set $VISUAL or $EDITOR")
}
