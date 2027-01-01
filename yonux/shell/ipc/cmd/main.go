package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"yonux/shell/ipc/internal/clipboard"
	"yonux/shell/ipc/internal/icons"
	"yonux/shell/ipc/internal/matugen"
)

const usage = `usage: yonux-ipc <command>

commands:
  theme <wallpaper> [scheme]     - render the matugen templates and print the palette as JSON
  icons                          - list installed fallback icons as JSON
  clipboard <operation> [args]   - list, copy, preview, delete or wipe clipboard history`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error

	switch os.Args[1] {
	case "theme":
		err = runTheme(os.Args[2:])
	case "icons":
		err = runIcons(os.Args[2:])
	case "clipboard":
		err = runClipboard(os.Args[2:])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "yonux-ipc:", err)
		os.Exit(1)
	}
}

func runTheme(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("usage: yonux-ipc theme <wallpaper> [scheme]")
	}
	scheme := matugen.TonalSpot
	if len(args) == 2 {
		var err error
		if scheme, err = matugen.ParseScheme(args[1]); err != nil {
			return err
		}
	}

	palette, err := matugen.ChangeShellTheme(args[0], scheme)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(palette)
	return err
}

func runIcons(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: yonux-ipc icons")
	}
	roots, err := icons.DataRoots()
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(icons.Find(roots))
}

func runClipboard(args []string) error {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		return fmt.Errorf("XDG_RUNTIME_DIR is not set")
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		return clipboard.List(runtimeDir, os.Stdout)
	case len(args) == 3 && args[0] == "copy":
		return clipboard.Copy(args[1], args[2])
	case len(args) == 2 && args[0] == "delete":
		return clipboard.Delete(args[1], runtimeDir)
	case len(args) == 1 && args[0] == "wipe":
		return clipboard.Wipe(runtimeDir)
	case len(args) == 3 && args[0] == "thumbnail":
		return clipboard.Thumbnail(args[1], args[2], runtimeDir, os.Stdout)
	}
	return errors.New("usage: yonux-ipc clipboard <list|copy|delete|wipe|thumbnail>")
}
