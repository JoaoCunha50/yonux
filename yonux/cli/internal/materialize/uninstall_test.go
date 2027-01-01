package materialize

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidBasePreservesInstallation(t *testing.T) {
	l := layout(t)
	mustMaterialize(t, l)
	active := filepath.Join(l.Config, "hypr/hyprland.lua")
	manifest := read(t, l.manifestPath())
	l.Base = t.TempDir()
	write(t, filepath.Join(l.Base, "appimages/demo.AppImage"), "not a base")
	if err := Materialize(l); err == nil || !strings.Contains(err.Error(), "invalid Yonux base") {
		t.Fatalf("expected invalid base, got %v", err)
	}
	if read(t, active) != "base hypr" || read(t, l.manifestPath()) != manifest {
		t.Fatal("invalid base changed the installed configuration")
	}
}

func TestUninstallRestoresBackupsAndPreservesPreferences(t *testing.T) {
	l := layout(t)
	original := filepath.Join(l.Config, "hypr/hyprland.lua")
	user := filepath.Join(l.Config, "hypr/user.lua")
	overlayUser := filepath.Join(l.Preferences(), "hypr/user.lua")
	prefs := filepath.Join(l.Preferences(), "hypr/override.lua")
	store := filepath.Join(l.Config, "yonux/hypr.json")
	write(t, original, "original")
	write(t, user, "user lua")
	write(t, overlayUser, "overlay user lua")
	write(t, prefs, "override")
	write(t, store, "settings")
	mustMaterialize(t, l)
	mustMaterialize(t, l)
	generated := filepath.Join(l.Config, "yonux/keybindings.lua")
	write(t, generated, "-- Generated from keybindings.json by yonux. Data only.\nreturn {}\n")
	l.Base = filepath.Join(t.TempDir(), "missing")
	for range 2 {
		if _, err := Uninstall(l); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{
		original: "original", user: "user lua", overlayUser: "overlay user lua",
		prefs: "override", store: "settings",
	} {
		if got := read(t, file); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	for _, file := range []string{l.manifestPath(), generated, filepath.Join(l.Config, "hypr/override.lua"), filepath.Join(l.Config, "quickshell/yonux/shell.qml")} {
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			t.Errorf("%s was not removed: %v", file, err)
		}
	}
}

func TestUninstallRestoresDirectoryLinkWithoutLosingEdits(t *testing.T) {
	l := layout(t)
	target := filepath.Join(t.TempDir(), "original")
	write(t, filepath.Join(target, "hyprland.lua"), "external config")
	write(t, filepath.Join(target, "user.lua"), "external user lua")
	if err := os.MkdirAll(l.Config, 0o755); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(l.Config, "hypr")
	if err := os.Symlink(target, live); err != nil {
		t.Fatal(err)
	}
	mustMaterialize(t, l)
	write(t, filepath.Join(live, "user.lua"), "new user lua")
	paths, err := Uninstall(l)
	if err != nil || len(paths) != 1 {
		t.Fatalf("uninstall: %v, %v", paths, err)
	}
	if link, err := os.Readlink(live); err != nil || link != target {
		t.Fatalf("restored link = %q, %v", link, err)
	}
	if read(t, filepath.Join(paths[0], "user.lua")) != "new user lua" || read(t, filepath.Join(target, "hyprland.lua")) != "external config" {
		t.Fatal("uninstall lost a local edit or changed the original target")
	}
}

func TestUninstallRefusesSymlinkedManagedParent(t *testing.T) {
	l := layout(t)
	mustMaterialize(t, l)
	target := t.TempDir()
	foreign := filepath.Join(target, "shell.qml")
	write(t, foreign, "foreign")
	parent := filepath.Join(l.Config, "quickshell/yonux")
	if err := os.Rename(parent, parent+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, parent); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(l); err == nil {
		t.Fatal("uninstall accepted a symlinked parent")
	}
	if read(t, foreign) != "foreign" || read(t, filepath.Join(l.Config, "hypr/hyprland.lua")) != "base hypr" {
		t.Fatal("uninstall changed files despite refusing the symlink")
	}
}
