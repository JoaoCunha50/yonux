package generate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"joaocunha50/yonux-cli/internal/materialize"
)

func Run(l materialize.Layout) error {
	dir := filepath.Join(l.Config, "yonux")
	hypr, bindings, err := render(l)
	if err != nil {
		return err
	}
	for _, output := range []struct{ name, text string }{
		{"hyprland.lua", hypr}, {"keybindings.lua", bindings},
	} {
		if err := writeOutput(filepath.Join(dir, output.name), output.text); err != nil {
			return fmt.Errorf("write %s: %w", output.name, err)
		}
	}
	return nil
}

// Check reports whether the settings stores can be rendered, writing nothing.
func Check(l materialize.Layout) error {
	_, _, err := render(l)
	return err
}

// HyprSettings regenerates only the Hyprland settings, without touching shortcuts.
func HyprSettings(l materialize.Layout) error {
	hypr, err := renderHyprSettings(l)
	if err != nil {
		return err
	}
	path := filepath.Join(l.Config, "yonux", "hyprland.lua")
	if err := writeOutput(path, hypr); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func render(l materialize.Layout) (hypr, bindings string, err error) {
	hypr, err = renderHyprSettings(l)
	if err != nil {
		return "", "", err
	}
	bindings, err = renderKeybindings(filepath.Join(l.Config, "yonux", "keybindings.json"))
	return hypr, bindings, err
}

func renderHyprSettings(l materialize.Layout) (string, error) {
	schema := filepath.Join(l.Base, "shell", "quickshell", "config", "HyprSettings.qml")
	return renderHypr(schema, filepath.Join(l.Config, "yonux", "hypr.json"))
}

func readStore(path string) (map[string]json.RawMessage, error) {
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("decode %s: invalid JSON", path)
	}
	// JsonConfig applies defaults to null and to documents whose indexed
	// properties do not contain setting keys (arrays and JSON primitives).
	body = bytes.TrimSpace(body)
	if body[0] != '{' {
		return map[string]json.RawMessage{}, nil
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return document, nil
}

// Rename replaces a stale symlink rather than writing through it into a checkout.
func writeOutput(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".yonux-generate-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(0o644); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
