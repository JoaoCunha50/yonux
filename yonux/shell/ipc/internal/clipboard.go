package internal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// clipboardEntry is one history record. Revision distinguishes payloads that
// could share an ID (a replaced database): the timestamp when cliphist reports
// one, otherwise a hash of the preview. Timestamp is 0 when unknown.
type clipboardEntry struct {
	ID        string `json:"id"`
	Revision  string `json:"revision"`
	Timestamp int64  `json:"timestamp"`
	MIME      string `json:"mime"`
	Format    string `json:"format"`
	Preview   string `json:"preview"`
}

// binaryPreview matches cliphist's preview of image payloads, e.g.
// "[[ binary data 12 KiB png 20x30 ]]".
var binaryPreview = regexp.MustCompile(`^\[\[ binary data .+ ([a-z]+) \d+x\d+ \]\]$`)

// RunClipboard executes one clipboard operation. runtimeDir stores private,
// session-scoped image previews; list and thumbnail results are written to out.
func RunClipboard(args []string, runtimeDir string, out io.Writer) error {
	if len(args) == 1 && args[0] == "list" {
		return listClipboard(runtimeDir, out)
	}
	if len(args) == 3 && args[0] == "copy" {
		return copyClipboard(args[1], args[2])
	}
	if len(args) == 2 && args[0] == "delete" {
		return deleteClipboard(args[1], runtimeDir)
	}
	if len(args) == 1 && args[0] == "wipe" {
		return wipeClipboard(runtimeDir)
	}
	if len(args) == 3 && args[0] == "thumbnail" {
		return thumbnailClipboard(args[1], args[2], runtimeDir, out)
	}
	return fmt.Errorf("usage: yonux-ipc clipboard <list|copy|delete|wipe|thumbnail>")
}

func listClipboard(runtimeDir string, out io.Writer) error {
	cmd := exec.Command("cliphist", "list", "-fields", "id,timestamp,mime,format,preview")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("cliphist list", err, stderr.String())
	}

	entries := make([]clipboardEntry, 0)
	scanner := bufio.NewScanner(&stdout)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		entry, err := parseClipboardRecord(scanner.Text())
		if err != nil {
			return fmt.Errorf("cliphist list: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("cliphist list: %w", err)
	}
	if err := pruneThumbnails(runtimeDir, entries); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(entries)
}

// parseClipboardRecord accepts the five requested fields, or the id and preview
// that cliphist releases without -fields support print instead. Those releases
// replace tabs in the preview, so a record never has two to four tabs.
func parseClipboardRecord(line string) (clipboardEntry, error) {
	var entry clipboardEntry
	switch fields := strings.SplitN(line, "\t", 5); len(fields) {
	case 5:
		timestamp, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || timestamp < 0 {
			return entry, fmt.Errorf("invalid timestamp %q", fields[1])
		}
		entry = clipboardEntry{
			ID:        fields[0],
			Revision:  fields[1],
			Timestamp: timestamp,
			MIME:      fields[2],
			Format:    fields[3],
			Preview:   fields[4],
		}
	case 2:
		hash := fnv.New32a()
		hash.Write([]byte(fields[1]))
		entry = clipboardEntry{
			ID:       fields[0],
			Revision: strconv.FormatUint(uint64(hash.Sum32()), 10),
			Preview:  fields[1],
		}
		if match := binaryPreview.FindStringSubmatch(fields[1]); match != nil {
			entry.Format = match[1]
			entry.MIME = "image/" + match[1]
		}
	default:
		return entry, fmt.Errorf("malformed record")
	}
	if !decimal(entry.ID) {
		return entry, fmt.Errorf("invalid id %q", entry.ID)
	}
	return entry, nil
}

func pruneThumbnails(runtimeDir string, entries []clipboardEntry) error {
	dir := filepath.Join(runtimeDir, "yonux", "clipboard")
	children, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read clipboard thumbnails: %w", err)
	}
	active := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		active[entry.ID+"-"+entry.Revision+".png"] = struct{}{}
	}
	for _, child := range children {
		if _, keep := active[child.Name()]; keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, child.Name())); err != nil {
			return fmt.Errorf("remove stale clipboard thumbnail %s: %w", child.Name(), err)
		}
	}
	return nil
}

func copyClipboard(id, mime string) error {
	if !decimal(id) {
		return fmt.Errorf("clipboard copy: invalid id %q", id)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("clipboard copy pipe: %w", err)
	}

	decode := exec.Command("cliphist", "decode", id)
	var decodeStderr bytes.Buffer
	decode.Stdout = writer
	decode.Stderr = &decodeStderr

	copyArgs := []string(nil)
	if mime != "" {
		copyArgs = []string{"--type", mime}
	}
	// wl-copy forks a child that serves the selection and inherits its stdout
	// and stderr. A pipe would keep Wait blocked until that child exits, so
	// stdout goes to /dev/null and stderr to an unlinked file.
	copyStderr, err := os.CreateTemp("", "yonux-wl-copy-*")
	if err != nil {
		reader.Close()
		writer.Close()
		return fmt.Errorf("clipboard copy stderr: %w", err)
	}
	os.Remove(copyStderr.Name())
	defer copyStderr.Close()
	copyCommand := exec.Command("wl-copy", copyArgs...)
	copyCommand.Stdin = reader
	copyCommand.Stderr = copyStderr

	if err := copyCommand.Start(); err != nil {
		reader.Close()
		writer.Close()
		return commandError("wl-copy", err, "")
	}
	if err := decode.Start(); err != nil {
		reader.Close()
		writer.Close()
		copyCommand.Process.Kill()
		copyCommand.Wait()
		return commandError("cliphist decode", err, decodeStderr.String())
	}
	reader.Close()
	writer.Close()

	decodeErr := decode.Wait()
	copyErr := copyCommand.Wait()
	if decodeErr != nil {
		return commandError("cliphist decode", decodeErr, decodeStderr.String())
	}
	if copyErr != nil {
		message, _ := io.ReadAll(io.NewSectionReader(copyStderr, 0, 64<<10))
		return commandError("wl-copy", copyErr, string(message))
	}
	return nil
}

func deleteClipboard(id, runtimeDir string) error {
	if !decimal(id) {
		return fmt.Errorf("clipboard delete: invalid id %q", id)
	}
	cmd := exec.Command("cliphist", "delete")
	var stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(id + "\n")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("cliphist delete", err, stderr.String())
	}
	return removeThumbnails(runtimeDir, id+"-")
}

func removeThumbnails(runtimeDir, prefix string) error {
	dir := filepath.Join(runtimeDir, "yonux", "clipboard")
	children, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read clipboard thumbnails: %w", err)
	}
	for _, child := range children {
		if !strings.HasPrefix(child.Name(), prefix) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, child.Name())); err != nil {
			return fmt.Errorf("remove clipboard thumbnail %s: %w", child.Name(), err)
		}
	}
	return nil
}

func wipeClipboard(runtimeDir string) error {
	cmd := exec.Command("cliphist", "wipe")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("cliphist wipe", err, stderr.String())
	}
	if err := os.RemoveAll(filepath.Join(runtimeDir, "yonux", "clipboard")); err != nil {
		return fmt.Errorf("remove clipboard thumbnails: %w", err)
	}
	return nil
}

const (
	thumbnailMaxBytes  = 24 << 20
	thumbnailMaxPixels = 24_000_000
	thumbnailMaxSide   = 384
)

func thumbnailClipboard(id, revision, runtimeDir string, out io.Writer) error {
	if !decimal(id) {
		return fmt.Errorf("clipboard thumbnail: invalid id %q", id)
	}
	if !decimal(revision) {
		return fmt.Errorf("clipboard thumbnail: invalid revision %q", revision)
	}
	dir, err := privateThumbnailDir(runtimeDir)
	if err != nil {
		return err
	}
	finalPath := filepath.Join(dir, id+"-"+revision+".png")
	if info, err := os.Stat(finalPath); err == nil && info.Mode().IsRegular() {
		_, err = fmt.Fprintln(out, finalPath)
		return err
	}

	payload, err := os.CreateTemp(dir, ".payload-*")
	if err != nil {
		return fmt.Errorf("create clipboard payload: %w", err)
	}
	payloadPath := payload.Name()
	defer os.Remove(payloadPath)
	defer payload.Close()

	decode := exec.Command("cliphist", "decode", id)
	var stderr bytes.Buffer
	stdout, err := decode.StdoutPipe()
	if err != nil {
		return fmt.Errorf("cliphist decode stdout: %w", err)
	}
	decode.Stderr = &stderr
	if err := decode.Start(); err != nil {
		return commandError("cliphist decode", err, stderr.String())
	}
	written, copyErr := io.Copy(payload, io.LimitReader(stdout, thumbnailMaxBytes+1))
	if copyErr != nil || written > thumbnailMaxBytes {
		decode.Process.Kill()
		decode.Wait()
		if copyErr != nil {
			return fmt.Errorf("read clipboard image: %w", copyErr)
		}
		return fmt.Errorf("clipboard thumbnail: payload exceeds %d bytes", thumbnailMaxBytes)
	}
	if err := decode.Wait(); err != nil {
		return commandError("cliphist decode", err, stderr.String())
	}
	if _, err := payload.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind clipboard image: %w", err)
	}
	config, _, err := image.DecodeConfig(payload)
	if err != nil {
		return fmt.Errorf("decode clipboard image metadata: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > thumbnailMaxPixels {
		return fmt.Errorf("clipboard thumbnail: invalid or oversized dimensions %dx%d", config.Width, config.Height)
	}
	if _, err := payload.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind clipboard image: %w", err)
	}
	source, _, err := image.Decode(payload)
	if err != nil {
		return fmt.Errorf("decode clipboard image: %w", err)
	}
	thumbnail := scaleImage(source, thumbnailMaxSide)

	output, err := os.CreateTemp(dir, ".thumbnail-*")
	if err != nil {
		return fmt.Errorf("create clipboard thumbnail: %w", err)
	}
	outputPath := output.Name()
	defer os.Remove(outputPath)
	if err := png.Encode(output, thumbnail); err != nil {
		output.Close()
		return fmt.Errorf("encode clipboard thumbnail: %w", err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close clipboard thumbnail: %w", err)
	}
	if err := os.Rename(outputPath, finalPath); err != nil {
		return fmt.Errorf("install clipboard thumbnail: %w", err)
	}
	if _, err := fmt.Fprintln(out, finalPath); err != nil {
		return fmt.Errorf("write clipboard thumbnail path: %w", err)
	}
	return nil
}

func privateThumbnailDir(runtimeDir string) (string, error) {
	if runtimeDir == "" {
		return "", fmt.Errorf("XDG_RUNTIME_DIR is not set")
	}
	parent := filepath.Join(runtimeDir, "yonux")
	dir := filepath.Join(parent, "clipboard")
	for _, path := range []string{parent, dir} {
		if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("create clipboard runtime directory: %w", err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return "", fmt.Errorf("inspect clipboard runtime directory: %w", err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("clipboard runtime path %s is not a directory", path)
		}
		if err := os.Chmod(path, 0o700); err != nil {
			return "", fmt.Errorf("secure clipboard runtime directory: %w", err)
		}
	}
	return dir, nil
}

func scaleImage(source image.Image, maxSide int) image.Image {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= maxSide && height <= maxSide {
		return source
	}
	targetWidth, targetHeight := maxSide, maxSide
	if width >= height {
		targetHeight = max(1, height*maxSide/width)
	} else {
		targetWidth = max(1, width*maxSide/height)
	}
	target := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
	for y := range targetHeight {
		sourceY := bounds.Min.Y + y*height/targetHeight
		for x := range targetWidth {
			sourceX := bounds.Min.X + x*width/targetWidth
			target.Set(x, y, source.At(sourceX, sourceY))
		}
	}
	return target
}

func decimal(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func commandError(name string, err error, stderr string) error {
	stderr = strings.TrimSpace(stderr)
	if stderr == "" {
		return fmt.Errorf("%s: %w", name, err)
	}
	return fmt.Errorf("%s: %w: %s", name, err, stderr)
}
