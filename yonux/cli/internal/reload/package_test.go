package reload

import (
	"os"
	"path/filepath"
	"testing"

	"joaocunha50/yonux-cli/internal/materialize"
	"joaocunha50/yonux-cli/internal/source"
)

func TestPackageRefresh(t *testing.T) {
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	root := t.TempDir()
	l := materialize.Layout{Base: filepath.Join(root, "base"), State: filepath.Join(root, "state"), Config: filepath.Join(root, "config")}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	schema := "shell/quickshell/config/HyprSettings.qml"
	body, err := os.ReadFile(filepath.Join("../../..", schema))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(l.Base, schema), string(body))
	write(filepath.Join(l.Base, "shell/matugen/config.toml"), "settings")
	version := filepath.Join(l.Base, "version")
	asset := filepath.Join(l.Base, "hypr/hyprland.lua")
	write(filepath.Join(l.Base, "shell/quickshell/shell.qml"), "shell")
	dest := filepath.Join(l.Config, "hypr/hyprland.lua")
	userFiles := map[string]string{
		filepath.Join(l.Config, "hypr/user.lua"):        "local user lua",
		filepath.Join(l.Preferences(), "hypr/user.lua"): "overlay user lua",
	}
	for path, body := range userFiles {
		write(path, body)
	}
	write(filepath.Join(l.Base, "hypr/user.lua"), "shipped user lua")
	refresh := func(automatic bool, want string) {
		t.Helper()
		run := Package
		if automatic {
			run = PackageUpgrade
		}
		if err := run(l); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(dest)
		if err != nil || string(got) != want {
			t.Fatalf("configuration = %q, %v; want %q", got, err, want)
		}
		for path, body := range userFiles {
			got, err := os.ReadFile(path)
			if err != nil || string(got) != body {
				t.Errorf("%s = %q, %v; want %q", path, got, err, body)
			}
		}
	}
	write(version, "1")
	write(asset, "first")
	write(dest, "unmanaged")
	refresh(true, "unmanaged")
	refresh(false, "first")
	write(asset, "changed")
	refresh(true, "first")
	refresh(false, "changed")
	write(version, "2")
	write(asset, "upgraded")
	if err := source.Save(l.State, source.Source{Checkout: root}); err != nil {
		t.Fatal(err)
	}
	refresh(true, "changed")
	if err := source.Clear(l.State); err != nil {
		t.Fatal(err)
	}
	refresh(true, "upgraded")
	write(asset, "next")
	refresh(true, "upgraded")
	write(version, "3")
	prefs := filepath.Join(l.Config, "yonux/hypr.json")
	write(prefs, "{")
	if err := PackageUpgrade(l); err == nil {
		t.Fatal("expected invalid preferences to prevent completion")
	}
	write(prefs, "{}")
	write(asset, "retried")
	refresh(true, "retried")
}
