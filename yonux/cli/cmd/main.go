package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	appimages "joaocunha50/yonux-cli/internal/app-images"
	devapply "joaocunha50/yonux-cli/internal/dev-apply"
	"joaocunha50/yonux-cli/internal/doctor"
	"joaocunha50/yonux-cli/internal/materialize"
	"joaocunha50/yonux-cli/internal/reload"
	"joaocunha50/yonux-cli/internal/status"
	usepackage "joaocunha50/yonux-cli/internal/use-package"
)

const packageBase = "/usr/share/yonux"

const usage = `usage: yonux <command>

commands:
  app-images <operation>         - inspect, install, list, replace, uninstall or migrate AppImages
  install                        - prepare user configuration from the selected base
  uninstall                      - remove managed configuration and restore original backups
  reload                         - refresh configuration from the active source
  status [--json]                - show the active source, versions, binaries and overrides
  doctor [--json]                - diagnose configuration, dependencies and the session
  materialize                    - lay the shipped config into ~/.config
  dev-apply --from <clone root>  - build and install a clone for normal use, and record it as the source
  use-package                    - apply the installed package and stop using a dev checkout`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error

	switch os.Args[1] {
	case "app-images":
		err = runAppImages(os.Args[2:])
	case "materialize":
		err = withLock(false, runMaterialize)
	case "uninstall":
		if len(os.Args) != 2 {
			err = errUsage
			break
		}
		err = withLock(true, runUninstall)
	case "status":
		err = runStatus(os.Args[2:])
	case "doctor":
		err = runDoctor(os.Args[2:])
	case "install", "reload":
		if len(os.Args) != 2 {
			err = errUsage
			break
		}
		err = withLock(false, runReload)
	case "hypr-settings":
		if len(os.Args) != 3 || os.Args[2] != "apply" {
			err = errUsage
			break
		}
		err = withLock(false, runHyprSettingsApply)
	case "reload-package":
		if len(os.Args) != 2 {
			err = errUsage
			break
		}
		err = withLock(true, runReloadPackage)
	case "dev-apply":
		err = withLock(false, func() error { return runDevApply(os.Args[2:]) })
	case "use-package":
		if len(os.Args) != 2 {
			err = errUsage
			break
		}
		err = runUsePackage()
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}

	if errors.Is(err, errUsage) {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "yonux:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func withLock(automatic bool, run func() error) error {
	l, err := materialize.UserLayout()
	if err != nil {
		return err
	}
	dir, err := lockDir(l.State, !automatic)
	if automatic && os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	return run()
}

func lockDir(path string, create bool) (*os.File, error) {
	if create {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return nil, err
		}
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

const appImagesUsage = `usage: yonux app-images <operation>
  inspect FILE                preview the destination and icon
  install [--reinstall] FILE  install a copy, leaving the source untouched
  list                        show managed applications and their IDs
  replace ID FILE             replace a bundle while keeping its desktop ID
  uninstall ID                remove a managed application and its portable data
  migrate                     convert legacy Yonux launcher entries`

func runAppImages(args []string) error {
	if len(args) == 0 || args[0] == "--help" {
		fmt.Println(appImagesUsage)
		return nil
	}
	m, err := appimages.DefaultManager()
	if err != nil {
		return err
	}
	dir, err := lockDir(m.Root, true)
	if err != nil {
		return err
	}
	defer dir.Close()

	var result appimages.Info
	switch {
	case args[0] == "list" && len(args) == 1:
		items, err := m.List()
		if err != nil {
			return err
		}
		for _, item := range items {
			fmt.Printf("%s\t%s\t%s\n", item.ID, item.Name, item.Destination)
		}
		return nil
	case args[0] == "migrate" && len(args) == 1:
		return m.Migrate()
	case args[0] == "uninstall" && len(args) == 2:
		return m.Remove(args[1])
	case args[0] == "replace" && len(args) == 3:
		result, err = m.Replace(args[1], args[2])
	case args[0] == "inspect" && len(args) == 2:
		result, err = m.Inspect(args[1])
	case args[0] == "install" && len(args) == 2:
		result, err = m.Install(args[1], false, "")
	case args[0] == "install" && len(args) == 3 && args[1] == "--reinstall":
		result, err = m.Install(args[2], true, "")
	default:
		return errors.New(appImagesUsage)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func jsonOutput(args []string) (bool, error) {
	if len(args) == 1 && args[0] == "--json" {
		return true, nil
	}
	if len(args) != 0 {
		return false, errUsage
	}
	return false, nil
}

func runStatus(args []string) error {
	asJSON, err := jsonOutput(args)
	if err != nil {
		return err
	}
	s, err := status.Collect(packageBase)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(s)
	}
	return s.Write(os.Stdout)
}

func runDoctor(args []string) error {
	asJSON, err := jsonOutput(args)
	if err != nil {
		return err
	}
	bin, err := userBin()
	if err != nil {
		return err
	}
	report, err := doctor.Run(bin)
	if err != nil {
		return err
	}
	if asJSON {
		err = json.NewEncoder(os.Stdout).Encode(report)
	} else {
		err = report.Write(os.Stdout)
	}
	if err != nil {
		return err
	}
	return report.Err()
}

func runReload() error {
	l, err := materialize.DefaultLayout()
	if err != nil {
		return err
	}

	if l.Base == packageBase {
		return reload.Package(l)
	}

	return reload.Run(l)
}

func runHyprSettingsApply() error {
	l, err := materialize.DefaultLayout()
	if err != nil {
		return err
	}
	return reload.HyprSettings(l)
}

func runReloadPackage() error {
	l, err := materialize.UserLayout()
	if err != nil {
		return err
	}

	l.Base = packageBase
	return reload.PackageUpgrade(l)
}

func userBin() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin"), nil
}

func runUninstall() error {
	l, err := materialize.UserLayout()
	if err != nil {
		return err
	}

	preserved, err := reload.Uninstall(l)
	for _, path := range preserved {
		fmt.Fprintln(os.Stdout, "Preserved configuration at", path)
	}
	return err
}

func runMaterialize() error {
	l, err := materialize.DefaultLayout()
	if err != nil {
		return err
	}

	return materialize.Materialize(l)
}

func runDevApply(args []string) error {
	fs := flag.NewFlagSet("dev-apply", flag.ContinueOnError)
	from := fs.String("from", "", "root of the yonux clone")
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil || *from == "" || fs.NArg() > 0 {
		return errUsage
	}

	l, err := materialize.UserLayout()
	if err != nil {
		return err
	}
	bin, err := userBin()
	if err != nil {
		return err
	}
	t := devapply.Target{Layout: l, Bin: bin}
	if err := devapply.Run(*from, t, devapply.GoBuild); err != nil {
		return err
	}
	abs, _ := filepath.Abs(*from)
	fmt.Println("applied", abs)
	return nil
}

func runUsePackage() error {
	l, err := materialize.UserLayout()
	if err != nil {
		return err
	}
	bin, err := userBin()
	if err != nil {
		return err
	}
	target := usepackage.Target{
		PackageCLI:  "/usr/bin/yonux",
		PackageBase: packageBase,
		State:       l.State,
		Bin:         bin,
	}
	if err := usepackage.Run(target); err != nil {
		return err
	}
	fmt.Println("using installed package")
	return nil
}
