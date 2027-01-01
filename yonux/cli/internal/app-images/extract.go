package appimages

import (
	"bufio"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const appImagePrefix = "yonux-appimage-"

func extract(path, iconDir, id string) ([]byte, string, error) {
	image, err := openAppImage(path)
	if err != nil {
		return nil, "", err
	}
	listing, err := image.unsquashfs("-lc", image.path)
	if err != nil {
		return nil, "", err
	}
	files := make(map[string]bool)
	var desktopName string
	for line := range strings.Lines(string(listing)) {
		name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "squashfs-root/")
		if !ok {
			continue
		}
		if strings.HasSuffix(name, ".desktop") && !strings.Contains(name, "/") && desktopName == "" {
			desktopName = name
		}
		if name == ".DirIcon" || strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".svg") {
			files[name] = true
		}
	}
	if desktopName == "" {
		return nil, "", errors.New("no desktop file at the top of the AppImage")
	}
	desktop, err := image.cat(desktopName)
	if err != nil {
		return nil, "", err
	}
	if desktopEntryValue(desktop, "Name") == "" || desktopEntryValue(desktop, "Exec") == "" {
		return nil, "", errors.New("AppImage desktop entry is missing Name or Exec")
	}
	icon, err := image.extractIcon(iconDir, id, desktopEntryValue(desktop, "Icon"), files)
	return desktop, icon, err
}

type appImage struct {
	path   string
	offset int64
}

func openAppImage(path string) (appImage, error) {
	f, err := os.Open(path)
	if err != nil {
		return appImage{}, err
	}
	defer f.Close()

	var ident [elf.EI_NIDENT]byte
	if _, err := io.ReadFull(f, ident[:]); err != nil {
		return appImage{}, fmt.Errorf("not an AppImage: %w", err)
	}
	if string(ident[:4]) != elf.ELFMAG || ident[8] != 'A' || ident[9] != 'I' {
		return appImage{}, errors.New("not an AppImage")
	}
	if ident[10] != 2 {
		return appImage{}, fmt.Errorf("unsupported AppImage type %d", ident[10])
	}
	var order binary.ByteOrder = binary.LittleEndian
	if elf.Data(ident[elf.EI_DATA]) == elf.ELFDATA2MSB {
		order = binary.BigEndian
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return appImage{}, err
	}
	// The SquashFS image starts right after the section header table, which is
	// the last part of the runtime.
	var offset int64
	switch elf.Class(ident[elf.EI_CLASS]) {
	case elf.ELFCLASS64:
		var h elf.Header64
		if err := binary.Read(f, order, &h); err != nil {
			return appImage{}, err
		}
		offset = int64(h.Shoff) + int64(h.Shentsize)*int64(h.Shnum)
	case elf.ELFCLASS32:
		var h elf.Header32
		if err := binary.Read(f, order, &h); err != nil {
			return appImage{}, err
		}
		offset = int64(h.Shoff) + int64(h.Shentsize)*int64(h.Shnum)
	default:
		return appImage{}, errors.New("not an AppImage: unknown ELF class")
	}
	return appImage{path: path, offset: offset}, nil
}

func (a appImage) unsquashfs(args ...string) ([]byte, error) {
	args = append([]string{"-o", fmt.Sprint(a.offset)}, args...)
	cmd := exec.Command("unsquashfs", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("unsquashfs: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (a appImage) cat(name string) ([]byte, error) {
	return a.unsquashfs("-cat", "-no-wildcards", a.path, name)
}

func (a appImage) extractIcon(dir, id, iconName string, files map[string]bool) (string, error) {
	candidates := []string{}
	if iconName != "" && !strings.Contains(iconName, "/") {
		name := strings.TrimSuffix(strings.TrimSuffix(iconName, ".png"), ".svg")
		for _, size := range []string{"scalable", "512x512", "256x256", "128x128", "96x96", "64x64", "48x48"} {
			base := "usr/share/icons/hicolor/" + size + "/apps/" + name
			candidates = append(candidates, base+".svg", base+".png")
		}
		candidates = append(candidates, name+".svg", name+".png", "usr/share/pixmaps/"+name+".svg", "usr/share/pixmaps/"+name+".png")
	}
	for _, name := range append(candidates, ".DirIcon") {
		if !files[name] {
			continue
		}
		data, err := a.cat(name)
		if err != nil || len(data) == 0 {
			continue
		}
		ext := iconExtension(data)
		if ext == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		for _, stale := range []string{".png", ".svg"} {
			if stale != ext {
				os.Remove(filepath.Join(dir, id+stale))
			}
		}
		path := filepath.Join(dir, id+ext)
		return path, writeAtomic(path, data)
	}
	return "", nil
}

func iconExtension(data []byte) string {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return ".png"
	}
	head := data[:min(len(data), 512)]
	if bytes.Contains(head, []byte("<svg")) || bytes.HasPrefix(bytes.TrimSpace(head), []byte("<?xml")) {
		return ".svg"
	}
	return ""
}

func desktopEntryValue(desktop []byte, key string) string {
	group := ""
	scanner := bufio.NewScanner(bytes.NewReader(desktop))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			group = line
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && group == "[Desktop Entry]" && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func rewriteDesktopEntry(desktop []byte, appImagePath, iconPath string) []byte {
	var out bytes.Buffer
	group := ""
	args := ""
	scanner := bufio.NewScanner(bytes.NewReader(desktop))
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			group = trimmed
			if group == "[Desktop Entry]" {
				text := line + "\n"
				out.WriteString(text)
			}
			continue
		}
		if group != "[Desktop Entry]" || trimmed == "" {
			continue
		}
		key, value, _ := strings.Cut(trimmed, "=")
		switch strings.TrimSpace(key) {
		case "Exec":
			args = execArguments(strings.TrimSpace(value))
		case "TryExec", "Icon", "Actions", "DBusActivatable", "X-Yonux-AppImage", "X-CachyOS-PI-AppImage":
		default:
			text := line + "\n"
			out.WriteString(text)
		}
	}

	exec := quoteExecArgument(appImagePath)
	if args != "" {
		exec += " " + args
	}
	fmt.Fprintf(&out, "Exec=%s\n", exec)
	if iconPath != "" {
		fmt.Fprintf(&out, "Icon=%s\n", iconPath)
	}
	fmt.Fprintf(&out, "X-Yonux-AppImage=%s\n", appImagePath)
	return out.Bytes()
}

func execArguments(exec string) string {
	if rest, ok := strings.CutPrefix(exec, `"`); ok {
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case '\\':
				i++
			case '"':
				return strings.TrimSpace(rest[i+1:])
			}
		}
		return ""
	}
	_, args, _ := strings.Cut(exec, " ")
	return strings.TrimSpace(args)
}

func quoteExecArgument(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range arg {
		switch r {
		case '"', '`', '$', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	quoted := strings.ReplaceAll(b.String(), `\`, `\\`)
	return strings.ReplaceAll(quoted, "%", "%%")
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
