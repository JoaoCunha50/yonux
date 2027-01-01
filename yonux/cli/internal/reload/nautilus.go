package reload

import (
	"fmt"
	"os"
	"path/filepath"

	"joaocunha50/yonux-cli/internal/materialize"
)

func nautilusPaths(l materialize.Layout) (string, string, error) {
	const name = "yonux_appimage.py"
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(l.Config, "yonux", "nautilus", name),
		filepath.Join(data, "nautilus-python", "extensions", name), nil
}

func linkNautilusExtension(l materialize.Layout) error {
	src, dst, err := nautilusPaths(l)
	if err != nil {
		return err
	}

	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	if target, err := os.Readlink(dst); err == nil && target == src {
		return nil
	}

	if err := os.Symlink(src, dst); err != nil {
		return fmt.Errorf("register Nautilus extension: %w", err)
	}
	return nil
}
