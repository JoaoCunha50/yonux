package appimages

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type Manager struct {
	Root         string
	Applications string
	Cache        string
}

func DefaultManager() (Manager, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Manager{}, err
		}
		data = filepath.Join(home, ".local", "share")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Manager{}, err
	}
	return Manager{
		Root:         filepath.Join(data, "yonux", "appimages"),
		Applications: filepath.Join(data, "applications"),
		Cache:        filepath.Join(cache, "yonux", "appimages"),
	}, nil
}

type Info struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Installed   bool   `json:"installed"`
	Portable    bool   `json:"portable"`
}

func portableData(path string) (map[string]string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	data := map[string]string{}
	for _, suffix := range []string{".home", ".config"} {
		for _, base := range []string{target, path} {
			stat, err := os.Stat(base + suffix)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if stat.IsDir() {
				data[suffix] = base + suffix
				break
			}
		}
	}
	return data, nil
}

func copyPortableData(source, destination string) error {
	data, err := portableData(source)
	if err != nil {
		return err
	}
	for suffix, dir := range data {
		if out, err := exec.Command("cp", "-aH", "--", dir, destination+suffix).CombinedOutput(); err != nil {
			return fmt.Errorf("copy portable data: %w: %s", err, bytes.TrimSpace(out))
		}
	}
	return nil
}

func movePortableData(source, destination string) error {
	data, err := portableData(source)
	if err != nil {
		return err
	}
	for suffix, dir := range data {
		if err := os.Rename(dir, destination+suffix); err != nil {
			return err
		}
	}
	return nil
}

func sourcePath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", path)
	}
	return path, nil
}

func digest(path string, dst io.Writer) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if dst == nil {
		dst = h
	} else {
		dst = io.MultiWriter(dst, h)
	}
	if _, err := io.Copy(dst, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m Manager) desktop(id string) string {
	return filepath.Join(m.Applications, id+".desktop")
}

func (m Manager) freeDestination(id, sum string) (string, error) {
	base := filepath.Join(m.Root, id+"-"+sum)
	dir := base
	for n := 2; ; n++ {
		_, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return filepath.Join(dir, "app.AppImage"), nil
		}
		if err != nil {
			return "", err
		}
		dir = base + "." + strconv.Itoa(n)
	}
}

func generation(id, dir string) string {
	slot, _ := strings.CutPrefix(filepath.Base(dir), id+"-")
	sum, _, _ := strings.Cut(slot, ".")
	return sum
}

func validID(id string) bool {
	return strings.HasPrefix(id, appImagePrefix) && filepath.Base(id) == id && !strings.ContainsAny(id, "\r\n")
}

func (m Manager) installed(id string, desktop []byte) (Info, bool) {
	path := desktopEntryValue(desktop, "X-Yonux-AppImage")
	dir := filepath.Dir(path)
	slot, ok := strings.CutPrefix(filepath.Base(dir), id+"-")
	if !ok || path != filepath.Join(m.Root, id+"-"+slot, "app.AppImage") {
		return Info{}, false
	}
	sum, suffix, numbered := strings.Cut(slot, ".")
	if numbered {
		if _, err := strconv.ParseUint(suffix, 10, 64); err != nil {
			return Info{}, false
		}
	}
	if len(sum) != sha256.Size*2 {
		return Info{}, false
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return Info{}, false
	}
	icon := desktopEntryValue(desktop, "Icon")
	if icon != filepath.Join(dir, "icon.png") && icon != filepath.Join(dir, "icon.svg") {
		icon = ""
	}
	return Info{ID: id, Name: desktopEntryValue(desktop, "Name"), Icon: icon, Source: path, Destination: path, Installed: true}, true
}

func (m Manager) List() ([]Info, error) {
	apps := []Info{}
	entries, err := os.ReadDir(m.Applications)
	if errors.Is(err, os.ErrNotExist) {
		return apps, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".desktop")
		if !ok || !validID(id) || !entry.Type().IsRegular() {
			continue
		}
		desktop, err := os.ReadFile(m.desktop(id))
		if err != nil {
			return nil, err
		}
		if app, ok := m.installed(id, desktop); ok {
			apps = append(apps, app)
		}
	}
	return apps, nil
}

func checkManaged(app Info) error {
	dir, err := os.Lstat(filepath.Dir(app.Destination))
	if err != nil {
		return err
	}
	if !dir.IsDir() {
		return fmt.Errorf("invalid managed directory for %s", app.ID)
	}
	file, err := os.Lstat(app.Destination)
	if err != nil {
		return err
	}
	if !file.Mode().IsRegular() {
		return fmt.Errorf("invalid managed bundle for %s", app.ID)
	}
	return nil
}

func (m Manager) lookup(id string) (Info, error) {
	if !validID(id) {
		return Info{}, fmt.Errorf("invalid AppImage ID %q", id)
	}
	desktop, err := m.readDesktop(id)
	if err != nil {
		return Info{}, err
	}
	app, ok := m.installed(id, desktop)
	if !ok {
		return Info{}, fmt.Errorf("not a managed AppImage: %s", id)
	}
	return app, checkManaged(app)
}

func (m Manager) freeID(sum string) (string, error) {
	base := appImagePrefix + sum[:16]
	id := base
	for n := 2; ; n++ {
		_, err := os.Lstat(m.desktop(id))
		if errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

func (m Manager) readDesktop(id string) ([]byte, error) {
	path := m.desktop(id)
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular desktop file: %s", path)
	}
	return os.ReadFile(path)
}

func (m Manager) matching(sum string) (Info, error) {
	apps, err := m.List()
	if err != nil {
		return Info{}, err
	}
	for _, app := range apps {
		if generation(app.ID, filepath.Dir(app.Destination)) != sum {
			continue
		}
		if err := checkManaged(app); err != nil {
			return Info{}, err
		}
		actual, err := digest(app.Destination, nil)
		if err != nil {
			return Info{}, err
		}
		if actual != sum {
			return Info{}, fmt.Errorf("managed bundle changed on disk; replace %s explicitly", app.ID)
		}
		return app, nil
	}
	return Info{}, nil
}

func (m Manager) checkLegacy(id, source string) error {
	if !validID(id) {
		return fmt.Errorf("invalid legacy AppImage ID %q", id)
	}
	desktop, err := m.readDesktop(id)
	if err != nil {
		return err
	}
	_, managed := m.installed(id, desktop)
	if managed || desktopEntryValue(desktop, "X-Yonux-AppImage") != source {
		return fmt.Errorf("not a legacy integration for %s: %s", source, m.desktop(id))
	}
	return nil
}

type installation struct {
	app Info
	old Info
	sum string
}

func (m Manager) plan(path, replaceID, legacyID string) (installation, error) {
	source, err := sourcePath(path)
	if err != nil {
		return installation{}, err
	}
	if legacyID == "" {
		if err := m.checkSource(source); err != nil {
			return installation{}, err
		}
	}
	sum, err := digest(source, nil)
	if err != nil {
		return installation{}, err
	}
	p := installation{app: Info{Source: source}, sum: sum}
	switch {
	case legacyID != "":
		p.app.ID = legacyID
		err = m.checkLegacy(legacyID, source)
	case replaceID != "":
		p.old, err = m.lookup(replaceID)
		if err == nil && generation(replaceID, filepath.Dir(p.old.Destination)) != sum {
			var other Info
			other, err = m.matching(sum)
			if other.Installed {
				return installation{}, fmt.Errorf("AppImage already installed as %s", other.ID)
			}
		}
		p.app.ID = replaceID
	default:
		p.old, err = m.matching(sum)
		if p.old.Installed {
			p.app = p.old
			p.app.Source = source
		} else if err == nil {
			p.app.ID, err = m.freeID(sum)
		}
	}
	if err != nil {
		return installation{}, err
	}
	if !p.old.Installed {
		data, err := portableData(source)
		if err != nil {
			return installation{}, err
		}
		p.app.Portable = len(data) > 0
	}
	if !p.app.Installed {
		p.app.Destination, err = m.freeDestination(p.app.ID, sum)
	}
	return p, err
}

func (m Manager) Inspect(path string) (Info, error) {
	p, err := m.plan(path, "", "")
	if err == nil && !p.app.Installed {
		_, err = p.app.extractMetadata(p.app.Source, m.Cache, p.sum)
	}
	return p.app, err
}

func (app *Info) extractMetadata(path, dir, key string) ([]byte, error) {
	desktop, icon, err := extract(path, dir, key)
	if err != nil {
		return nil, err
	}
	app.Name = desktopEntryValue(desktop, "Name")
	if app.Name == "" {
		return nil, errors.New("AppImage desktop entry has no Name")
	}
	app.Icon = icon
	return desktop, nil
}

func (m Manager) Install(path string, reinstall bool, legacyID string) (Info, error) {
	return m.publish(path, reinstall, "", legacyID)
}

func (m Manager) Replace(id, path string) (Info, error) {
	if id == "" {
		return Info{}, errors.New("replacement requires an AppImage ID")
	}
	return m.publish(path, true, id, "")
}

func (m Manager) publish(path string, reinstall bool, replaceID, legacyID string) (Info, error) {
	p, err := m.plan(path, replaceID, legacyID)
	if err != nil {
		return Info{}, err
	}
	app := p.app
	if app.Installed {
		if !reinstall {
			return app, nil
		}
		app.Destination, err = m.freeDestination(app.ID, p.sum)
		if err != nil {
			return Info{}, err
		}
	}
	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		return Info{}, err
	}
	dir := filepath.Dir(app.Destination)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return Info{}, err
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(dir)
		}
	}()
	if err := copyBundle(app, p.sum); err != nil {
		return Info{}, err
	}
	desktop, err := app.extractMetadata(app.Destination, dir, "icon")
	if err != nil {
		return Info{}, err
	}
	if app.Portable {
		if err := copyPortableData(app.Source, app.Destination); err != nil {
			return Info{}, err
		}
	}
	if err := os.MkdirAll(m.Applications, 0o755); err != nil {
		return Info{}, err
	}
	entry := rewriteDesktopEntry(desktop, app.Destination, app.Icon)
	if err := writeAtomic(m.desktop(app.ID), entry); err != nil {
		return Info{}, err
	}
	committed = true
	app.Installed = true
	if p.old.Installed {
		if err := movePortableData(p.old.Destination, app.Destination); err != nil {
			return app, fmt.Errorf("installed %s but its portable data remains in %s: %w", app.ID, filepath.Dir(p.old.Destination), err)
		}
		if err := discard(p.old); err != nil {
			return app, fmt.Errorf("installed %s but could not remove old bundle: %w", app.ID, err)
		}
	}
	return app, nil
}

func copyBundle(app Info, sum string) error {
	out, err := os.OpenFile(app.Destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	copied, err := digest(app.Source, out)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if copied != sum {
		return errors.New("AppImage changed during installation")
	}
	return nil
}

func discard(app Info) error {
	for _, path := range []string{app.Destination, app.Icon} {
		if path != "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	err := os.Remove(filepath.Dir(app.Destination))
	if errors.Is(err, syscall.ENOTEMPTY) {
		return nil
	}
	return err
}

func (m Manager) Remove(id string) error {
	app, err := m.lookup(id)
	if err != nil {
		return err
	}
	if err := os.Remove(m.desktop(id)); err != nil {
		return err
	}
	for _, suffix := range []string{".home", ".config"} {
		if err := os.RemoveAll(app.Destination + suffix); err != nil {
			return err
		}
	}
	return discard(app)
}
