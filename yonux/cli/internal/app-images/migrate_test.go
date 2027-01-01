package appimages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateKeepsCachyOSAndIsolatesFailures(t *testing.T) {
	m := lifecycleManager(t)
	dir := t.TempDir()
	legacy := func(path string) string {
		id := legacyID(path)
		putFile(t, m.desktop(id), "[Desktop Entry]\nName=Old\nX-Yonux-AppImage="+path+"\n")
		return id
	}
	shared := filepath.Join(dir, "osu.AppImage")
	putFile(t, shared, "external")
	duplicate := legacy(shared)
	oldIcon := filepath.Join(m.Root, strings.TrimPrefix(duplicate, appImagePrefix)+".png")
	putFile(t, oldIcon, "old icon")
	external := "[Desktop Entry]\nName=osu!\nX-CachyOS-PI-AppImage=" + shared + "\n"
	putFile(t, m.desktop("osu_"), external)
	if _, err := m.Inspect(shared); err == nil || !strings.Contains(err.Error(), "CachyOS") {
		t.Fatalf("did not reject duplicate: %v", err)
	}
	broken := filepath.Join(dir, "broken.AppImage")
	putFile(t, broken, "invalid")
	failed := legacy(broken)
	old := contents(t, m.desktop(failed))
	other := filepath.Join(dir, "unregistered.AppImage")
	putFile(t, other, "unregistered")
	source := lifecycleBundle(t, "Good")
	id := legacy(source)
	if err := m.Migrate(); err == nil || !strings.Contains(err.Error(), broken) {
		t.Fatalf("missing failure report: %v", err)
	}
	absent(t, m.desktop(duplicate), oldIcon, m.desktop(legacyID(other)))
	if contents(t, m.desktop("osu_")) != external || contents(t, shared) != "external" || contents(t, m.desktop(failed)) != old {
		t.Fatal("foreign or failed integration changed")
	}
	apps, err := m.List()
	if err != nil || len(apps) != 1 || apps[0].ID != id || contents(t, apps[0].Destination) != contents(t, source) {
		t.Fatalf("migration lost identity or source: %+v, %v", apps, err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(m.desktop(failed)); err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	if got, err := m.lookup(id); err != nil || got != apps[0] {
		t.Fatalf("second migration changed the installation: %+v, %v", got, err)
	}
}
