/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

// Package archiveutil provides safe external Unix tar operations. Commands are
// always invoked with argument vectors (never a shell), archive contents are
// validated before extraction, and extraction uses private staging directories.
package archiveutil

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Name  string
	IsDir bool
	Mode  string
}

var (
	capabilityMu   sync.Mutex
	capabilityPath string
	capabilityErr  error
)

func runTarDirect(ctx context.Context, tarPath string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, tarPath, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return stdout.Bytes(), stderr.Bytes(), fmt.Errorf("tar %s: %w: %s", strings.Join(args, " "), err, message)
		}
		return stdout.Bytes(), stderr.Bytes(), fmt.Errorf("tar %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), stderr.Bytes(), nil
}

func probeTarCapabilities(ctx context.Context, tarPath string) error {
	dir, err := os.MkdirTemp("", "kod-tar-probe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	stageParent := filepath.Join(dir, "stage")
	rootDir := filepath.Join(stageParent, "probe-root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(rootDir, "probe.txt"), []byte("kod-tar-probe\n"), 0o644); err != nil {
		return err
	}
	for _, probe := range []struct {
		name string
		flag string
	}{{"xz", "-cJf"}, {"gzip", "-czf"}} {
		archivePath := filepath.Join(dir, "probe."+probe.name)
		if _, _, err := runTarDirect(ctx, tarPath, probe.flag, archivePath, "-C", stageParent, "probe-root"); err != nil {
			return fmt.Errorf("Unix tar at %s does not support %s archive creation (GNU tar or macOS bsdtar with xz/gzip support is required; Windows is not supported): %w", tarPath, probe.name, err)
		}
		outDir := filepath.Join(dir, "out-"+probe.name)
		if err := os.MkdirAll(outDir, 0o700); err != nil {
			return err
		}
		if _, _, err := runTarDirect(ctx, tarPath, "-xf", archivePath, "-C", outDir); err != nil {
			return fmt.Errorf("Unix tar at %s does not support %s archive extraction (GNU tar or macOS bsdtar with xz/gzip support is required; Windows is not supported): %w", tarPath, probe.name, err)
		}
		data, err := os.ReadFile(filepath.Join(outDir, "probe-root", "probe.txt"))
		if err != nil || string(data) != "kod-tar-probe\n" {
			return fmt.Errorf("Unix tar at %s produced an invalid %s probe extraction: %v", tarPath, probe.name, err)
		}
	}
	return nil
}

func ensureTarCapabilities(ctx context.Context) error {
	tarPath, err := exec.LookPath("tar")
	if err != nil {
		return fmt.Errorf("Unix tar with xz/gzip support is required (GNU tar or macOS bsdtar; Windows is not supported): %w", err)
	}
	currentPath := os.Getenv("PATH")
	capabilityMu.Lock()
	if capabilityPath == currentPath {
		err := capabilityErr
		capabilityMu.Unlock()
		return err
	}
	capabilityMu.Unlock()
	probeErr := probeTarCapabilities(ctx, tarPath)
	capabilityMu.Lock()
	capabilityPath = currentPath
	capabilityErr = probeErr
	capabilityMu.Unlock()
	return probeErr
}

func runTar(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ensureTarCapabilities(ctx); err != nil {
		return nil, nil, err
	}
	return runTarDirect(ctx, "tar", args...)
}

// Create builds a tar-family archive atomically using external tar.
func Create(ctx context.Context, archivePath, stagingParent, rootName, format string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	flag := ""
	switch format {
	case "tar.xz", "xz":
		flag = "-cJf"
	case "tar.gz", "tgz", "gz":
		flag = "-czf"
	case "tar":
		flag = "-cf"
	default:
		return fmt.Errorf("unsupported archive format %q (supported: tar.xz, tar.gz, tgz, tar)", format)
	}
	if strings.TrimSpace(archivePath) == "" || strings.TrimSpace(stagingParent) == "" || strings.TrimSpace(rootName) == "" {
		return fmt.Errorf("archive path, staging parent and root name are required")
	}
	parent := filepath.Dir(archivePath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".kod-archive-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	defer os.Remove(tmpPath)
	if _, _, err := runTar(ctx, flag, tmpPath, "-C", stagingParent, rootName); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, archivePath); err != nil {
		return fmt.Errorf("moving archive into place: %w", err)
	}
	return nil
}

// List returns archive entry names from tar -tf.
func List(ctx context.Context, archivePath string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	stdout, _, err := runTar(ctx, "-tf", archivePath)
	if err != nil {
		return nil, err
	}
	text := strings.TrimRight(string(stdout), "\n")
	if text == "" {
		return nil, fmt.Errorf("archive %q is empty", archivePath)
	}
	return strings.Split(text, "\n"), nil
}

func cleanEntryName(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("archive entry %q contains a NUL byte", raw)
	}
	if strings.Contains(raw, `\`) {
		return "", fmt.Errorf("archive entry %q contains a backslash", raw)
	}
	raw = strings.TrimPrefix(raw, "./")
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("archive entry %q is absolute", raw)
	}
	if len(raw) >= 2 && raw[1] == ':' {
		return "", fmt.Errorf("archive entry %q has a drive prefix", raw)
	}
	raw = strings.TrimSuffix(raw, "/")
	if raw == "" || raw == "." {
		return "", nil
	}
	clean := path.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("archive entry %q escapes the archive root", raw)
	}
	return clean, nil
}

// Validate checks tar entry names, types and permission bits before extraction.
// Only regular files and directories are accepted; symlinks, hardlinks,
// devices, duplicates, traversal paths and unsafe modes are rejected.
func Validate(ctx context.Context, archivePath string) ([]Entry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	names, err := List(ctx, archivePath)
	if err != nil {
		return nil, err
	}
	stdout, _, err := runTar(ctx, "-tvf", archivePath)
	if err != nil {
		return nil, err
	}
	verboseText := strings.TrimRight(string(stdout), "\n")
	if verboseText == "" {
		return nil, fmt.Errorf("archive %q has no verbose listing", archivePath)
	}
	verbose := strings.Split(verboseText, "\n")
	if len(names) != len(verbose) {
		return nil, fmt.Errorf("cannot safely inspect archive entries: %d names vs %d verbose lines", len(names), len(verbose))
	}
	entries := make([]Entry, 0, len(names))
	seen := map[string]bool{}
	for i, rawName := range names {
		clean, err := cleanEntryName(rawName)
		if err != nil {
			return nil, err
		}
		if clean == "" {
			continue
		}
		if seen[clean] {
			return nil, fmt.Errorf("duplicate archive entry %q", rawName)
		}
		seen[clean] = true
		fields := strings.Fields(verbose[i])
		if len(fields) == 0 {
			return nil, fmt.Errorf("cannot inspect permissions for archive entry %q", rawName)
		}
		mode := fields[0]
		if len(mode) < 10 {
			return nil, fmt.Errorf("cannot inspect permissions for archive entry %q", rawName)
		}
		typeChar := mode[0]
		if typeChar != '-' && typeChar != 'd' {
			return nil, fmt.Errorf("archive entry %q is not a regular file or directory (type %q)", rawName, string(typeChar))
		}
		for _, idx := range []int{3, 6, 9} {
			if mode[idx] == 's' || mode[idx] == 'S' || mode[idx] == 't' || mode[idx] == 'T' {
				return nil, fmt.Errorf("archive entry %q has setuid, setgid or sticky permissions", rawName)
			}
		}
		if mode[8] == 'w' {
			return nil, fmt.Errorf("archive entry %q is world-writable", rawName)
		}
		entries = append(entries, Entry{Name: clean, IsDir: typeChar == 'd', Mode: mode})
	}
	return entries, nil
}

// Extract runs tar -xf into an existing private directory. Callers must call
// Validate before extracting untrusted archives.
func Extract(ctx context.Context, archivePath, destDir string, entries ...string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	args := []string{"-xf", archivePath, "-C", destDir}
	args = append(args, entries...)
	_, _, err := runTar(ctx, args...)
	return err
}

// ExtractValidated validates an archive then extracts it into destDir.
func ExtractValidated(ctx context.Context, archivePath, destDir string) ([]Entry, error) {
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return nil, err
	}
	entries, err := Validate(ctx, archivePath)
	if err != nil {
		return nil, err
	}
	if err := Extract(ctx, archivePath, destDir); err != nil {
		return nil, err
	}
	return entries, nil
}

// ReadFile extracts a single validated regular file entry to memory.
func ReadFile(ctx context.Context, archivePath, entry string, limit int64) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	clean, err := cleanEntryName(entry)
	if err != nil || clean == "" {
		return nil, fmt.Errorf("invalid archive entry %q", entry)
	}
	stdout, _, err := runTar(ctx, "-xOf", archivePath, clean)
	if err != nil {
		return nil, err
	}
	if limit > 0 && int64(len(stdout)) > limit {
		return nil, fmt.Errorf("archive entry %q is too large", entry)
	}
	return stdout, nil
}

// NormaliseExtractedTree rejects symlinks/non-regular entries and sets safe
// file/directory modes.
func NormaliseExtractedTree(root string) error {
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("extracted entry %q is a symlink, which is not allowed", p)
		}
		if info.IsDir() {
			return os.Chmod(p, 0o755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("extracted entry %q is not a regular file or directory", p)
		}
		mode := os.FileMode(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			mode = 0o755
		}
		return os.Chmod(p, mode)
	})
}

// FixedMtime returns the normalised archive mtime from SOURCE_DATE_EPOCH
// (Unix seconds) when set, otherwise the Kod fixed epoch 2026-01-01 UTC.
func FixedMtime() time.Time {
	if epoch := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); epoch != "" {
		if seconds, err := strconv.ParseInt(epoch, 10, 64); err == nil && seconds >= 0 {
			return time.Unix(seconds, 0).UTC()
		}
	}
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

// SetTreeMtime normalises all file/directory mtimes under root.
func SetTreeMtime(root string, modTime time.Time) error {
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("refusing to archive non-regular file %s", p)
			}
		}
		return os.Chtimes(p, modTime, modTime)
	})
}

// CopyFileAtomic copies a file to dest via a temporary sibling and rename.
func CopyFileAtomic(src, dest string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".kod-copy-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	return os.Rename(tmpPath, dest)
}
