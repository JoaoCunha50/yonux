package appimages

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func lifecycleManager(t *testing.T) Manager {
	dir := t.TempDir()
	return Manager{Root: filepath.Join(dir, "data with spaces"), Applications: filepath.Join(dir, "applications"), Cache: filepath.Join(dir, "cache")}
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be absent, got %v", path, err)
		}
	}
}

func lifecycleBundle(t *testing.T, name string) string {
	t.Helper()
	for _, tool := range []string{"mksquashfs", "unsquashfs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	putFile(t, filepath.Join(root, "demo.desktop"), "[Desktop Entry]\nType=Application\nName="+name+"\nExec=demo %U\nIcon=demo\nX-Yonux-AppImage=/untrusted\n")
	putFile(t, filepath.Join(root, "demo.svg"), "<svg></svg>")
	image := filepath.Join(dir, "image")
	cmd := exec.Command("mksquashfs", root, image, "-noappend", "-processors", "1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var header elf.Header64
	copy(header.Ident[:], "\x7fELF\x02\x01\x01\x00AI\x02")
	header.Shoff = uint64(binary.Size(header))
	var bundle bytes.Buffer
	if err := binary.Write(&bundle, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	bundle.WriteString(contents(t, image))
	path := filepath.Join(dir, "download.AppImage")
	putFile(t, path, bundle.String())
	return path
}

func TestManagedLifecycle(t *testing.T) {
	m := lifecycleManager(t)
	source := lifecycleBundle(t, "Demo")
	original := contents(t, source)
	preview, err := m.Inspect(source)
	if err != nil || preview.Installed || preview.Name != "Demo" || filepath.Dir(preview.Icon) != m.Cache || contents(t, preview.Icon) != "<svg></svg>" {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	absent(t, preview.Destination, m.desktop(preview.ID))
	app, err := m.Install(source, false, "")
	if err != nil || !app.Installed || app.ID != preview.ID || app.Destination != preview.Destination || app.Icon == preview.Icon {
		t.Fatalf("install: %+v, %v", app, err)
	}
	stat, err := os.Stat(app.Destination)
	if err != nil || stat.Mode()&0o100 == 0 || contents(t, app.Destination) != original {
		t.Fatalf("not an executable copy: %v", err)
	}
	launcher := contents(t, m.desktop(app.ID))
	if !strings.Contains(launcher, "Exec=\""+app.Destination+"\" %U\n") || desktopEntryValue([]byte(launcher), "X-Yonux-AppImage") != app.Destination {
		t.Fatalf("incorrect launcher: %s", launcher)
	}
	alias := filepath.Join(t.TempDir(), "another name.AppImage")
	putFile(t, alias, original)
	seen, err := m.Inspect(alias)
	if err != nil || !seen.Installed || seen.ID != app.ID || seen.Source != alias {
		t.Fatalf("duplicate inspection: %+v, %v", seen, err)
	}
	again, err := m.Install(alias, false, "")
	if err != nil || again != seen {
		t.Fatalf("duplicate install: %+v, %v", again, err)
	}
	repaired, err := m.Install(alias, true, "")
	if err != nil || repaired.ID != app.ID || contents(t, repaired.Destination) != original {
		t.Fatalf("reinstall: %+v, %v", repaired, err)
	}
	absent(t, app.Destination, app.Icon)
	broken := filepath.Join(t.TempDir(), "broken.AppImage")
	putFile(t, broken, "invalid")
	launcher = contents(t, m.desktop(app.ID))
	if _, err := m.Replace(app.ID, broken); err == nil || contents(t, m.desktop(app.ID)) != launcher || contents(t, repaired.Destination) != original {
		t.Fatal("failed replacement damaged the live integration")
	}
	newSource := lifecycleBundle(t, "New")
	updated, err := m.Replace(app.ID, newSource)
	if err != nil || updated.ID != app.ID || updated.Name != "New" || contents(t, updated.Destination) != contents(t, newSource) {
		t.Fatalf("replace: %+v, %v", updated, err)
	}
	absent(t, repaired.Destination, repaired.Icon)
	second, err := m.Install(source, false, "")
	if err != nil || second.ID == updated.ID {
		t.Fatalf("installing an older version reused the live desktop: %+v, %v", second, err)
	}
	if _, err := m.Replace(second.ID, newSource); err == nil {
		t.Fatal("replaced with another installation's contents")
	}
	data := filepath.Join(filepath.Dir(updated.Destination), "settings")
	putFile(t, data, "private")
	if err := m.Remove(updated.ID); err != nil {
		t.Fatal(err)
	}
	absent(t, m.desktop(updated.ID), updated.Destination, updated.Icon)
	apps, err := m.List()
	if err != nil || len(apps) != 1 || apps[0].ID != second.ID || contents(t, data) != "private" || contents(t, source) != original || contents(t, alias) != original {
		t.Fatalf("unexpected state after uninstall: %+v, %v", apps, err)
	}
}

func TestLegacyPortableAndOwnership(t *testing.T) {
	m := lifecycleManager(t)
	id := appImagePrefix + "123456789abc"
	source := lifecycleBundle(t, "Legacy")
	legacy := "[Desktop Entry]\nName=Legacy\nX-Yonux-AppImage=" + source + "\n"
	putFile(t, m.desktop(id), legacy)
	if err := m.Remove(id); err == nil {
		t.Fatal("uninstalled an unmanaged integration")
	}
	if _, err := m.Install(source, false, id+"1"); err == nil {
		t.Fatal("migration without an existing launcher succeeded")
	}
	config := filepath.Join(source+".config", "settings")
	putFile(t, config, "source")
	if err := os.Chmod(config, 0o600); err != nil {
		t.Fatal(err)
	}
	shared := t.TempDir()
	putFile(t, filepath.Join(shared, "documents"), "source")
	if err := os.Symlink(shared, source+".home"); err != nil {
		t.Fatal(err)
	}
	app, err := m.Install(source, false, id)
	if err != nil || app.ID != id || !app.Portable || contents(t, app.Destination) != contents(t, source) {
		t.Fatalf("migration: %+v, %v", app, err)
	}
	copied := filepath.Join(app.Destination+".config", "settings")
	stat, err := os.Stat(copied)
	if err != nil || stat.Mode().Perm() != 0o600 {
		t.Fatalf("copied settings are not private: %v, %v", stat, err)
	}
	putFile(t, copied, "installed")
	putFile(t, filepath.Join(app.Destination+".home", "documents"), "installed")
	if contents(t, config) != "source" || contents(t, filepath.Join(shared, "documents")) != "source" {
		t.Fatal("the installation shares data with its source")
	}
	next := lifecycleBundle(t, "Next")
	putFile(t, filepath.Join(next+".config", "settings"), "other")
	for _, replacement := range []string{next, next} {
		old := app
		app, err = m.Replace(id, replacement)
		if err != nil || app.Portable {
			t.Fatalf("replacement: %+v, %v", app, err)
		}
		for path, want := range map[string]string{".config/settings": "installed", ".home/documents": "installed"} {
			if got := contents(t, app.Destination+path); got != want {
				t.Fatalf("%s = %q after replacement", path, got)
			}
		}
		absent(t, filepath.Dir(old.Destination))
	}
	if err := m.Remove(id); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Dir(app.Destination), m.desktop(id))
	if contents(t, config) != "source" || contents(t, filepath.Join(shared, "documents")) != "source" {
		t.Fatal("uninstall changed the original portable data")
	}
}

func TestFailedPortableCopyLeavesNoInstallation(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	m := lifecycleManager(t)
	source := lifecycleBundle(t, "Demo")
	secret := filepath.Join(source+".home", "unreadable")
	putFile(t, secret, "keep")
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	preview, err := m.Inspect(source)
	if err != nil || !preview.Portable {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if _, err := m.Install(source, false, ""); err == nil {
		t.Fatal("installed without all of its data")
	}
	absent(t, filepath.Dir(preview.Destination), m.desktop(preview.ID))
}

func TestUninstallDoesNotFollowRedirectedGeneration(t *testing.T) {
	m := lifecycleManager(t)
	id := appImagePrefix + "123456789abc"
	dir := filepath.Join(m.Root, id+"-"+strings.Repeat("0", 64))
	target := t.TempDir()
	putFile(t, filepath.Join(target, "app.AppImage"), "private")
	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	putFile(t, m.desktop(id), "[Desktop Entry]\nX-Yonux-AppImage="+filepath.Join(dir, "app.AppImage")+"\n")
	if err := m.Remove(id); err == nil || contents(t, filepath.Join(target, "app.AppImage")) != "private" {
		t.Fatal("uninstalled through a symlink")
	}
}
