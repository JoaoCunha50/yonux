package status

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"joaocunha50/yonux-cli/internal/materialize"
	"joaocunha50/yonux-cli/internal/source"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func collect(t *testing.T, packageBase string) Status {
	t.Helper()
	s, err := Collect(packageBase)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCollect(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("YONUX_BASE", "")
	installed := filepath.Join(root, "package")
	put(t, filepath.Join(installed, "version"), "r1-1\n")
	put(t, filepath.Join(installed, "hypr/hyprland.lua"), "package")

	s := collect(t, installed)
	if s.Source != "package" || s.Base != installed || s.Package != "r1-1" || s.Installed || len(s.Missing) != 0 {
		t.Fatalf("before install: %+v", s)
	}

	clone := filepath.Join(root, "clone")
	put(t, filepath.Join(clone, "yonux/hypr/hyprland.lua"), "clone")
	put(t, filepath.Join(clone, "yonux/shell/quickshell/shell.qml"), "shell")
	for _, args := range [][]string{
		{"init", "-q"}, {"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "first"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", clone}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	l, err := materialize.UserLayout()
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Save(l.State, source.Source{Checkout: clone}); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(l.Preferences(), "hypr/hyprland.lua"), "mine")
	put(t, filepath.Join(l.Preferences(), "hypr/extra.lua"), "extra")
	l.Base = filepath.Join(clone, "yonux")
	if err := materialize.Materialize(l); err != nil {
		t.Fatal(err)
	}
	s = collect(t, installed)
	overrides := []materialize.Override{{Path: "hypr/extra.lua"}, {Path: "hypr/hyprland.lua", ReplacesBase: true}}
	if s.Source != "development" || s.Base != l.Base || s.Commit == "" || s.LocalChanges || s.Managed != 3 || len(s.Outdated) != 0 || !slices.Equal(s.Overrides, overrides) {
		t.Fatalf("development: %+v", s)
	}

	put(t, filepath.Join(clone, "untracked"), "")
	if err := os.Remove(filepath.Join(l.Preferences(), "hypr/extra.lua")); err != nil {
		t.Fatal(err)
	}
	s = collect(t, installed)
	if !s.LocalChanges || !slices.Equal(s.Outdated, []string{"hypr/extra.lua"}) {
		t.Fatalf("removed override: %+v", s)
	}

	if err := os.RemoveAll(clone); err != nil {
		t.Fatal(err)
	}
	if s = collect(t, installed); s.Source != "development" || s.BaseFound {
		t.Fatalf("missing clone: %+v", s)
	}
	t.Setenv("YONUX_BASE", installed)
	if s = collect(t, installed); s.Source != "override" || s.Base != installed {
		t.Fatalf("override: %+v", s)
	}
}
