package icons

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFallbackIconsAfterInstall(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	roots := []string{user, system}
	add := func(root, path string) string {
		t.Helper()
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	add(system, "icons/hicolor/scalable/apps/example.svg")
	add(user, "icons/hicolor/16x16/apps/example.png")
	app := add(user, "icons/hicolor/48x48/apps/example.png")
	legacy := add(system, "pixmaps/legacy.xpm")
	add(user, "pixmaps/tray.txt")
	before := Find(roots)
	if before["example"] != app || before["legacy"] != legacy || before["tray"] != "" {
		t.Fatalf("unexpected initial lookup: %v", before)
	}
	tray := add(system, "icons/hicolor/scalable/status/tray.svg")
	if got := Find(roots)["tray"]; got != tray {
		t.Fatalf("tray = %q, want %q", got, tray)
	}
}
