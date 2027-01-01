package reload

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"joaocunha50/yonux-cli/internal/generate"
	"joaocunha50/yonux-cli/internal/materialize"
)

func Run(l materialize.Layout) error {
	if err := materialize.ValidateBase(l.Base); err != nil {
		return err
	}

	return withSessionReload(false, func() error {
		if err := materialize.Materialize(l); err != nil {
			return err
		}
		if err := generate.Run(l); err != nil {
			return err
		}
		return linkNautilusExtension(l)
	})
}

// HyprSettings applies the saved settings without replacing any desktop files.
func HyprSettings(l materialize.Layout) error {
	return withSessionReload(true, func() error { return generate.HyprSettings(l) })
}

func withSessionReload(explicit bool, apply func() error) (err error) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		output, err := exec.Command("hyprctl", "getoption", "misc:disable_autoreload", "-j").CombinedOutput()
		if err != nil {
			return fmt.Errorf("read Hyprland autoreload: %w: %s", err, output)
		}

		var option struct {
			Disabled *bool `json:"bool"`
		}
		if err := json.Unmarshal(output, &option); err != nil {
			return fmt.Errorf("read Hyprland autoreload: %w", err)
		}

		if option.Disabled == nil {
			return fmt.Errorf("Hyprland did not return misc:disable_autoreload")
		}

		pause := !*option.Disabled
		if pause {
			if e := autoreload(true); e != nil {
				return e
			}
		}
		defer func() {
			if pause {
				err = errors.Join(err, autoreload(false))
			}
			// A paused watcher cannot replay events from the write.
			if err == nil && (pause || explicit) {
				out, e := exec.Command("hyprctl", "reload").CombinedOutput()
				if e != nil {
					err = fmt.Errorf("reload applied Hyprland configuration: %w: %s", e, out)
				}
			}
		}()
	}

	return apply()
}

func Uninstall(l materialize.Layout) ([]string, error) {
	src, dst, err := nautilusPaths(l)
	if err != nil {
		return nil, err
	}

	preserved, err := materialize.Uninstall(l)
	if err != nil {
		return preserved, err
	}

	if target, err := os.Readlink(dst); err == nil && target == src {
		return preserved, os.Remove(dst)
	}
	return preserved, nil
}

func autoreload(disabled bool) error {
	out, err := exec.Command("hyprctl", "eval", fmt.Sprintf("hl.config({misc = {disable_autoreload = %t}})", disabled)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("set Hyprland autoreload: %w: %s", err, out)
	}
	return nil
}
