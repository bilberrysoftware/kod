/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"kod/internal/archiveutil"
	"kod/types"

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

// ArchiveKodApp creates an xz-compressed tar archive from an app directory
// using external tar. The directory's base name is the single top-level folder.
// Only regular files and directories are accepted; symlinks and other
// non-regular entries are rejected.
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
	if err := archiveutil.NormaliseExtractedTree(absAppDir); err != nil {
		return fmt.Errorf("validating app directory: %w", err)
	}
	if err := archiveutil.SetTreeMtime(absAppDir, archiveutil.FixedMtime()); err != nil {
		return fmt.Errorf("normalising app directory timestamps: %w", err)
	}
	if err := archiveutil.Create(context.Background(), absOutputPath, filepath.Dir(absAppDir), topName, "tar.xz"); err != nil {
		return fmt.Errorf("creating .kodapp archive: %w", err)
	}
	return nil
}

// ExtractKodApp validates and extracts a .kodapp archive into targetDir using
// external tar and a private staging directory. Only regular files and
// directories are accepted; symlinks and non-regular entries are rejected.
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
	stageDir, err := os.MkdirTemp("", "kod-extract-kodapp-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stageDir)
	entries, err := archiveutil.ExtractValidated(context.Background(), absInput, stageDir)
	if err != nil {
		return result, fmt.Errorf("validating .kodapp archive: %w", err)
	}
	if err := archiveutil.NormaliseExtractedTree(stageDir); err != nil {
		return result, fmt.Errorf("validating extracted .kodapp tree: %w", err)
	}
	if len(entries) == 0 {
		return result, fmt.Errorf(".kodapp archive is empty")
	}
	seen := map[string]bool{}
	topLevels := map[string]bool{}
	for _, entry := range entries {
		seen[entry.Name] = true
		parts := strings.Split(entry.Name, "/")
		if len(parts) == 0 || !validKodAppPathSegment(parts[0]) {
			return result, fmt.Errorf("invalid top-level entry %q in .kodapp", entry.Name)
		}
		topLevels[parts[0]] = true
	}
	if len(topLevels) != 1 {
		return result, fmt.Errorf(".kodapp must contain a single top-level folder")
	}
	topName := ""
	for name := range topLevels {
		topName = name
	}
	const maximumPackageMetadataSize = 16 * 1024 * 1024
	readLimited := func(rel string, limit int64) ([]byte, error) {
		full := filepath.Join(stageDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", rel)
		}
		if info.Size() > limit {
			return nil, fmt.Errorf("%s is too large", rel)
		}
		return os.ReadFile(full)
	}
	appBytes, err := readLimited(topName+"/kod-app.yaml", maximumKodAppManifestSize)
	if err != nil {
		return result, err
	}
	if appBytes == nil {
		return result, fmt.Errorf("kod-app.yaml is missing from .kodapp")
	}
	packageBytes, err := readLimited(topName+"/kod-package.yaml", maximumPackageMetadataSize)
	if err != nil {
		return result, err
	}
	if packageBytes == nil {
		return result, fmt.Errorf("kod-package.yaml is missing from .kodapp")
	}
	localBytes, err := readLimited(topName+"/kod-package-local.yaml", maximumPackageMetadataSize)
	if err != nil {
		return result, err
	}
	pkg := types.Package{}
	if err := yaml.Unmarshal(packageBytes, &pkg); err != nil {
		return result, fmt.Errorf("invalid kod-package.yaml: %w", err)
	}
	NormalisePackageMetadata(&pkg)
	if err := ValidatePackageMetadata(&pkg); err != nil {
		return result, err
	}
	if _, err := ParseKodOCiCharts(filepath.Join(stageDir, topName, types.KodOCiChartsFileName), &pkg); err != nil {
		return result, fmt.Errorf("invalid .kodapp OCI chart metadata: %w", err)
	}
	expectedTop := KodAppTopFolderFor(pkg.Name, pkg.Version)
	if topName != expectedTop {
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
		if !seen[trimmedReq] && !seen[req] {
			if _, statErr := os.Stat(filepath.Join(stageDir, filepath.FromSlash(trimmedReq))); statErr != nil {
				return result, fmt.Errorf(".kodapp is missing required entry %q", req)
			}
		}
	}
	if err := copyToolsTree(stageDir, absTargetDir); err != nil {
		return result, fmt.Errorf("copying extracted .kodapp: %w", err)
	}
	appRoot := filepath.Join(absTargetDir, expectedTop)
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
					ImageFormat:      ctr.ImageFormat,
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
