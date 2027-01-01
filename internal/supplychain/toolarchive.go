/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"kod/internal/archiveutil"
)

// ToolArchiveMarkers describes Kod/tools metadata found by scanning archive
// entry names without extracting or trusting file contents.
type ToolArchiveMarkers struct {
	Root             string
	HasKodToolsRoot  bool
	HasKodZotRoot    bool
	HasToolsManifest bool
	HasZotManifest   bool
	HasSumfile       bool
	HasSBOM          bool
	HasInstall       bool
}

// ScanToolArchiveMarkers streams archive entry names and reports Kod markers.
// It does not extract files or parse package contents.
func ScanToolArchiveMarkers(archivePath string) (*ToolArchiveMarkers, error) {
	markers := &ToolArchiveMarkers{}
	names, err := archiveutil.List(context.Background(), archivePath)
	if err != nil {
		return nil, err
	}
	topDirs := map[string]bool{}
	hasRootFile := false
	for _, raw := range names {
		if strings.HasSuffix(raw, "/") {
			continue
		}
		clean, err := cleanArchivePath(raw)
		if err != nil {
			return nil, err
		}
		if clean == "" {
			continue
		}
		if idx := strings.Index(clean, "/"); idx > 0 {
			top := clean[:idx]
			topDirs[top] = true
			if strings.HasPrefix(top, "kod-tools-") {
				markers.HasKodToolsRoot = true
			}
			if strings.HasPrefix(top, "kod-zot-") {
				markers.HasKodZotRoot = true
			}
		} else {
			hasRootFile = true
		}
		base := path.Base(clean)
		switch base {
		case "kod-tools.yaml":
			markers.HasToolsManifest = true
		case "kod-zot.yaml":
			markers.HasZotManifest = true
		case SumfileName:
			markers.HasSumfile = true
		case "install.sh":
			markers.HasInstall = true
		}
		if strings.HasPrefix(clean, SBOMDir+"/") || strings.Contains(clean, "/"+SBOMDir+"/") {
			if strings.HasSuffix(clean, ".spdx.json") {
				markers.HasSBOM = true
			}
		}
	}
	if len(topDirs) > 1 && !hasRootFile {
		return nil, fmt.Errorf("archive contains multiple top-level directories")
	}
	if len(topDirs) == 1 && !hasRootFile {
		for root := range topDirs {
			markers.Root = root
		}
	}
	return markers, nil
}

// ToolArchiveInspection contains streamed records and metadata from a tools or
// Zot archive. Records are relative to Root when Root is non-empty.
type ToolArchiveInspection struct {
	Root         string
	Records      map[string]FileRecord
	Sumfile      []byte
	SBOMPath     string
	SBOM         []byte
	ManifestPath string
	Manifest     []byte
}

// InspectToolArchive streams a tools/Zot archive and records every regular
// file without extracting it. Symlinks and other non-regular entries are
// rejected.
func InspectToolArchive(archivePath string) (*ToolArchiveInspection, error) {
	type rawEntry struct {
		full string
		rec  FileRecord
		data []byte
	}
	var raw []rawEntry
	err := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		clean, err := cleanArchivePath(name)
		if err != nil {
			return err
		}
		if clean == "" {
			return nil
		}
		base := path.Base(clean)
		if base == "kod-tools.yaml" || base == "kod-zot.yaml" || base == SumfileName || (strings.HasSuffix(base, ".spdx.json") && (strings.HasPrefix(clean, SBOMDir+"/") || strings.Contains(clean, "/"+SBOMDir+"/"))) {
			data, err := io.ReadAll(io.LimitReader(reader, 16*1024*1024+1))
			if err != nil {
				return err
			}
			if len(data) > 16*1024*1024 {
				return fmt.Errorf("metadata entry %q is too large", clean)
			}
			raw = append(raw, rawEntry{full: clean, rec: FileRecord{Path: clean, SHA256: sha256HexBytes(data), Size: int64(len(data)), Type: "file"}, data: data})
			return nil
		}
		hash, size, err := hashReader(reader)
		if err != nil {
			return err
		}
		raw = append(raw, rawEntry{full: clean, rec: FileRecord{Path: clean, SHA256: hash, Size: size, Type: "file"}})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("archive has no regular files")
	}
	root := ""
	first := raw[0].full
	if idx := strings.Index(first, "/"); idx > 0 {
		candidate := first[:idx]
		all := true
		for _, entry := range raw {
			if !strings.HasPrefix(entry.full, candidate+"/") {
				all = false
				break
			}
		}
		if all {
			root = candidate
		}
	}
	inspection := &ToolArchiveInspection{Root: root, Records: map[string]FileRecord{}}
	for _, entry := range raw {
		rel := entry.full
		if root != "" {
			rel = strings.TrimPrefix(entry.full, root+"/")
		}
		if _, exists := inspection.Records[rel]; exists {
			return nil, fmt.Errorf("duplicate archive entry %q", rel)
		}
		entry.rec.Path = rel
		inspection.Records[rel] = entry.rec
		switch rel {
		case SumfileName:
			inspection.Sumfile = entry.data
		case "kod-tools.yaml", "kod-zot.yaml":
			if inspection.ManifestPath == "" {
				inspection.ManifestPath = rel
				inspection.Manifest = entry.data
			}
		default:
			if strings.HasPrefix(rel, SBOMDir+"/") && strings.HasSuffix(rel, ".spdx.json") && inspection.SBOMPath == "" {
				inspection.SBOMPath = rel
				inspection.SBOM = entry.data
			}
		}
	}
	return inspection, nil
}
