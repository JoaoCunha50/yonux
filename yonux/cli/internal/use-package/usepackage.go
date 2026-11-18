// Package usepackage switches an existing user configuration from a checkout
// selected by dev-apply to the already installed Yonux package.
package usepackage

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"joaocunha50/yonux-cli/internal/source"
)

type Target struct {
	PackageCLI  string
	PackageBase string
	State       string
	Bin         string
}

// Run asks the packaged CLI to apply its own assets. Dev selection is left
// untouched when that apply or local binary cleanup fails. The source record is
// cleared last, so only a complete handoff selects packaged assets for later runs.
func Run(t Target) error {
	if err := validate(t); err != nil {
		return err
	}
	cmd := exec.Command(t.PackageCLI, "apply")
	cmd.Env = replaceEnv(os.Environ(), "YONUX_BASE", t.PackageBase)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("apply installed package: %w", err)
	}
	for _, name := range []string{"yonux-ipc", "yonux"} {
		if err := os.Remove(filepath.Join(t.Bin, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove dev binary %s: %w", name, err)
		}
	}
	if err := source.Clear(t.State); err != nil {
		return err
	}
	return nil
}

func validate(t Target) error {
	info, err := os.Stat(t.PackageCLI)
	if err != nil {
		return fmt.Errorf("installed package CLI: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("installed package CLI %s is not executable", t.PackageCLI)
	}
	for _, rel := range []string{"hypr/hyprland.lua", "shell/quickshell/shell.qml"} {
		path := filepath.Join(t.PackageBase, filepath.FromSlash(rel))
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("installed package asset %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("installed package asset %s is not a regular file", path)
		}
	}
	return nil
}

func replaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}
