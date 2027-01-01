package materialize

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
)

type Override struct {
	Path         string `json:"path"`
	ReplacesBase bool   `json:"replaces_base"`
}

// Report compares the live configuration with what Materialize would write.
// Paths are relative to $XDG_CONFIG_HOME, except for overrides, which are
// relative to user_preferences.
type Report struct {
	Managed   int
	Missing   []string
	Outdated  []string
	Overrides []Override
}

func Installed(l Layout) (bool, error) {
	_, err := os.Stat(l.manifestPath())
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func Inspect(l Layout) (Report, error) {
	r := Report{Missing: []string{}, Outdated: []string{}, Overrides: []Override{}}
	m, err := l.readManifest()
	if err != nil {
		return r, err
	}
	r.Managed = len(m.Files)
	expected := map[string]bool{}
	for _, t := range trees {
		src := filepath.Join(l.Base, t.Src)
		prefs := filepath.Join(l.Preferences(), t.Name)
		rels, err := walkAll(src, prefs)
		if err != nil {
			return r, err
		}
		for _, rel := range rels {
			if !allowedFile(t, filepath.ToSlash(rel)) {
				continue
			}
			key := filepath.ToSlash(filepath.Join(t.Dst, rel))
			expected[key] = true
			from, override := origin(src, prefs, rel)
			if override {
				r.Overrides = append(r.Overrides, Override{
					Path:         filepath.ToSlash(filepath.Join(t.Name, rel)),
					ReplacesBase: regular(filepath.Join(src, rel)),
				})
			}
			want, err := os.ReadFile(from)
			if err != nil {
				return r, err
			}
			got, err := os.ReadFile(filepath.Join(l.Config, filepath.FromSlash(key)))
			switch {
			case os.IsNotExist(err):
				r.Missing = append(r.Missing, key)
			case err != nil:
				return r, err
			case !bytes.Equal(got, want):
				r.Outdated = append(r.Outdated, key)
			}
		}
	}
	for _, key := range m.Files {
		if !expected[key] && exists(filepath.Join(l.Config, filepath.FromSlash(key))) {
			r.Outdated = append(r.Outdated, key)
		}
	}
	slices.Sort(r.Outdated)
	return r, nil
}
