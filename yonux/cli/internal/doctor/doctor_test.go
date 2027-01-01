package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"joaocunha50/yonux-cli/internal/materialize"
)

func put(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func fakeCommand(t *testing.T, dir, name, script string) {
	t.Helper()
	put(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n", 0o755)
}

func find(t *testing.T, r Report, name string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %q check in %+v", name, r)
	return Check{}
}

func setup(t *testing.T) (materialize.Layout, string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	base := filepath.Join(root, "base")
	t.Setenv("HOME", root)
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("YONUX_BASE", base)
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	schema := "shell/quickshell/config/HyprSettings.qml"
	body, err := os.ReadFile(filepath.Join("../../..", schema))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(base, schema), string(body), 0o644)
	put(t, filepath.Join(base, "shell/quickshell/shell.qml"), "shell", 0o644)
	put(t, filepath.Join(base, "hypr/hyprland.lua"), "base", 0o644)
	for _, p := range programs {
		fakeCommand(t, bin, p.command, "exit 0")
	}
	fakeCommand(t, bin, "yonux-ipc", "exit 0")
	l, err := materialize.DefaultLayout()
	if err != nil {
		t.Fatal(err)
	}
	return l, bin
}

func run(t *testing.T, bin string) Report {
	t.Helper()
	r, err := Run(bin)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDoctorConfigurationLifecycle(t *testing.T) {
	l, bin := setup(t)
	if c := find(t, run(t, bin), "Configuration"); c.Level != Error || c.Fix != "yonux install" {
		t.Fatalf("before install: %+v", c)
	}
	if err := materialize.Materialize(l); err != nil {
		t.Fatal(err)
	}
	r := run(t, bin)
	if err := r.Err(); err != nil {
		t.Fatalf("healthy installation: %v: %+v", err, r)
	}
	live := filepath.Join(l.Config, "hypr/hyprland.lua")
	put(t, live, "edited", 0o644)
	r = run(t, bin)
	if c := find(t, r, "Configuration"); c.Level != Warning || !strings.Contains(c.Detail, "hypr/hyprland.lua") || r.Err() != nil {
		t.Fatalf("edited file: %+v", c)
	}
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	if c := find(t, run(t, bin), "Configuration"); c.Level != Error || !strings.Contains(c.Detail, "hypr/hyprland.lua") {
		t.Fatalf("missing file: %+v", c)
	}
	t.Setenv("YONUX_BASE", t.TempDir())
	if c := find(t, run(t, bin), "Source"); c.Level != Error {
		t.Fatalf("empty base: %+v", c)
	}
}

func TestDoctorPreferencesAndPrograms(t *testing.T) {
	l, bin := setup(t)
	store := filepath.Join(l.Config, "yonux/bar.json")
	put(t, store, "{", 0o644)
	for _, name := range []string{"cliphist", "unsquashfs", "yonux-ipc"} {
		if err := os.Remove(filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	r := run(t, bin)
	if c := find(t, r, "Preferences"); c.Level != Error || !strings.Contains(c.Detail, store) {
		t.Fatalf("invalid store: %+v", c)
	}
	if c := find(t, r, "Programs"); c.Level != Error || !strings.HasSuffix(c.Fix, " cliphist squashfs-tools") {
		t.Fatalf("missing programs: %+v", c)
	}
	if c := find(t, r, "yonux-ipc"); c.Level != Error {
		t.Fatalf("missing backend: %+v", c)
	}
	if c := find(t, r, "Session"); c.Level != Skipped {
		t.Fatalf("session without Hyprland: %+v", c)
	}
}

func TestDoctorSession(t *testing.T) {
	_, bin := setup(t)
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "current")
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	t.Setenv("XDG_CURRENT_DESKTOP", "Hyprland")
	systemctl := func(signature, failed string) {
		fakeCommand(t, bin, "systemctl", `case "$2" in
show-environment) printf 'WAYLAND_DISPLAY=wayland-1\nXDG_CURRENT_DESKTOP=Hyprland\nHYPRLAND_INSTANCE_SIGNATURE=`+signature+`\n' ;;
list-units) printf '`+failed+`' ;;
show) echo 0 ;;
esac`)
	}
	fakeCommand(t, bin, "hyprctl", `echo '[""]'`)
	fakeCommand(t, bin, "busctl", "echo u 6")
	systemctl("current", "")
	names := []string{"Hyprland configuration", "Session environment", "User services", "Screen sharing portal"}
	r := run(t, bin)
	for _, name := range names {
		if c := find(t, r, name); c.Level != OK {
			t.Errorf("healthy session: %+v", c)
		}
	}
	fakeCommand(t, bin, "hyprctl", `echo '["line 3: bad value"]'`)
	fakeCommand(t, bin, "busctl", "echo 'No such interface' >&2; exit 1")
	systemctl("previous", `pipewire.service loaded failed failed PipeWire\n`)
	r = run(t, bin)
	for i, want := range []string{"bad value", "HYPRLAND_INSTANCE_SIGNATURE", "pipewire.service", "No such interface"} {
		if c := find(t, r, names[i]); c.Level != Error || !strings.Contains(c.Detail, want) {
			t.Errorf("broken session: %+v", c)
		}
	}
}
