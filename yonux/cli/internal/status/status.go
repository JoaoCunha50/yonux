package status

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"joaocunha50/yonux-cli/internal/materialize"
	"joaocunha50/yonux-cli/internal/source"
)

type Status struct {
	Source       string                 `json:"source"`
	Base         string                 `json:"base"`
	BaseFound    bool                   `json:"base_found"`
	Commit       string                 `json:"commit"`
	LocalChanges bool                   `json:"local_changes"`
	Package      string                 `json:"package"`
	CLI          string                 `json:"cli"`
	IPC          string                 `json:"ipc"`
	Installed    bool                   `json:"installed"`
	Managed      int                    `json:"managed"`
	Missing      []string               `json:"missing"`
	Outdated     []string               `json:"outdated"`
	Overrides    []materialize.Override `json:"overrides"`
}

func Collect(packageBase string) (Status, error) {
	l, err := materialize.UserLayout()
	if err != nil {
		return Status{}, err
	}
	src, err := source.Load(l.State)
	if err != nil {
		return Status{}, err
	}
	s := Status{
		Source:    "package",
		Base:      packageBase,
		Package:   packageVersion(packageBase),
		Missing:   []string{},
		Outdated:  []string{},
		Overrides: []materialize.Override{},
	}
	if override := os.Getenv("YONUX_BASE"); override != "" {
		s.Source, s.Base = "override", override
	} else if src.Checkout != "" {
		s.Source, s.Base = "development", filepath.Join(src.Checkout, "yonux")
		s.Commit, s.LocalChanges = revision(src.Checkout)
	}
	if s.CLI, err = os.Executable(); err != nil {
		return Status{}, err
	}
	s.IPC, _ = exec.LookPath("yonux-ipc")
	if s.Installed, err = materialize.Installed(l); err != nil {
		return Status{}, err
	}
	if info, err := os.Stat(s.Base); err != nil || !info.IsDir() {
		return s, nil
	}
	s.BaseFound = true
	l.Base = s.Base
	report, err := materialize.Inspect(l)
	if err != nil {
		return Status{}, err
	}
	s.Overrides = report.Overrides
	if s.Installed {
		s.Managed, s.Missing, s.Outdated = report.Managed, report.Missing, report.Outdated
	}
	return s, nil
}

func revision(checkout string) (commit string, changed bool) {
	head, err := exec.Command("git", "-C", checkout, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "", false
	}
	changes, _ := exec.Command("git", "-C", checkout, "status", "--porcelain").Output()
	return strings.TrimSpace(string(head)), len(changes) > 0
}

func packageVersion(base string) string {
	version, err := os.ReadFile(filepath.Join(base, "version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(version))
}

func (s Status) Write(w io.Writer) error {
	var b strings.Builder
	line := func(name, value string) { fmt.Fprintf(&b, "%-14s %s\n", name+":", value) }

	base := s.Base
	if !s.BaseFound {
		base += " (not found)"
	}
	line("Source", s.Source)
	line("Base", base)
	if s.Commit != "" {
		commit := s.Commit
		if s.LocalChanges {
			commit += " (local changes)"
		}
		line("Commit", commit)
	}
	line("Package", or(s.Package, "not installed"))
	line("yonux", s.CLI)
	line("yonux-ipc", or(s.IPC, "not found"))

	switch stale := len(s.Missing) + len(s.Outdated); {
	case !s.Installed:
		line("Configuration", "not installed; run yonux install")
	case stale > 0:
		line("Configuration", fmt.Sprintf("%d managed files, %d out of date; run yonux reload", s.Managed, stale))
	case s.BaseFound:
		line("Configuration", fmt.Sprintf("%d managed files, up to date", s.Managed))
	}

	if len(s.Overrides) == 0 {
		line("Overrides", "none")
	} else {
		b.WriteString("Overrides:\n")
	}
	for _, o := range s.Overrides {
		kind := "adds a file"
		if o.ReplacesBase {
			kind = "replaces the base"
		}
		fmt.Fprintf(&b, "  %s (%s)\n", o.Path, kind)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
