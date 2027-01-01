package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"joaocunha50/yonux-cli/internal/generate"
	"joaocunha50/yonux-cli/internal/materialize"
)

type Level string

const (
	OK      Level = "ok"
	Warning Level = "warning"
	Error   Level = "error"
	Skipped Level = "skipped"
)

type Check struct {
	Name   string `json:"name"`
	Level  Level  `json:"level"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type Report struct {
	Checks []Check `json:"checks"`
}

func Run(bin string) (Report, error) {
	user, err := materialize.UserLayout()
	if err != nil {
		return Report{}, err
	}
	var checks []Check
	l, sourceCheck := checkSource()
	checks = append(checks, sourceCheck)
	if sourceCheck.Level == OK {
		checks = append(checks, checkConfiguration(l))
	}
	checks = append(checks, checkPreferences(user, l), checkPrograms(), checkIPC(bin))
	return Report{Checks: append(checks, checkSession()...)}, nil
}

func (r Report) Err() error {
	failed := 0
	for _, c := range r.Checks {
		if c.Level == Error {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("doctor: failed checks: %d", failed)
	}
	return nil
}

func (r Report) Write(w io.Writer) error {
	symbols := map[Level]string{OK: "✓", Warning: "!", Error: "✗", Skipped: "-"}
	var b strings.Builder
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "%s %s: %s\n", symbols[c.Level], c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(&b, "    fix: %s\n", c.Fix)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func checkSource() (materialize.Layout, Check) {
	const name = "Source"
	l, err := materialize.DefaultLayout()
	if err != nil {
		return l, Check{name, Error, err.Error(), "yonux use-package, or yonux dev-apply --from <clone>"}
	}
	if err := materialize.ValidateBase(l.Base); err != nil {
		return l, Check{name, Error, err.Error(), "reinstall the package, or run yonux dev-apply --from <clone>"}
	}
	return l, Check{Name: name, Level: OK, Detail: l.Base}
}

func checkConfiguration(l materialize.Layout) Check {
	const name = "Configuration"
	installed, err := materialize.Installed(l)
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}
	if !installed {
		return Check{name, Error, "not installed", "yonux install"}
	}
	r, err := materialize.Inspect(l)
	switch {
	case err != nil:
		return Check{Name: name, Level: Error, Detail: err.Error()}
	case len(r.Missing) > 0:
		return Check{name, Error, "missing files: " + summary(r.Missing), "yonux reload"}
	case len(r.Outdated) > 0:
		return Check{name, Warning, "files differ from the source: " + summary(r.Outdated), "yonux reload (discards direct edits; keep them in " + l.Preferences() + ")"}
	}
	return Check{Name: name, Level: OK, Detail: fmt.Sprintf("%d managed files, up to date", r.Managed)}
}

func checkPreferences(user, l materialize.Layout) Check {
	const name = "Preferences"
	dir := filepath.Join(user.Config, "yonux")
	stores, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}
	var invalid []string
	for _, store := range stores {
		body, err := os.ReadFile(store)
		if err == nil {
			var value any
			err = json.Unmarshal(body, &value)
		}
		if err != nil {
			invalid = append(invalid, fmt.Sprintf("%s: %v", store, err))
		}
	}
	if len(invalid) > 0 {
		return Check{name, Error, strings.Join(invalid, "; "), "correct the file, or delete it to restore its defaults"}
	}
	if l.Base != "" {
		if err := generate.Check(l); err != nil {
			return Check{Name: name, Level: Error, Detail: err.Error()}
		}
	}
	return Check{Name: name, Level: OK, Detail: fmt.Sprintf("%d valid files", len(stores))}
}

var programs = []struct{ command, pkg string }{
	{"hyprctl", "hyprland"},
	{"qs", "quickshell"},
	{"matugen", "matugen"},
	{"nmcli", "networkmanager"},
	{"wpctl", "wireplumber"},
	{"sensors", "lm_sensors"},
	{"wl-copy", "wl-clipboard"},
	{"cliphist", "cliphist"},
	{"grim", "grim"},
	{"slurp", "slurp"},
	{"notify-send", "libnotify"},
	{"playerctl", "playerctl"},
	{"brightnessctl", "brightnessctl"},
	{"hyprpicker", "hyprpicker"},
	{"hyprsunset", "hyprsunset"},
	{"hyprlock", "hyprlock"},
	{"hypridle", "hypridle"},
	{"unsquashfs", "squashfs-tools"},
	{"nautilus", "nautilus"},
	{"gsettings", "glib2"},
	{"xdg-terminal-exec", "xdg-terminal-exec"},
}

func checkPrograms() Check {
	const name = "Programs"
	var missing, packages []string
	for _, p := range programs {
		if _, err := exec.LookPath(p.command); err != nil {
			missing = append(missing, p.command)
			packages = append(packages, p.pkg)
		}
	}
	if len(missing) > 0 {
		return Check{name, Error, "not found: " + strings.Join(missing, ", "), "sudo pacman -S --needed " + strings.Join(packages, " ")}
	}
	return Check{Name: name, Level: OK, Detail: fmt.Sprintf("%d found", len(programs))}
}

func checkIPC(bin string) Check {
	const name = "yonux-ipc"
	for _, candidate := range []string{filepath.Join(bin, "yonux-ipc"), "yonux-ipc"} {
		path, err := exec.LookPath(candidate)
		if err == nil {
			return Check{Name: name, Level: OK, Detail: path}
		}
		if !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
			return Check{Name: name, Level: Error, Detail: err.Error()}
		}
	}
	return Check{name, Error, "not found", "reinstall the package, or run yonux dev-apply --from <clone>"}
}

func summary(paths []string) string {
	const shown = 5
	if len(paths) <= shown {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(slices.Clone(paths[:shown]), ", "), len(paths)-shown)
}
