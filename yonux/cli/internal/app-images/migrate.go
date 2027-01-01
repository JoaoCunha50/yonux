package appimages

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func legacyID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return fmt.Sprintf("%s%x", appImagePrefix, sum[:6])
}

type integrations struct {
	legacy map[string]string
	cachy  map[string]string
}

func (m Manager) integrations() (integrations, error) {
	found := integrations{legacy: map[string]string{}, cachy: map[string]string{}}
	entries, err := os.ReadDir(m.Applications)
	if os.IsNotExist(err) {
		return found, nil
	}
	if err != nil {
		return found, err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".desktop")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		desktop, err := os.ReadFile(filepath.Join(m.Applications, entry.Name()))
		if err != nil {
			if strings.HasPrefix(id, appImagePrefix) {
				return found, err
			}
			continue
		}
		if path := desktopEntryValue(desktop, "X-Yonux-AppImage"); filepath.IsAbs(path) && id == legacyID(path) {
			found.legacy[path] = id
		} else if path := desktopEntryValue(desktop, "X-CachyOS-PI-AppImage"); filepath.IsAbs(path) && desktopEntryValue(desktop, "Hidden") != "true" && desktopEntryValue(desktop, "NoDisplay") != "true" {
			found.cachy[filepath.Clean(path)] = entry.Name()
		}
	}
	return found, nil
}

func (m Manager) checkSource(path string) error {
	found, err := m.integrations()
	if err != nil {
		return err
	}
	if entry := found.cachy[path]; entry != "" {
		return fmt.Errorf("already integrated by CachyOS (%s); use the existing launcher entry", entry)
	}
	if found.legacy[path] != "" {
		return errors.New("existing Yonux launcher entry; run yonux app-images migrate first")
	}
	return nil
}

func (m Manager) Migrate() error {
	found, err := m.integrations()
	if err != nil {
		return err
	}
	var errs []error
	for path, id := range found.legacy {
		if err := m.migrateOne(path, id, found.cachy[path] != ""); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}

func (m Manager) migrateOne(path, id string, duplicate bool) error {
	if duplicate {
		if err := os.Remove(filepath.Join(m.Applications, id+".desktop")); err != nil {
			return err
		}
	} else if _, err := m.Install(path, false, id); err != nil {
		return err
	}
	for _, ext := range []string{".png", ".svg"} {
		if err := os.Remove(filepath.Join(m.Root, strings.TrimPrefix(id, appImagePrefix)+ext)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
