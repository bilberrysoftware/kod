/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	SumfileName      = "kod-sumfile.json"
	SumfileFormat    = "kod-sumfile"
	SumfileFormatVer = "1"
	SumfileAlgorithm = "sha256"
)

type SumfileEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
}

type Sumfile struct {
	Format        string         `json:"format"`
	FormatVersion string         `json:"formatVersion"`
	Algorithm     string         `json:"algorithm"`
	Coverage      string         `json:"coverage"`
	Files         []SumfileEntry `json:"files"`
}

type FileRecord struct {
	Path   string
	SHA256 string
	Size   int64
	Type   string
}

func hashFileStreaming(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func WriteSHA256Sidecar(archivePath string) error {
	hash, _, err := hashFileStreaming(archivePath)
	if err != nil {
		return fmt.Errorf("hashing archive %s: %w", archivePath, err)
	}
	sidecar := archivePath + ".sha256"
	content := fmt.Sprintf("%s  %s\n", hash, filepath.Base(archivePath))
	if err := atomicWriteFile(sidecar, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", sidecar, err)
	}
	return nil
}

func VerifySHA256Sidecar(archivePath string) (bool, error) {
	sidecar := archivePath + ".sha256"
	data, err := os.ReadFile(sidecar)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	fields := strings.Fields(strings.TrimSpace(string(data)))
	if len(fields) != 2 || !isLowerSHA256Hex(fields[0]) || fields[1] != filepath.Base(archivePath) {
		return true, fmt.Errorf("malformed SHA-256 sidecar %s", sidecar)
	}
	actual, _, err := hashFileStreaming(archivePath)
	if err != nil {
		return true, err
	}
	if !strings.EqualFold(actual, fields[0]) {
		return true, fmt.Errorf("SHA-256 sidecar mismatch for %s: sidecar %s, archive %s", archivePath, fields[0], actual)
	}
	return true, nil
}

func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".kod-atomic-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func collectSumfileEntries(root string) ([]SumfileEntry, error) {
	var entries []SumfileEntry
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == SumfileName {
			return nil
		}
		if err := validateSubjectPath(rel); err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if strings.HasPrefix(target, "/") || strings.ContainsRune(target, '\x00') || strings.Contains(target, `\`) {
				return fmt.Errorf("unsafe symlink target %q for %s", target, rel)
			}
			entries = append(entries, SumfileEntry{Path: rel, SHA256: sha256HexBytes([]byte(target)), Size: int64(len(target)), Type: "symlink"})
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to sumfile non-regular file %s", p)
		}
		hash, size, err := hashFileStreaming(p)
		if err != nil {
			return err
		}
		entries = append(entries, SumfileEntry{Path: rel, SHA256: hash, Size: size, Type: "file"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

func WriteSumfile(root string) (*Sumfile, error) {
	entries, err := collectSumfileEntries(root)
	if err != nil {
		return nil, fmt.Errorf("collecting sumfile entries: %w", err)
	}
	sumfile := &Sumfile{Format: SumfileFormat, FormatVersion: SumfileFormatVer, Algorithm: SumfileAlgorithm, Coverage: "all-archive-files-except-" + SumfileName, Files: entries}
	data, err := json.MarshalIndent(sumfile, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(root, SumfileName), data, 0o644); err != nil {
		return nil, fmt.Errorf("writing %s: %w", SumfileName, err)
	}
	return sumfile, nil
}

func ParseSumfile(data []byte) (*Sumfile, error) {
	value, err := DecodeStrictJSON(data)
	if err != nil {
		return nil, fmt.Errorf("parsing sumfile: %w", err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("sumfile must be a JSON object")
	}
	if err := exactJSONKeys(object, "format", "formatVersion", "algorithm", "coverage", "files"); err != nil {
		return nil, err
	}
	format, err := jsonString(object, "format")
	if err != nil {
		return nil, err
	}
	version, err := jsonString(object, "formatVersion")
	if err != nil {
		return nil, err
	}
	algorithm, err := jsonString(object, "algorithm")
	if err != nil {
		return nil, err
	}
	coverage, err := jsonString(object, "coverage")
	if err != nil {
		return nil, err
	}
	if format != SumfileFormat || version != SumfileFormatVer || algorithm != SumfileAlgorithm {
		return nil, fmt.Errorf("unsupported sumfile format/version/algorithm")
	}
	rawFiles, err := jsonArray(object, "files")
	if err != nil {
		return nil, err
	}
	sumfile := &Sumfile{Format: format, FormatVersion: version, Algorithm: algorithm, Coverage: coverage}
	seen := map[string]bool{}
	for _, raw := range rawFiles {
		entryMap, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("sumfile entry must be an object")
		}
		if err := exactJSONKeys(entryMap, "path", "sha256", "size", "type"); err != nil {
			return nil, err
		}
		path, err := jsonString(entryMap, "path")
		if err != nil {
			return nil, err
		}
		hash, err := jsonString(entryMap, "sha256")
		if err != nil {
			return nil, err
		}
		entryType, err := jsonString(entryMap, "type")
		if err != nil {
			return nil, err
		}
		sizeValue, ok := entryMap["size"].(json.Number)
		if !ok {
			return nil, fmt.Errorf("sumfile entry size must be an integer")
		}
		size, err := sizeValue.Int64()
		if err != nil || size < 0 {
			return nil, fmt.Errorf("sumfile entry size must be a non-negative integer")
		}
		if err := validateSubjectPath(path); err != nil {
			return nil, fmt.Errorf("sumfile: %w", err)
		}
		if path == SumfileName {
			return nil, fmt.Errorf("sumfile must not list itself")
		}
		if seen[path] {
			return nil, fmt.Errorf("duplicate sumfile path %q", path)
		}
		seen[path] = true
		if !isLowerSHA256Hex(hash) {
			return nil, fmt.Errorf("invalid sumfile sha256 for %q", path)
		}
		if entryType != "file" && entryType != "symlink" {
			return nil, fmt.Errorf("unsupported sumfile entry type %q for %q", entryType, path)
		}
		sumfile.Files = append(sumfile.Files, SumfileEntry{Path: path, SHA256: hash, Size: size, Type: entryType})
	}
	if !sort.SliceIsSorted(sumfile.Files, func(i, j int) bool { return sumfile.Files[i].Path < sumfile.Files[j].Path }) {
		return nil, fmt.Errorf("sumfile entries are not sorted by path")
	}
	return sumfile, nil
}

func VerifySumfileAgainstRecords(sumfile *Sumfile, records map[string]FileRecord, allowMissing bool) (missing []string, err error) {
	if sumfile == nil {
		return nil, fmt.Errorf("missing sumfile")
	}
	listed := map[string]bool{}
	for _, entry := range sumfile.Files {
		listed[entry.Path] = true
		record, ok := records[entry.Path]
		if !ok {
			if allowMissing {
				missing = append(missing, entry.Path)
				continue
			}
			return nil, fmt.Errorf("sumfile listed file %q is missing", entry.Path)
		}
		if record.Type != entry.Type {
			return nil, fmt.Errorf("type mismatch for %q: sumfile %q, actual %q", entry.Path, entry.Type, record.Type)
		}
		if record.Size != entry.Size {
			return nil, fmt.Errorf("size mismatch for %q: sumfile %d, actual %d", entry.Path, entry.Size, record.Size)
		}
		if !strings.EqualFold(record.SHA256, entry.SHA256) {
			return nil, fmt.Errorf("SHA-256 mismatch for %q: sumfile %s, actual %s", entry.Path, entry.SHA256, record.SHA256)
		}
	}
	for path := range records {
		if path == SumfileName {
			continue
		}
		if !listed[path] {
			return nil, fmt.Errorf("unlisted extra file %q in archive", path)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

func VerifySumfileDir(root string, allowMissing bool) (*Sumfile, []string, error) {
	data, err := os.ReadFile(filepath.Join(root, SumfileName))
	if err != nil {
		return nil, nil, err
	}
	sumfile, err := ParseSumfile(data)
	if err != nil {
		return nil, nil, err
	}
	records := map[string]FileRecord{}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == SumfileName {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if strings.HasPrefix(target, "/") || strings.ContainsRune(target, '\x00') || strings.Contains(target, `\`) {
				return fmt.Errorf("unsafe symlink target %q for %s", target, rel)
			}
			records[rel] = FileRecord{Path: rel, SHA256: sha256HexBytes([]byte(target)), Size: int64(len(target)), Type: "symlink"}
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular file %q in archive", rel)
		}
		hash, size, err := hashFileStreaming(p)
		if err != nil {
			return err
		}
		records[rel] = FileRecord{Path: rel, SHA256: hash, Size: size, Type: "file"}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	missing, err := VerifySumfileAgainstRecords(sumfile, records, allowMissing)
	if err != nil {
		return nil, nil, err
	}
	return sumfile, missing, nil
}
