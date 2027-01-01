package materialize

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func Uninstall(l Layout) ([]string, error) {
	configRoot, err := canonicalRoot(l.Config)
	if err != nil {
		return nil, err
	}

	stateRoot, err := canonicalRoot(l.State)
	if err != nil {
		return nil, err
	}

	l.Config = configRoot
	l.State = stateRoot
	manifest, err := l.readManifest()
	if err != nil {
		return nil, err
	}

	if len(manifest.Files) == 0 && len(manifest.Backups) == 0 {
		return nil, removeIfPresent(l.manifestPath())
	}

	latest := make(map[string]backupRecord, len(manifest.Backups))
	var paths []string
	for _, record := range manifest.Backups {
		if _, ok := latest[record.Path]; !ok {
			paths = append(paths, record.Path)
		}
		latest[record.Path] = record
	}
	slices.SortFunc(paths, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	for _, key := range paths {
		src := filepath.Join(l.State, filepath.FromSlash(latest[key].Backup))
		if err := existingParents(l.State, latest[key].Backup); err != nil {
			return nil, fmt.Errorf("backup for %s: %w", key, err)
		}
		if _, err := os.Lstat(src); err != nil {
			return nil, fmt.Errorf("backup for %s: %w", key, err)
		}
	}

	var managedFiles []string
	for _, key := range manifest.Files {
		if err := existingParents(l.Config, key); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		dst := filepath.Join(l.Config, filepath.FromSlash(key))
		info, err := os.Lstat(dst)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("managed file %s became a directory; move it before retrying", dst)
		}
		managedFiles = append(managedFiles, dst)
	}

	for _, dst := range managedFiles {
		if err := removeIfPresent(dst); err != nil {
			return nil, err
		}
	}

	if len(manifest.Files) != 0 {
		if err := removeGenerated(l.Config); err != nil {
			return nil, err
		}
		manifest.Files = []string{}
		if err := l.writeManifest(manifest); err != nil {
			return nil, err
		}
	}
	var preserved []string
	for _, key := range paths {
		record := latest[key]
		kept, err := restore(l, record)
		if kept != "" {
			preserved = append(preserved, kept)
		}
		if err != nil {
			return preserved, fmt.Errorf("restore %s: %w", key, err)
		}
		manifest.Backups = slices.DeleteFunc(manifest.Backups, func(b backupRecord) bool { return b.Path == key })
		if err := l.writeManifest(manifest); err != nil {
			return preserved, err
		}
	}
	return preserved, removeIfPresent(l.manifestPath())
}

func existingParents(root, key string) error {
	dir := root
	parent := filepath.Dir(filepath.FromSlash(key))
	if parent == "." {
		return nil
	}
	for part := range strings.SplitSeq(parent, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing to traverse non-directory or symlink %s", dir)
		}
	}
	return nil
}

func restore(l Layout, record backupRecord) (string, error) {
	dst := filepath.Join(l.Config, filepath.FromSlash(record.Path))
	src := filepath.Join(l.State, filepath.FromSlash(record.Backup))
	if err := plainDirs(filepath.Dir(dst)); err != nil {
		return "", err
	}

	current, err := os.Lstat(dst)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}

	original, err := os.Lstat(src)
	if err != nil {
		return "", err
	}

	if current != nil {
		if original.IsDir() && current.IsDir() {
			return "", nil
		}

		if !current.IsDir() {
			if sameBackup(src, dst, original, current) {
				return "", nil
			}
			return "", fmt.Errorf("%s is occupied; move it before retrying (backup: %s)", dst, src)
		}
	}

	tmp, err := os.MkdirTemp(filepath.Dir(dst), ".yonux-restore-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	staged := filepath.Join(tmp, "original")
	defer os.RemoveAll(staged)
	if err := snapshot(src, staged, false); err != nil {
		return "", err
	}

	kept := ""
	if current != nil {
		kept = filepath.Join(tmp, "preserved")
		if err := os.Rename(dst, kept); err != nil {
			return "", err
		}
	}

	if err := os.Rename(staged, dst); err != nil {
		if kept != "" {
			if rollback := os.Rename(kept, dst); rollback != nil {
				return kept, errors.Join(err, rollback)
			}
		}
		return "", err
	}
	if kept != "" && os.Remove(kept) == nil {
		kept = ""
	}
	return kept, nil
}

func sameBackup(src, dst string, original, current os.FileInfo) bool {
	if original.Mode() != current.Mode() {
		return false
	}
	if original.Mode()&os.ModeSymlink != 0 {
		a, errA := os.Readlink(src)
		b, errB := os.Readlink(dst)
		return errA == nil && errB == nil && a == b
	}
	if original.Mode().IsRegular() && original.Size() == current.Size() {
		a, errA := os.ReadFile(src)
		b, errB := os.ReadFile(dst)
		return errA == nil && errB == nil && bytes.Equal(a, b)
	}
	return false
}

func removeGenerated(config string) error {
	for _, file := range []struct{ path, header string }{
		{"yonux/hyprland.lua", "-- Generated by the yonux settings window from hypr.json. Edit hypr.json, not this file."},
		{"yonux/keybindings.lua", "-- Generated from keybindings.json by yonux. Data only."},
	} {
		if err := existingParents(config, file.path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		p := filepath.Join(config, file.path)
		if !regular(p) {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		line, err := bufio.NewReaderSize(f, 256).ReadSlice('\n')
		f.Close()
		if err == nil && strings.TrimSuffix(string(line), "\n") == file.header {
			if err := removeIfPresent(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
