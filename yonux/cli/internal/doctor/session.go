package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

var sessionVariables = []string{"WAYLAND_DISPLAY", "XDG_CURRENT_DESKTOP", "HYPRLAND_INSTANCE_SIGNATURE"}

func checkSession() []Check {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return []Check{{Name: "Session", Level: Skipped, Detail: "not running inside Hyprland"}}
	}
	return []Check{checkHyprland(), checkEnvironment(), checkUnits(), checkPortal()}
}

func output(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s: no answer after 5 seconds", name)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func checkHyprland() Check {
	const name = "Hyprland configuration"
	out, err := output("hyprctl", "configerrors", "-j")
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}
	var lines, problems []string
	if err := json.Unmarshal([]byte(out), &lines); err != nil {
		return Check{Name: name, Level: Error, Detail: "hyprctl configerrors: " + err.Error()}
	}
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			problems = append(problems, line)
		}
	}
	if len(problems) > 0 {
		return Check{Name: name, Level: Error, Detail: strings.Join(problems, "; ")}
	}
	return Check{Name: name, Level: OK, Detail: "no errors"}
}

func checkEnvironment() Check {
	const name = "Session environment"
	out, err := output("systemctl", "--user", "show-environment")
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}
	services := environment(out, "\n")
	var different []string
	for _, key := range sessionVariables {
		if services[key] != os.Getenv(key) {
			different = append(different, key)
		}
	}
	if len(different) > 0 {
		return Check{name, Error, "user services have different values for " + strings.Join(different, ", "),
			"dbus-update-activation-environment --systemd " + strings.Join(sessionVariables, " ")}
	}
	return Check{Name: name, Level: OK, Detail: "shared with user services"}
}

func environment(text, separator string) map[string]string {
	values := map[string]string{}
	for entry := range strings.SplitSeq(text, separator) {
		if key, value, ok := strings.Cut(entry, "="); ok {
			values[key] = value
		}
	}
	return values
}

var units = []string{
	"pipewire.service",
	"wireplumber.service",
	"xdg-desktop-portal.service",
	"xdg-desktop-portal-hyprland.service",
	"xdg-desktop-portal-gtk.service",
	"hyprpolkitagent.service",
	"yonux-reload.service",
	"yonux-reload.path",
}

func checkUnits() Check {
	const name = "User services"
	args := append([]string{"--user", "list-units", "--failed", "--plain", "--no-legend"}, units...)
	out, err := output("systemctl", args...)
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}
	var failed []string
	for line := range strings.Lines(out) {
		if fields := strings.Fields(line); len(fields) > 0 {
			failed = append(failed, fields[0])
		}
	}
	if len(failed) > 0 {
		return Check{name, Error, "failed: " + strings.Join(failed, ", "), "journalctl --user -b -u " + strings.Join(failed, " -u ")}
	}
	return Check{Name: name, Level: OK, Detail: "none failed"}
}

func checkPortal() Check {
	const name = "Screen sharing portal"
	const restart = "systemctl --user restart xdg-desktop-portal-hyprland xdg-desktop-portal (stops active screen sharing)"
	_, err := output("busctl", "--user", "get-property", "org.freedesktop.portal.Desktop",
		"/org/freedesktop/portal/desktop", "org.freedesktop.portal.ScreenCast", "version")
	if err != nil {
		return Check{name, Error, err.Error(), restart}
	}

	pid, err := output("systemctl", "--user", "show", "-p", "MainPID", "--value", "xdg-desktop-portal-hyprland.service")
	if err != nil {
		return Check{Name: name, Level: Error, Detail: err.Error()}
	}

	if pid = strings.TrimSpace(pid); pid != "0" && pid != "" {
		env, err := os.ReadFile("/proc/" + pid + "/environ")
		if err != nil {
			return Check{Name: name, Level: Warning, Detail: err.Error()}
		}
		if environment(string(env), "\x00")["HYPRLAND_INSTANCE_SIGNATURE"] != os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") {
			return Check{name, Error, "the portal belongs to an earlier Hyprland session", restart}
		}
	}

	return Check{Name: name, Level: OK, Detail: "available (an actual capture was not tested)"}
}
