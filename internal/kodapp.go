/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"kod/types"

	"github.com/ulikunitz/xz"
	"gopkg.in/yaml.v3"
)

const maximumKodAppManifestSize = 1024 * 1024

var kodAppDigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// KodAppTopFolder returns the archive top-level folder name for a legacy manifest.
func KodAppTopFolder(manifest types.KodAppManifest) string {
	return KodAppTopFolderFor(manifest.Package.Name, manifest.Package.Version)
}

// KodAppTopFolderFor returns the archive top-level folder name for a package identity.
func KodAppTopFolderFor(name, version string) string {
	return "kod-app-" + name + "-" + version
}

// ExtractedKodApp is the validated result of unpacking a .kodapp archive.
type ExtractedKodApp struct {
	RootFolder string
	Metadata   types.KodAppMetadata
	Package    types.Package
	Local      types.KodPackageLocal
	Legacy     bool
}

func validKodAppPathSegment(value string) bool {
	if value == "" || strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return false
	}
	return true
}

// ValidateKodAppManifest validates the versioned .kodapp manifest before use.
func ValidateKodAppManifest(manifest *types.KodAppManifest) error {
	if manifest == nil {
		return fmt.Errorf("kod-app manifest is nil")
	}
	if manifest.Format != types.KodAppFormat {
		return fmt.Errorf("unsupported kod-app format %q", manifest.Format)
	}
	if manifest.FormatVersion != types.KodAppFormatVersion {
		return fmt.Errorf("unsupported kod-app formatVersion %q", manifest.FormatVersion)
	}
	if strings.TrimSpace(manifest.Created) == "" {
		return fmt.Errorf("kod-app manifest is missing created timestamp")
	}
	if !validKodAppPathSegment(manifest.Package.Name) || !validKodAppPathSegment(manifest.Package.Version) {
		return fmt.Errorf("kod-app package name or version is not a safe path segment")
	}
	if strings.TrimSpace(manifest.Package.Type) == "" {
		return fmt.Errorf("kod-app manifest is missing package.type")
	}
	if strings.TrimSpace(manifest.Package.FormatVersion) == "" {
		return fmt.Errorf("kod-app manifest is missing package.formatVersion")
	}
	if !kodAppDigestPattern.MatchString(manifest.Package.SHA256) {
		return fmt.Errorf("kod-app manifest has invalid package.sha256 %q", manifest.Package.SHA256)
	}
	host := strings.TrimSpace(manifest.Registry.Host)
	if host == "" || strings.Contains(host, "://") || strings.ContainsAny(host, "@/\\") {
		return fmt.Errorf("kod-app manifest has invalid registry.host %q", manifest.Registry.Host)
	}
	project := strings.TrimSpace(manifest.Registry.Project)
	if project == "" || strings.HasPrefix(project, "/") || strings.HasSuffix(project, "/") || strings.Contains(project, "..") || strings.Contains(project, `\`) {
		return fmt.Errorf("kod-app manifest has invalid registry.project %q", manifest.Registry.Project)
	}
	if manifest.Values.File != "kod-values.yaml" {
		return fmt.Errorf("kod-app manifest has unsupported values.file %q", manifest.Values.File)
	}
	for idx, mapping := range manifest.Containers {
		if strings.TrimSpace(mapping.Original.Repository) == "" || strings.TrimSpace(mapping.Original.Tag) == "" {
			return fmt.Errorf("kod-app container %d has incomplete original reference", idx+1)
		}
		if strings.TrimSpace(mapping.Populated.Registry) == "" || strings.TrimSpace(mapping.Populated.Repository) == "" || strings.TrimSpace(mapping.Populated.Tag) == "" {
			return fmt.Errorf("kod-app container %d has incomplete populated reference", idx+1)
		}
		if strings.Contains(mapping.Populated.Registry, "://") || strings.ContainsAny(mapping.Populated.Registry, "@/\\") {
			return fmt.Errorf("kod-app container %d has invalid populated registry %q", idx+1, mapping.Populated.Registry)
		}
	}
	return nil
}

// KodpkgFormatVersion returns the source .kodpkg format version, defaulting as the OCI reader does.
func KodpkgFormatVersion(packagePath string) (string, error) {
	meta, _, err := readKodpkgMetadata(packagePath)
	if err != nil {
		return "", err
	}
	return meta.FormatVersion, nil
}

// KodAppFileSHA256 returns the sha256 digest of a file for provenance metadata.
func KodAppFileSHA256(path string) (string, error) {
	digest, _, err := sha256File(path)
	return digest, err
}

func validateKodAppTarEntry(name string, typeflag byte) error {
	if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return fmt.Errorf("unsafe tar entry name %q in .kodapp", name)
	}
	switch typeflag {
	case tar.TypeDir, tar.TypeReg, tar.TypeRegA, tar.TypeSymlink:
		return nil
	default:
		return fmt.Errorf("unsupported tar entry type %q for %q in .kodapp", typeflag, name)
	}
}

func validateKodAppSymlink(entryName, target string) error {
	if target == "" || filepath.IsAbs(target) || strings.HasPrefix(target, "/") {
		return fmt.Errorf("unsafe symlink target %q for %q in .kodapp", target, entryName)
	}
	topParts := strings.SplitN(entryName, "/", 2)
	if len(topParts) == 0 || topParts[0] == "" {
		return fmt.Errorf("unsafe symlink entry name %q in .kodapp", entryName)
	}
	clean := filepath.Clean(filepath.Join(filepath.Dir(entryName), target))
	topFolder := topParts[0]
	if clean != topFolder && !strings.HasPrefix(clean, topFolder+string(filepath.Separator)) {
		return fmt.Errorf("symlink target %q escapes app folder for %q", target, entryName)
	}
	return nil
}

// ArchiveKodApp creates a deterministic xz-compressed tar archive from an app directory.
// The directory's base name is used as the archive's single top-level folder.
func ArchiveKodApp(appDir, outputPath string) error {
	absAppDir, err := filepath.Abs(appDir)
	if err != nil {
		return fmt.Errorf("failed to resolve app directory: %w", err)
	}
	info, err := os.Stat(absAppDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("app directory %q does not exist or is not a directory", appDir)
	}
	topName := filepath.Base(absAppDir)
	if !strings.HasPrefix(topName, "kod-app-") || !validKodAppPathSegment(topName) {
		return fmt.Errorf("app directory base name %q is not a valid kod-app folder", topName)
	}
	if strings.TrimSpace(outputPath) == "" {
		return fmt.Errorf("output .kodapp path is required")
	}
	absOutputPath, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("failed to resolve output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absOutputPath), 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	tempFile, err := os.CreateTemp(filepath.Dir(absOutputPath), ".kodapp-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary .kodapp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	xzWriter, err := xz.NewWriter(tempFile)
	if err != nil {
		tempFile.Close()
		return fmt.Errorf("failed to create xz writer: %w", err)
	}
	tarWriter := tar.NewWriter(xzWriter)

	type entry struct {
		absPath string
		relPath string
		info    os.FileInfo
	}
	entries := []entry{}
	err = filepath.Walk(absAppDir, func(path string, fileInfo os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == absAppDir {
			return nil
		}
		rel, err := filepath.Rel(absAppDir, path)
		if err != nil {
			return err
		}
		entries = append(entries, entry{absPath: path, relPath: filepath.ToSlash(rel), info: fileInfo})
		return nil
	})
	if err != nil {
		tarWriter.Close()
		xzWriter.Close()
		tempFile.Close()
		return fmt.Errorf("failed to walk app directory: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].relPath < entries[j].relPath })

	// Write top-level directory entry first.
	if err := tarWriter.WriteHeader(&tar.Header{Name: topName + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
		tarWriter.Close()
		xzWriter.Close()
		tempFile.Close()
		return err
	}
	for _, item := range entries {
		name := topName + "/" + item.relPath
		linkTarget := ""
		if item.info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(item.absPath)
			if err != nil {
				tarWriter.Close()
				xzWriter.Close()
				tempFile.Close()
				return fmt.Errorf("failed to read symlink %s: %w", item.absPath, err)
			}
			if err := validateKodAppSymlink(name, target); err != nil {
				tarWriter.Close()
				xzWriter.Close()
				tempFile.Close()
				return err
			}
			linkTarget = filepath.ToSlash(target)
		}
		header, err := tar.FileInfoHeader(item.info, linkTarget)
		if err != nil {
			tarWriter.Close()
			xzWriter.Close()
			tempFile.Close()
			return fmt.Errorf("failed to create tar header for %s: %w", item.relPath, err)
		}
		header.Name = name
		if item.info.IsDir() {
			header.Name += "/"
		}
		if header.Typeflag == tar.TypeSymlink {
			header.Size = 0
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			tarWriter.Close()
			xzWriter.Close()
			tempFile.Close()
			return err
		}
		if item.info.Mode().IsRegular() {
			file, err := os.Open(item.absPath)
			if err != nil {
				tarWriter.Close()
				xzWriter.Close()
				tempFile.Close()
				return err
			}
			_, copyErr := io.Copy(tarWriter, file)
			file.Close()
			if copyErr != nil {
				tarWriter.Close()
				xzWriter.Close()
				tempFile.Close()
				return copyErr
			}
		}
	}
	if err := tarWriter.Close(); err != nil {
		xzWriter.Close()
		tempFile.Close()
		return err
	}
	if err := xzWriter.Close(); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempPath, 0o644); err != nil {
		return err
	}
	if err := replaceFile(tempPath, absOutputPath); err != nil {
		return fmt.Errorf("failed to write %q: %w", absOutputPath, err)
	}
	return nil
}

// ExtractKodApp validates and extracts a .kodapp archive into targetDir.
// targetDir must be an empty/new directory; the returned record contains the
// minimal metadata, kernel package, local overlay and root folder.
func ExtractKodApp(kodappPath, targetDir string) (ExtractedKodApp, error) {
	var result ExtractedKodApp
	absInput, err := filepath.Abs(kodappPath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve .kodapp path: %w", err)
	}
	inputStat, err := os.Stat(absInput)
	if err != nil {
		return result, fmt.Errorf(".kodapp file %q does not exist: %w", kodappPath, err)
	}
	if !inputStat.Mode().IsRegular() {
		return result, fmt.Errorf(".kodapp path %q is not a regular file", kodappPath)
	}
	if strings.TrimSpace(targetDir) == "" {
		return result, fmt.Errorf("extraction target directory is required")
	}
	absTargetDir, err := filepath.Abs(targetDir)
	if err != nil {
		return result, err
	}
	if err := os.MkdirAll(absTargetDir, 0o755); err != nil {
		return result, err
	}
	existing, err := os.ReadDir(absTargetDir)
	if err == nil && len(existing) > 0 {
		return result, fmt.Errorf("extraction target directory %q is not empty", targetDir)
	}

	openArchive := func() (io.ReadCloser, *tar.Reader, error) {
		file, err := os.Open(absInput)
		if err != nil {
			return nil, nil, err
		}
		reader, err := xz.NewReader(file)
		if err != nil {
			file.Close()
			return nil, nil, fmt.Errorf("failed to read .kodapp xz stream: %w", err)
		}
		return file, tar.NewReader(reader), nil
	}

	const maximumPackageMetadataSize = 16 * 1024 * 1024
	file, tr, err := openArchive()
	if err != nil {
		return result, err
	}
	seen := map[string]bool{}
	topLevels := map[string]bool{}
	var appBytes, packageBytes, localBytes []byte
	entryCount := 0
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			file.Close()
			return result, fmt.Errorf("failed to read .kodapp archive: %w", nextErr)
		}
		entryCount++
		if err := validateKodAppTarEntry(header.Name, header.Typeflag); err != nil {
			file.Close()
			return result, err
		}
		if seen[header.Name] {
			file.Close()
			return result, fmt.Errorf("duplicate tar entry %q in .kodapp", header.Name)
		}
		seen[header.Name] = true
		trimmed := strings.TrimSuffix(header.Name, "/")
		parts := strings.Split(trimmed, "/")
		if len(parts) == 0 || !validKodAppPathSegment(parts[0]) {
			file.Close()
			return result, fmt.Errorf("invalid top-level entry %q in .kodapp", header.Name)
		}
		topLevels[parts[0]] = true
		if header.Typeflag == tar.TypeSymlink {
			if err := validateKodAppSymlink(header.Name, header.Linkname); err != nil {
				file.Close()
				return result, err
			}
		}
		if header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA {
			if len(parts) == 2 {
				switch parts[1] {
				case "kod-app.yaml", "kod-package.yaml", "kod-package-local.yaml":
					limit := int64(maximumPackageMetadataSize)
					if parts[1] == "kod-app.yaml" {
						limit = maximumKodAppManifestSize
					}
					if header.Size > limit {
						file.Close()
						return result, fmt.Errorf("%s is too large", parts[1])
					}
					data, readErr := io.ReadAll(io.LimitReader(tr, header.Size))
					if readErr != nil {
						file.Close()
						return result, readErr
					}
					switch parts[1] {
					case "kod-app.yaml":
						appBytes = data
					case "kod-package.yaml":
						packageBytes = data
					case "kod-package-local.yaml":
						localBytes = data
					}
				}
			}
		}
	}
	file.Close()
	if entryCount == 0 {
		return result, fmt.Errorf(".kodapp archive is empty")
	}
	if appBytes == nil {
		return result, fmt.Errorf("kod-app.yaml is missing from .kodapp")
	}
	if packageBytes == nil {
		return result, fmt.Errorf("kod-package.yaml is missing from .kodapp")
	}
	pkg := types.Package{}
	if err := yaml.Unmarshal(packageBytes, &pkg); err != nil {
		return result, fmt.Errorf("invalid kod-package.yaml: %w", err)
	}
	NormalisePackageMetadata(&pkg)
	if err := ValidatePackageMetadata(&pkg); err != nil {
		return result, err
	}
	expectedTop := KodAppTopFolderFor(pkg.Name, pkg.Version)
	if len(topLevels) != 1 || !topLevels[expectedTop] {
		return result, fmt.Errorf(".kodapp must contain a single top-level folder %q", expectedTop)
	}
	rawApp := map[string]interface{}{}
	if err := yaml.Unmarshal(appBytes, &rawApp); err != nil {
		return result, fmt.Errorf("invalid kod-app.yaml: %w", err)
	}
	legacyMode := false
	if _, exists := rawApp["containers"]; exists {
		legacyMode = true
	}
	if rawPackage, ok := rawApp["package"].(map[string]interface{}); ok {
		if _, exists := rawPackage["name"]; exists {
			legacyMode = true
		}
	}
	var metadata types.KodAppMetadata
	var local types.KodPackageLocal
	if legacyMode {
		legacyManifest := types.KodAppManifest{}
		if err := yaml.Unmarshal(appBytes, &legacyManifest); err != nil {
			return result, fmt.Errorf("invalid legacy kod-app.yaml: %w", err)
		}
		NormaliseKodAppManifest(&legacyManifest)
		if err := ValidateKodAppManifest(&legacyManifest); err != nil {
			return result, err
		}
		if legacyManifest.Package.Name != pkg.Name || legacyManifest.Package.Version != pkg.Version {
			return result, fmt.Errorf("legacy kod-app.yaml package identity does not match kod-package.yaml")
		}
		metadata = types.KodAppMetadata{
			Format:        types.KodAppFormat,
			FormatVersion: types.KodAppFormatVersion,
			Arch:          pkg.Arch,
			Created:       legacyManifest.Created,
			Creator:       legacyManifest.Creator,
			Package: types.KodAppMetadataPackage{
				Filename:      legacyManifest.Package.Filename,
				FormatVersion: pkg.FormatVersion,
				SHA256:        legacyManifest.Package.SHA256,
			},
			Registry: legacyManifest.Registry,
			Values:   legacyManifest.Values,
		}
		if err := ValidateKodAppMetadataAgainstPackage(&metadata, &pkg); err != nil {
			return result, err
		}
		derivedLocal, err := deriveLegacyKodPackageLocal(pkg, legacyManifest)
		if err != nil {
			return result, err
		}
		local = derivedLocal
	} else {
		if err := yaml.Unmarshal(appBytes, &metadata); err != nil {
			return result, fmt.Errorf("invalid kod-app.yaml: %w", err)
		}
		if localBytes == nil {
			return result, fmt.Errorf("kod-package-local.yaml is missing from .kodapp")
		}
		if err := yaml.Unmarshal(localBytes, &local); err != nil {
			return result, fmt.Errorf("invalid kod-package-local.yaml: %w", err)
		}
		if err := ValidateKodAppMetadataAgainstPackage(&metadata, &pkg); err != nil {
			return result, err
		}
		if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err != nil {
			return result, err
		}
	}
	required := []string{
		expectedTop + "/kod-app.yaml",
		expectedTop + "/kod-values.yaml",
		expectedTop + "/kod-package.yaml",
		expectedTop + "/charts/",
	}
	if pkg.Type == "helmfile" && pkg.Helmfile != nil {
		for _, chart := range pkg.Helmfile.Charts {
			required = append(required, expectedTop+"/charts/"+chart.Key+"/")
		}
		if strings.TrimSpace(pkg.Helmfile.File) != "" {
			required = append(required, expectedTop+"/"+strings.TrimSpace(pkg.Helmfile.File))
		}
	} else {
		required = append(required, expectedTop+"/charts/"+pkg.Name+"-"+pkg.Version)
	}
	if !legacyMode {
		required = append(required, expectedTop+"/kod-package-local.yaml")
	}
	for _, req := range required {
		trimmedReq := strings.TrimSuffix(req, "/")
		if !seen[req] && !seen[trimmedReq] && !seen[trimmedReq+"/"] {
			return result, fmt.Errorf(".kodapp is missing required entry %q", req)
		}
	}

	file, tr, err = openArchive()
	if err != nil {
		return result, err
	}
	defer file.Close()
	appRoot := filepath.Join(absTargetDir, expectedTop)
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return result, fmt.Errorf("failed to extract .kodapp archive: %w", nextErr)
		}
		destPath := filepath.Join(absTargetDir, filepath.FromSlash(header.Name))
		if destPath != absTargetDir && !strings.HasPrefix(destPath, absTargetDir+string(filepath.Separator)) {
			return result, fmt.Errorf(".tar entry %q escapes extraction directory", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return result, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return result, err
			}
			mode := os.FileMode(header.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return result, err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return result, copyErr
			}
			if closeErr != nil {
				return result, closeErr
			}
		case tar.TypeSymlink:
			if err := validateKodAppSymlink(header.Name, header.Linkname); err != nil {
				return result, err
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return result, err
			}
			if err := os.Symlink(filepath.FromSlash(header.Linkname), destPath); err != nil {
				return result, err
			}
		}
	}
	if _, err := os.Stat(appRoot); err != nil {
		return result, fmt.Errorf("extracted .kodapp root folder missing: %w", err)
	}
	result = ExtractedKodApp{RootFolder: appRoot, Metadata: metadata, Package: pkg, Local: local, Legacy: legacyMode}
	return result, nil
}

func deriveLegacyKodPackageLocal(pkg types.Package, legacy types.KodAppManifest) (types.KodPackageLocal, error) {
	local := types.KodPackageLocal{
		Format:        types.KodPackageLocalFormat,
		FormatVersion: types.KodPackageLocalFormatVersion,
		Arch:          pkg.Arch,
		Type:          pkg.Type,
		Name:          pkg.Name,
		Version:       pkg.Version,
		Sources:       append([]string(nil), pkg.Sources...),
		Containers:    make([]types.KodPackageLocalContainer, len(pkg.Containers)),
	}
	used := make([]bool, len(legacy.Containers))
	for idx, ctr := range pkg.Containers {
		found := false
		for midx, mapping := range legacy.Containers {
			if used[midx] {
				continue
			}
			original := types.ContainerImage{Registry: mapping.Original.Registry, Repository: mapping.Original.Repository, Tag: mapping.Original.Tag, Digest: mapping.Original.Digest}
			if containerImageKey(original) == containerImageKey(ctr) {
				local.Containers[idx] = types.KodPackageLocalContainer{
					Registry:         ctr.Registry,
					Repository:       ctr.Repository,
					Tag:              ctr.Tag,
					Digest:           ctr.Digest,
					RequestedTag:     ctr.RequestedTag,
					AliasTag:         ctr.AliasTag,
					AliasCandidates:  append([]string(nil), ctr.AliasCandidates...),
					LatestResolution: ctr.LatestResolution,
					Local:            mapping.Populated,
				}
				used[midx] = true
				found = true
				break
			}
		}
		if !found {
			return local, fmt.Errorf("legacy kod-app.yaml has no mapping for container %d (%s)", idx+1, ctr.Repository)
		}
	}
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err != nil {
		return local, err
	}
	return local, nil
}

// HashBytes returns a sha256 digest string for tests and validation helpers.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CopyDirectoryTree copies a directory tree preserving symlinks and file modes.
func CopyDirectoryTree(srcDir, dstDir string) error {
	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return err
	}
	absDst, err := filepath.Abs(dstDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDst, 0o755); err != nil {
		return err
	}
	return filepath.Walk(absSrc, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == absSrc {
			return nil
		}
		rel, err := filepath.Rel(absSrc, path)
		if err != nil {
			return err
		}
		targetPath := filepath.Join(absDst, rel)
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}
			return os.Symlink(linkTarget, targetPath)
		case info.IsDir():
			return os.MkdirAll(targetPath, 0o755)
		case info.Mode().IsRegular():
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, in)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		default:
			return fmt.Errorf("unsupported file type in chart tree: %s", path)
		}
	})
}
