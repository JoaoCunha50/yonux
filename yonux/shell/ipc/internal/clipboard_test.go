package internal

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeExecutable(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRunClipboardListEmitsValidatedJSON(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, bin, "cliphist", `
[ "$1" = list ]
[ "$2" = -fields ]
[ "$3" = id,timestamp,mime,format,preview ]
printf '12\t1700000002\ttext/plain\t\talpha\tbeta\n'
printf '9\t1700000001\timage/png\tpng\t[[ binary data 12 KiB png 20x30 ]]\n'
`)
	t.Setenv("PATH", bin)

	var out bytes.Buffer
	if err := RunClipboard([]string{"list"}, filepath.Join(t.TempDir(), "runtime"), &out); err != nil {
		t.Fatal(err)
	}
	var got []struct {
		ID        string `json:"id"`
		Timestamp int64  `json:"timestamp"`
		MIME      string `json:"mime"`
		Format    string `json:"format"`
		Preview   string `json:"preview"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.Bytes())
	}
	if len(got) != 2 {
		t.Fatalf("entries = %d; want 2", len(got))
	}
	if got[0].ID != "12" || got[0].Timestamp != 1700000002 || got[0].MIME != "text/plain" || got[0].Format != "" || got[0].Preview != "alpha\tbeta" {
		t.Fatalf("first entry = %+v", got[0])
	}
	if got[1].ID != "9" || got[1].Format != "png" || got[1].Preview != "[[ binary data 12 KiB png 20x30 ]]" {
		t.Fatalf("second entry = %+v", got[1])
	}
}

// cliphist 0.7.0 (the Arch package) ignores -fields and prints only id and preview.
func TestRunClipboardListAcceptsLegacyTwoColumnOutput(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, bin, "cliphist", `
printf '7\t[[ binary data 93 B png 20x30 ]]\n'
printf '6\t[[ binary data 2 KiB jpeg 640x480 ]]\n'
printf '5\talpha beta\n'
`)
	t.Setenv("PATH", bin)

	var out bytes.Buffer
	if err := RunClipboard([]string{"list"}, t.TempDir(), &out); err != nil {
		t.Fatal(err)
	}
	var got []struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
		MIME     string `json:"mime"`
		Format   string `json:"format"`
		Preview  string `json:"preview"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.Bytes())
	}
	if len(got) != 3 {
		t.Fatalf("entries = %d; want 3", len(got))
	}
	if got[0].ID != "7" || got[0].Format != "png" || got[0].MIME != "image/png" {
		t.Fatalf("png entry = %+v", got[0])
	}
	if got[1].Format != "jpeg" || got[1].MIME != "image/jpeg" {
		t.Fatalf("jpeg entry = %+v", got[1])
	}
	if got[2].ID != "5" || got[2].Format != "" || got[2].MIME != "" || got[2].Preview != "alpha beta" {
		t.Fatalf("text entry = %+v", got[2])
	}
	if !decimal(got[0].Revision) || got[0].Revision == got[1].Revision {
		t.Fatalf("revisions = %q, %q; want distinct decimal keys", got[0].Revision, got[1].Revision)
	}
}

func TestRunClipboardListPrunesStaleThumbnails(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, bin, "cliphist", `
printf '12\t1700000002\timage/png\tpng\timage\n'
`)
	t.Setenv("PATH", bin)
	runtime := t.TempDir()
	thumbnails := filepath.Join(runtime, "yonux", "clipboard")
	if err := os.MkdirAll(thumbnails, 0o700); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(thumbnails, "12-1700000002.png")
	stale := filepath.Join(thumbnails, "9-1700000001.png")
	writeFile := func(path string) {
		if err := os.WriteFile(path, []byte("thumbnail"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(active)
	writeFile(stale)
	writeFile(filepath.Join(thumbnails, ".thumbnail-abandoned"))

	var out bytes.Buffer
	if err := RunClipboard([]string{"list"}, runtime, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(active); err != nil {
		t.Fatalf("active thumbnail removed: %v", err)
	}
	for _, path := range []string{stale, filepath.Join(thumbnails, ".thumbnail-abandoned")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stale thumbnail remains at %s: %v", path, err)
		}
	}
}

func TestRunClipboardCopyStreamsOriginalBytesWithMIME(t *testing.T) {
	bin := t.TempDir()
	payloadPath := filepath.Join(t.TempDir(), "payload")
	payload := []byte{' ', 'a', 0, '\n', 'b', ' ', '\n'}
	if err := os.WriteFile(payloadPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	copiedPath := filepath.Join(t.TempDir(), "copied")
	argsPath := filepath.Join(t.TempDir(), "wl-copy.args")
	writeExecutable(t, bin, "cliphist", `
[ "$1" = decode ]
[ "$2" = 12 ]
cat `+payloadPath+`
`)
	writeExecutable(t, bin, "wl-copy", `
printf '%s\n' "$@" > `+argsPath+`
cat > `+copiedPath+`
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out bytes.Buffer
	if err := RunClipboard([]string{"copy", "12", "image/png"}, t.TempDir(), &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(copiedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("copied bytes = %v; want %v", got, payload)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "--type\nimage/png\n" {
		t.Fatalf("wl-copy args = %q", args)
	}
	if out.Len() != 0 {
		t.Fatalf("copy output = %q; want empty", out.Bytes())
	}
}

// wl-copy forks a child that keeps serving the selection with the parent's
// stdout and stderr; copy must return once wl-copy itself exits.
func TestRunClipboardCopyReturnsWhileWlCopyServesInBackground(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, bin, "cliphist", `
printf 'payload'
`)
	writeExecutable(t, bin, "wl-copy", `
cat > /dev/null
sleep 5 &
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	start := time.Now()
	var out bytes.Buffer
	if err := RunClipboard([]string{"copy", "12", ""}, t.TempDir(), &out); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("copy waited %v for the background wl-copy child", elapsed)
	}
}

func TestRunClipboardCopyReportsWlCopyFailure(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, bin, "cliphist", `
printf 'payload'
`)
	writeExecutable(t, bin, "wl-copy", `
cat > /dev/null
echo 'no wayland display' >&2
exit 1
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out bytes.Buffer
	err := RunClipboard([]string{"copy", "12", ""}, t.TempDir(), &out)
	if err == nil || !strings.Contains(err.Error(), "no wayland display") {
		t.Fatalf("copy error = %v; want wl-copy stderr", err)
	}
}

func TestRunClipboardDeleteUsesIDAndRemovesOnlyItsThumbnails(t *testing.T) {
	bin := t.TempDir()
	deletedPath := filepath.Join(t.TempDir(), "deleted")
	writeExecutable(t, bin, "cliphist", `
[ "$1" = delete ]
cat > `+deletedPath+`
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runtime := t.TempDir()
	thumbnails := filepath.Join(runtime, "yonux", "clipboard")
	if err := os.MkdirAll(thumbnails, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"12-1.png", "12-2.png", "120-1.png"} {
		if err := os.WriteFile(filepath.Join(thumbnails, name), []byte("thumbnail"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	if err := RunClipboard([]string{"delete", "12"}, runtime, &out); err != nil {
		t.Fatal(err)
	}
	deleted, err := os.ReadFile(deletedPath)
	if err != nil || string(deleted) != "12\n" {
		t.Fatalf("cliphist delete stdin = %q, %v", deleted, err)
	}
	for _, name := range []string{"12-1.png", "12-2.png"} {
		if _, err := os.Stat(filepath.Join(thumbnails, name)); !os.IsNotExist(err) {
			t.Fatalf("thumbnail %s remains: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(thumbnails, "120-1.png")); err != nil {
		t.Fatalf("unrelated thumbnail removed: %v", err)
	}
}

func TestRunClipboardWipeRemovesAllThumbnailsAfterSuccess(t *testing.T) {
	bin := t.TempDir()
	called := filepath.Join(t.TempDir(), "wipe-called")
	writeExecutable(t, bin, "cliphist", `
[ "$1" = wipe ]
touch `+called+`
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runtime := t.TempDir()
	thumbnails := filepath.Join(runtime, "yonux", "clipboard")
	if err := os.MkdirAll(thumbnails, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(thumbnails, "12-1.png"), []byte("thumbnail"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := RunClipboard([]string{"wipe"}, runtime, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(called); err != nil {
		t.Fatalf("cliphist wipe was not called: %v", err)
	}
	if _, err := os.Stat(thumbnails); !os.IsNotExist(err) {
		t.Fatalf("thumbnail directory remains: %v", err)
	}
}

func TestRunClipboardThumbnailCreatesBoundedPrivatePNG(t *testing.T) {
	bin := t.TempDir()
	sourcePath := filepath.Join(t.TempDir(), "source.png")
	source, err := os.Create(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	imageData := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := range 400 {
		for x := range 800 {
			imageData.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 100, A: 255})
		}
	}
	if err := png.Encode(source, imageData); err != nil {
		source.Close()
		t.Fatal(err)
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, bin, "cliphist", `
[ "$1" = decode ]
[ "$2" = 12 ]
cat `+sourcePath+`
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runtime := t.TempDir()

	var out bytes.Buffer
	if err := RunClipboard([]string{"thumbnail", "12", "1700000002"}, runtime, &out); err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(out.String())
	wantPath := filepath.Join(runtime, "yonux", "clipboard", "12-1700000002.png")
	if path != wantPath {
		t.Fatalf("thumbnail path = %q; want %q", path, wantPath)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	config, format, err := image.DecodeConfig(file)
	file.Close()
	if err != nil || format != "png" || config.Width != 384 || config.Height != 192 {
		t.Fatalf("thumbnail = %dx%d %s, %v; want 384x192 png", config.Width, config.Height, format, err)
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("thumbnail mode = %o; want 600", fileInfo.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("thumbnail directory mode = %o; want 700", dirInfo.Mode().Perm())
	}
}
