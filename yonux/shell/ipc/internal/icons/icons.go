package icons

import (
	"os"
	"path/filepath"
	"strings"
)

func DataRoots() ([]string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		data = filepath.Join(home, ".local", "share")
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	return append([]string{data}, filepath.SplitList(dirs)...), nil
}

func Find(roots []string) map[string]string {
	paths := make(map[string]string)
	collect := func(dir string) {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			ext := filepath.Ext(name)
			switch ext {
			case ".png", ".svg", ".svgz", ".xpm":
				key := strings.TrimSuffix(name, ext)
				if _, ok := paths[key]; !ok {
					paths[key] = filepath.Join(dir, name)
				}
			}
		}
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		for _, size := range []string{"scalable", "48x48", "64x64", "96x96", "128x128", "256x256", "512x512", "32x32", "24x24", "22x22", "16x16"} {
			for _, context := range []string{"apps", "status"} {
				collect(filepath.Join(root, "icons", "hicolor", size, context))
			}
		}
		collect(filepath.Join(root, "pixmaps"))
	}
	return paths
}
