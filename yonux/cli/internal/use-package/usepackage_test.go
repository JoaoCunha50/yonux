package usepackage

import (
	"os"
	"path/filepath"
	"testing"

	"joaocunha50/yonux-cli/internal/source"
)

func writeFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func writePackageBase(t *testing.T, root string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "hypr", "hyprland.lua"), "package hyprland", 0o644)
	writeFile(t, filepath.Join(root, "shell", "quickshell", "shell.qml"), "package shell", 0o644)
}

func TestRunKeepsDevSelectionWhenPackageApplyFails(t *testing.T) {
	root := t.TempDir()
	packageCLI := filepath.Join(root, "usr", "bin", "yonux")
	packageBase := filepath.Join(root, "usr", "share", "yonux")
	state := filepath.Join(root, "state", "yonux")
	bin := filepath.Join(root, "home", "bin")
	log := filepath.Join(root, "package-apply.log")

	writeFile(t, packageCLI, "#!/bin/sh\nprintf '%s|%s\\n' \"$YONUX_BASE\" \"$1\" > \""+log+"\"\nexit 23\n", 0o755)
	writePackageBase(t, packageBase)
	if err := source.Save(state, source.Source{Checkout: "/home/me/yonux"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "yonux"), "dev cli", 0o755)
	writeFile(t, filepath.Join(bin, "yonux-ipc"), "dev ipc", 0o755)

	err := Run(Target{PackageCLI: packageCLI, PackageBase: packageBase, State: state, Bin: bin})
	if err == nil {
		t.Fatal("Run succeeded; want package apply failure")
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != packageBase+"|install\n" {
		t.Fatalf("package apply log = %q, %v", got, err)
	}
	gotSource, err := source.Load(state)
	if err != nil || gotSource.Checkout != "/home/me/yonux" {
		t.Fatalf("source = %+v, %v; want previous checkout", gotSource, err)
	}
	for _, name := range []string{"yonux", "yonux-ipc"} {
		if _, err := os.Stat(filepath.Join(bin, name)); err != nil {
			t.Fatalf("dev binary %s changed after failure: %v", name, err)
		}
	}
}

func TestRunSwitchesToInstalledPackageAfterSuccessfulApply(t *testing.T) {
	root := t.TempDir()
	packageCLI := filepath.Join(root, "usr", "bin", "yonux")
	packageBase := filepath.Join(root, "usr", "share", "yonux")
	state := filepath.Join(root, "state", "yonux")
	bin := filepath.Join(root, "home", "bin")
	log := filepath.Join(root, "package-apply.log")

	writeFile(t, packageCLI, "#!/bin/sh\nprintf '%s|%s\\n' \"$YONUX_BASE\" \"$1\" > \""+log+"\"\n", 0o755)
	writePackageBase(t, packageBase)
	if err := source.Save(state, source.Source{Checkout: "/home/me/yonux"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "yonux"), "dev cli", 0o755)
	writeFile(t, filepath.Join(bin, "yonux-ipc"), "dev ipc", 0o755)

	if err := Run(Target{PackageCLI: packageCLI, PackageBase: packageBase, State: state, Bin: bin}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != packageBase+"|install\n" {
		t.Fatalf("package apply log = %q, %v", got, err)
	}
	gotSource, err := source.Load(state)
	if err != nil || gotSource != (source.Source{}) {
		t.Fatalf("source = %+v, %v; want package selection", gotSource, err)
	}
	for _, name := range []string{"yonux", "yonux-ipc"} {
		if _, err := os.Stat(filepath.Join(bin, name)); !os.IsNotExist(err) {
			t.Fatalf("dev binary %s remains after switch: %v", name, err)
		}
	}
}

func TestRunRejectsMissingPackageWithoutChangingDevSelection(t *testing.T) {
	root := t.TempDir()
	packageCLI := filepath.Join(root, "usr", "bin", "yonux")
	packageBase := filepath.Join(root, "missing-package")
	state := filepath.Join(root, "state", "yonux")
	bin := filepath.Join(root, "home", "bin")
	log := filepath.Join(root, "package-apply.log")

	writeFile(t, packageCLI, "#!/bin/sh\necho called > \""+log+"\"\n", 0o755)
	if err := source.Save(state, source.Source{Checkout: "/home/me/yonux"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "yonux"), "dev cli", 0o755)
	writeFile(t, filepath.Join(bin, "yonux-ipc"), "dev ipc", 0o755)

	err := Run(Target{PackageCLI: packageCLI, PackageBase: packageBase, State: state, Bin: bin})
	if err == nil {
		t.Fatal("Run succeeded without an installed package")
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("package CLI ran before package validation: %v", err)
	}
	gotSource, loadErr := source.Load(state)
	if loadErr != nil || gotSource.Checkout != "/home/me/yonux" {
		t.Fatalf("source = %+v, %v; want previous checkout", gotSource, loadErr)
	}
	for _, name := range []string{"yonux", "yonux-ipc"} {
		if _, err := os.Stat(filepath.Join(bin, name)); err != nil {
			t.Fatalf("dev binary %s changed without a package: %v", name, err)
		}
	}
}

func TestRunKeepsDevSourceWhenLocalBinaryCleanupFails(t *testing.T) {
	root := t.TempDir()
	packageCLI := filepath.Join(root, "usr", "bin", "yonux")
	packageBase := filepath.Join(root, "usr", "share", "yonux")
	state := filepath.Join(root, "state", "yonux")
	bin := filepath.Join(root, "home", "bin")

	writeFile(t, packageCLI, "#!/bin/sh\nexit 0\n", 0o755)
	writePackageBase(t, packageBase)
	if err := source.Save(state, source.Source{Checkout: "/home/me/yonux"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "yonux"), "dev cli", 0o755)
	writeFile(t, filepath.Join(bin, "yonux-ipc", "in-use"), "cannot remove directory", 0o644)

	err := Run(Target{PackageCLI: packageCLI, PackageBase: packageBase, State: state, Bin: bin})
	if err == nil {
		t.Fatal("Run succeeded despite incomplete local binary cleanup")
	}
	gotSource, loadErr := source.Load(state)
	if loadErr != nil || gotSource.Checkout != "/home/me/yonux" {
		t.Fatalf("source = %+v, %v; want previous checkout", gotSource, loadErr)
	}
	if _, err := os.Stat(filepath.Join(bin, "yonux")); err != nil {
		t.Fatalf("dev CLI changed after earlier cleanup failure: %v", err)
	}
}
