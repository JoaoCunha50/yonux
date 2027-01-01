package reload

import (
	"bytes"
	"os"
	"path/filepath"

	"joaocunha50/yonux-cli/internal/materialize"
	"joaocunha50/yonux-cli/internal/source"
)

func stampPath(l materialize.Layout) string { return filepath.Join(l.State, "package-version") }

// Package applies the installed package and records its version, so that
// PackageUpgrade can tell when a newer one arrives.
func Package(l materialize.Layout) error {
	version, err := os.ReadFile(filepath.Join(l.Base, "version"))
	if err != nil {
		return err
	}

	if err := Run(l); err != nil {
		return err
	}
	return os.WriteFile(stampPath(l), version, 0o644)
}

// PackageUpgrade does nothing for a development checkout, a user who never ran
// `yonux install`, or a version that is already applied.
func PackageUpgrade(l materialize.Layout) error {
	activeSource, err := source.Load(l.State)
	if err != nil {
		return err
	}

	if activeSource.Checkout != "" {
		return nil
	}

	installed, err := materialize.Installed(l)
	if err != nil {
		return err
	}

	if !installed {
		return nil
	}

	version, err := os.ReadFile(filepath.Join(l.Base, "version"))
	if err != nil {
		return err
	}

	applied, err := os.ReadFile(stampPath(l))
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	if bytes.Equal(applied, version) {
		return nil
	}
	return Package(l)
}
