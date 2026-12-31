/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"embed"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"kod/types"

	"gopkg.in/yaml.v3"
)

const (
	ToolsFormatTarGz = "tar.gz"
	ToolsFormatTgz   = "tgz"
	ToolsFormatTarXz = "tar.xz"
	ToolsFormatZip   = "zip"

	toolsManifestName = "kod-tools.yaml"
	toolsInstallName  = "install.sh"
	toolsBinDir       = "bin"
	toolsLicenceDir   = "licences"
)

//go:embed toollicences/*.txt
var toolsLicenceFS embed.FS

var toolsSupportedPlatforms = []string{"linux-amd64", "linux-arm64", "darwin-arm64"}

var toolsRequiredOrder = []string{"skopeo", "helm", "helmfile", "kubectl", "oras", "kod"}

var toolsKnownVersions = map[string]string{
	"helm":     "v3.22.2",
	"helmfile": "v1.10.0",
	"kubectl":  "v1.38.0",
	"oras":     "v1.5.0",
	"skopeo":   "unknown",
	"kod":      "unknown",
}

var toolsKnownLicences = map[string]string{
	"skopeo":   "Apache-2.0",
	"helm":     "Apache-2.0",
	"helmfile": "MIT",
	"kubectl":  "Apache-2.0",
	"oras":     "Apache-2.0",
	"kod":      "Apache-2.0",
}

// ToolsPackageOptions controls tools archive creation. Fetch, LookPath,
// SelfExecutable and VersionProbe are injectable for hermetic tests.
type ToolsPackageOptions struct {
	OS             string
	Arch           string
	Local          bool
	Extras         []string
	KodVersion     string
	Format         string
	Output         string
	Fetch          func(ctx context.Context, url string) ([]byte, error)
	LookPath       func(string) (string, error)
	SelfExecutable func() (string, error)
	VersionProbe   func(path, name string) string
	ResolveLatest  func(ctx context.Context, name string) (string, error)
	ValidateBinary func(data []byte, osName, archName string) error
}

// ToolsPackageResult describes a created tools archive.
type ToolsPackageResult struct {
	OutputPath string
	RootName   string
	Manifest   types.ToolsManifest
}

type toolsAsset struct {
	downloadURL  string
	checksumURL  string
	licenceURL   string
	archive      bool
	binaryInPath string
}

func SupportedToolsPlatforms() []string {
	out := append([]string(nil), toolsSupportedPlatforms...)
	return out
}

func NormalizeToolsPlatform(osName, archName string) (string, string, error) {
	osNorm := strings.ToLower(strings.TrimSpace(osName))
	archNorm := strings.ToLower(strings.TrimSpace(archName))
	if osNorm == "" || archNorm == "" {
		return "", "", fmt.Errorf("platform OS and architecture must not be empty")
	}
	platform := osNorm + "-" + archNorm
	for _, supported := range toolsSupportedPlatforms {
		if platform == supported {
			return osNorm, archNorm, nil
		}
	}
	return "", "", fmt.Errorf("unsupported tools platform %q (supported: %s)", platform, strings.Join(toolsSupportedPlatforms, ", "))
}

func NormalizeToolsFormat(value string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(value))
	if format == "" {
		return ToolsFormatTarXz, nil
	}
	switch format {
	case ToolsFormatTarGz, ToolsFormatTgz, ToolsFormatTarXz, ToolsFormatZip:
		return format, nil
	default:
		return "", fmt.Errorf("unsupported tools archive format %q (supported: tar.gz, tgz, tar.xz, zip)", value)
	}
}

func toolsAssetFor(name, osName, archName, version string) (toolsAsset, error) {
	platform := osName + "-" + archName
	underscorePlatform := osName + "_" + archName
	switch name {
	case "helm":
		base := fmt.Sprintf("https://get.helm.sh/helm-%s-%s.tar.gz", version, platform)
		return toolsAsset{
			downloadURL:  base,
			checksumURL:  base + ".sha256sum",
			archive:      true,
			binaryInPath: platform + "/helm",
		}, nil
	case "helmfile":
		file := fmt.Sprintf("helmfile_%s_%s.tar.gz", strings.TrimPrefix(version, "v"), underscorePlatform)
		base := fmt.Sprintf("https://github.com/helmfile/helmfile/releases/download/%s/%s", version, file)
		return toolsAsset{
			downloadURL: base,
			checksumURL: fmt.Sprintf("https://github.com/helmfile/helmfile/releases/download/%s/helmfile_%s_checksums.txt", version, strings.TrimPrefix(version, "v")),
			archive:     true,
		}, nil
	case "kubectl":
		base := fmt.Sprintf("https://dl.k8s.io/release/%s/bin/%s/%s/kubectl", version, osName, archName)
		return toolsAsset{
			downloadURL: base,
			checksumURL: base + ".sha256",
			licenceURL:  fmt.Sprintf("https://raw.githubusercontent.com/kubernetes/kubernetes/%s/LICENSE", version),
			archive:     false,
		}, nil
	case "oras":
		file := fmt.Sprintf("oras_%s_%s.tar.gz", strings.TrimPrefix(version, "v"), underscorePlatform)
		base := fmt.Sprintf("https://github.com/oras-project/oras/releases/download/%s/%s", version, file)
		return toolsAsset{
			downloadURL: base,
			checksumURL: fmt.Sprintf("https://github.com/oras-project/oras/releases/download/%s/oras_%s_checksums.txt", version, strings.TrimPrefix(version, "v")),
			archive:     true,
		}, nil
	default:
		return toolsAsset{}, fmt.Errorf("no download asset is defined for %q", name)
	}
}

func PackageTools(ctx context.Context, opts ToolsPackageOptions) (*ToolsPackageResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.OS == "" {
		opts.OS = runtime.GOOS
	}
	if opts.Arch == "" {
		opts.Arch = runtime.GOARCH
	}
	osName, archName, err := NormalizeToolsPlatform(opts.OS, opts.Arch)
	if err != nil {
		return nil, err
	}
	format, err := NormalizeToolsFormat(opts.Format)
	if err != nil {
		return nil, err
	}
	if opts.KodVersion == "" {
		opts.KodVersion = "v0.0.0"
	}
	if opts.Fetch == nil {
		opts.Fetch = defaultToolsFetch
	}
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.SelfExecutable == nil {
		opts.SelfExecutable = func() (string, error) {
			exe, err := os.Executable()
			if err != nil {
				return "", err
			}
			return filepath.EvalSymlinks(exe)
		}
	}
	if opts.VersionProbe == nil {
		opts.VersionProbe = probeToolVersion
	}
	if opts.ResolveLatest == nil {
		opts.ResolveLatest = func(ctx context.Context, name string) (string, error) {
			return defaultResolveLatestToolsVersion(ctx, name, opts.Fetch)
		}
	}
	if opts.ValidateBinary == nil {
		opts.ValidateBinary = validateToolsBinaryPlatform
	}

	rootName := fmt.Sprintf("kod-tools-%s-%s-%s", sanitiseToolsVersion(opts.KodVersion), osName, archName)
	outputPath := opts.Output
	if outputPath == "" {
		outputPath = "./" + rootName + "." + format
	}
	if info, statErr := os.Stat(outputPath); statErr == nil && info.IsDir() {
		return nil, fmt.Errorf("output path %q is a directory; provide a file path", outputPath)
	}

	stageParent, err := os.MkdirTemp("", "kod-package-tools-")
	if err != nil {
		return nil, fmt.Errorf("creating staging directory: %w", err)
	}
	defer os.RemoveAll(stageParent)
	stageRoot := filepath.Join(stageParent, rootName)
	for _, dir := range []string{filepath.Join(stageRoot, toolsBinDir), filepath.Join(stageRoot, toolsLicenceDir)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("creating staging layout: %w", err)
		}
	}

	canProbe := osName == runtime.GOOS && archName == runtime.GOARCH
	usedNames := map[string]bool{}
	var manifestTools []types.ToolsManifestTool

	for _, name := range toolsRequiredOrder {
		entry, err := stageRequiredToolsEntry(ctx, opts, osName, archName, name, stageRoot, canProbe)
		if err != nil {
			return nil, err
		}
		if usedNames[entry.Name] {
			return nil, fmt.Errorf("duplicate tool name %q", entry.Name)
		}
		usedNames[entry.Name] = true
		manifestTools = append(manifestTools, entry)
	}

	for _, extra := range opts.Extras {
		entry, err := stageToolsExtra(opts, extra, stageRoot, canProbe, usedNames)
		if err != nil {
			return nil, err
		}
		usedNames[entry.Name] = true
		manifestTools = append(manifestTools, entry)
	}

	manifest := types.ToolsManifest{
		Format:        types.KodToolsFormat,
		FormatVersion: types.KodToolsFormatVersion,
		Platform:      types.ToolsPlatform{OS: osName, Arch: archName},
		Tools:         manifestTools,
	}
	manifest.Licences = buildToolsLicences(manifestTools)

	installScript := renderToolsInstallScript(osName, archName, manifestTools)
	if err := os.WriteFile(filepath.Join(stageRoot, toolsInstallName), []byte(installScript), 0o755); err != nil {
		return nil, fmt.Errorf("writing install.sh: %w", err)
	}
	manifestBytes, err := yaml.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encoding tools manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stageRoot, toolsManifestName), manifestBytes, 0o644); err != nil {
		return nil, fmt.Errorf("writing tools manifest: %w", err)
	}

	if err := writeToolsArchive(ctx, stageRoot, rootName, outputPath, format); err != nil {
		return nil, err
	}
	return &ToolsPackageResult{OutputPath: outputPath, RootName: rootName, Manifest: manifest}, nil
}

func stageRequiredToolsEntry(ctx context.Context, opts ToolsPackageOptions, osName, archName, name, stageRoot string, canProbe bool) (types.ToolsManifestTool, error) {
	knownLicence := toolsKnownLicences[name]
	if name == "kod" {
		if canProbe {
			src, err := opts.SelfExecutable()
			if err != nil {
				return types.ToolsManifestTool{}, fmt.Errorf("resolving current kod executable: %w", err)
			}
			return stageLocalToolsBinary(opts, osName, archName, name, src, "self", opts.KodVersion, knownLicence, stageRoot, nil)
		}
		src, err := opts.LookPath("kod")
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("target platform %s-%s differs from the running kod; provide a target kod binary on PATH: %w", osName, archName, err)
		}
		version := opts.VersionProbe(src, name)
		if version == "" || version == "unknown" {
			return types.ToolsManifestTool{}, fmt.Errorf("cannot determine the version of local kod at %s for target platform %s-%s; run package-tools on the target platform or ensure the binary can be executed", src, osName, archName)
		}
		warning := fmt.Sprintf("resolved kod from local PATH because target platform %s-%s differs from the running kod", osName, archName)
		return stageLocalToolsBinary(opts, osName, archName, name, src, "local", version, knownLicence, stageRoot, []string{warning})
	}
	if name == "skopeo" || opts.Local {
		src, err := opts.LookPath(name)
		if err != nil {
			if opts.Local {
				return types.ToolsManifestTool{}, fmt.Errorf("required tool %q was not found on PATH in --local mode: %w", name, err)
			}
			return types.ToolsManifestTool{}, fmt.Errorf("required tool %q was not found on PATH: %w", name, err)
		}
		var warnings []string
		if name == "skopeo" && !opts.Local {
			warnings = append(warnings, "skopeo has no upstream binary release assets; resolved from local PATH")
		}
		version := opts.VersionProbe(src, name)
		if version == "" || version == "unknown" {
			return types.ToolsManifestTool{}, fmt.Errorf("cannot determine the version of local %s at %s for target platform %s-%s; run package-tools on the target platform or ensure the binary can be executed", name, src, osName, archName)
		}
		return stageLocalToolsBinary(opts, osName, archName, name, src, "local", version, knownLicence, stageRoot, warnings)
	}
	return stageDownloadedToolsEntry(ctx, opts, osName, archName, name, stageRoot)
}

func stageLocalToolsBinary(opts ToolsPackageOptions, osName, archName, name, src, source, version, licence, stageRoot string, warnings []string) (types.ToolsManifestTool, error) {
	info, err := os.Stat(src)
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("inspecting local tool %q at %s: %w", name, src, err)
	}
	if !info.Mode().IsRegular() {
		return types.ToolsManifestTool{}, fmt.Errorf("local tool %q at %s is not a regular file", name, src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("reading local tool %q: %w", name, err)
	}
	if err := opts.ValidateBinary(data, osName, archName); err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("local tool %q at %s is not a valid %s-%s binary: %w", name, src, osName, archName, err)
	}
	if err := writeStagedToolsFile(stageRoot, path.Join(toolsBinDir, name), data, 0o755); err != nil {
		return types.ToolsManifestTool{}, err
	}
	entry := types.ToolsManifestTool{
		Name:             name,
		Required:         true,
		Version:          version,
		Source:           source,
		ChecksumVerified: false,
		Path:             path.Join(toolsBinDir, name),
		SHA256:           sha256Hex(data),
		Licence:          licence,
		Warnings:         append([]string(nil), warnings...),
	}
	licenceRel, err := stageEmbeddedToolsLicence(stageRoot, name, licence)
	if err != nil {
		return types.ToolsManifestTool{}, err
	}
	entry.LicenceFiles = []string{licenceRel}
	return entry, nil
}

func stageDownloadedToolsEntry(ctx context.Context, opts ToolsPackageOptions, osName, archName, name, stageRoot string) (types.ToolsManifestTool, error) {
	version := toolsKnownVersions[name]
	if opts.ResolveLatest != nil {
		resolved, err := opts.ResolveLatest(ctx, name)
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("resolving latest version of %s: %w", name, err)
		}
		if !isStableToolsVersion(resolved) {
			return types.ToolsManifestTool{}, fmt.Errorf("resolved version %q for %s is not a stable vX.Y.Z release", resolved, name)
		}
		version = resolved
	}
	asset, err := toolsAssetFor(name, osName, archName, version)
	if err != nil {
		return types.ToolsManifestTool{}, err
	}
	payload, err := opts.Fetch(ctx, asset.downloadURL)
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("downloading %s from %s: %w", name, asset.downloadURL, err)
	}
	checksumData, err := opts.Fetch(ctx, asset.checksumURL)
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("downloading checksum for %s from %s: %w", name, asset.checksumURL, err)
	}
	expected, err := parseToolsChecksum(checksumData, path.Base(asset.downloadURL))
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("reading checksum for %s: %w", name, err)
	}
	actual := sha256Hex(payload)
	if !strings.EqualFold(actual, expected) {
		return types.ToolsManifestTool{}, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", name, expected, actual)
	}

	var binaryData []byte
	var licenceFiles []string
	var warnings []string
	entry := types.ToolsManifestTool{
		Name:             name,
		Required:         true,
		Version:          version,
		Source:           "download",
		SourceURL:        asset.downloadURL,
		SourceChecksum:   strings.ToLower(expected),
		ChecksumVerified: true,
		Path:             path.Join(toolsBinDir, name),
		Licence:          toolsKnownLicences[name],
	}

	if asset.archive {
		extractDir, err := os.MkdirTemp("", "kod-tools-upstream-")
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("creating extraction directory for %s: %w", name, err)
		}
		defer os.RemoveAll(extractDir)
		archivePath := filepath.Join(extractDir, "download.archive")
		if err := os.WriteFile(archivePath, payload, 0o600); err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("saving downloaded archive for %s: %w", name, err)
		}
		payloadDir := filepath.Join(extractDir, "content")
		if err := os.MkdirAll(payloadDir, 0o755); err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("creating extraction directory for %s: %w", name, err)
		}
		if err := extractToolsArchiveSafe(ctx, archivePath, payloadDir); err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("extracting upstream archive for %s: %w", name, err)
		}
		binaryPath, err := findUpstreamToolsBinary(payloadDir, name, asset.binaryInPath)
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("locating %s binary in upstream archive: %w", name, err)
		}
		binaryData, err = os.ReadFile(binaryPath)
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("reading %s binary from upstream archive: %w", name, err)
		}
		licenceFiles, warnings, err = stageUpstreamToolsLicences(payloadDir, stageRoot, name, toolsKnownLicences[name])
		if err != nil {
			return types.ToolsManifestTool{}, err
		}
	} else {
		binaryData = payload
		if asset.licenceURL != "" {
			licenceData, fetchErr := opts.Fetch(ctx, asset.licenceURL)
			if fetchErr == nil && len(bytes.TrimSpace(licenceData)) > 0 {
				licenceRel, err := writeStagedToolsLicence(stageRoot, name, "LICENSE", licenceData)
				if err != nil {
					return types.ToolsManifestTool{}, err
				}
				licenceFiles = []string{licenceRel}
			} else {
				licenceRel, err := stageEmbeddedToolsLicence(stageRoot, name, toolsKnownLicences[name])
				if err != nil {
					return types.ToolsManifestTool{}, err
				}
				licenceFiles = []string{licenceRel}
				warnings = append(warnings, "upstream licence URL was unavailable; embedded canonical "+toolsKnownLicences[name]+" text used")
			}
		} else {
			licenceRel, err := stageEmbeddedToolsLicence(stageRoot, name, toolsKnownLicences[name])
			if err != nil {
				return types.ToolsManifestTool{}, err
			}
			licenceFiles = []string{licenceRel}
		}
	}
	if len(binaryData) == 0 {
		return types.ToolsManifestTool{}, fmt.Errorf("downloaded %s binary is empty", name)
	}
	if err := writeStagedToolsFile(stageRoot, path.Join(toolsBinDir, name), binaryData, 0o755); err != nil {
		return types.ToolsManifestTool{}, err
	}
	entry.SHA256 = sha256Hex(binaryData)
	entry.LicenceFiles = uniqueSortedStrings(licenceFiles)
	entry.Warnings = warnings
	return entry, nil
}

func stageToolsExtra(opts ToolsPackageOptions, extra, stageRoot string, canProbe bool, usedNames map[string]bool) (types.ToolsManifestTool, error) {
	value := strings.TrimSpace(extra)
	if value == "" {
		return types.ToolsManifestTool{}, fmt.Errorf("--extras value must not be empty")
	}
	if strings.Contains(value, "://") || strings.HasPrefix(strings.ToLower(value), "http:") || strings.HasPrefix(strings.ToLower(value), "https:") {
		return types.ToolsManifestTool{}, fmt.Errorf("--extras %q is not local-only: remote URLs are not supported", extra)
	}
	var src string
	var name string
	if strings.ContainsAny(value, `/\`) {
		info, err := os.Stat(value)
		if err != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("extra %q was not found locally: %w", extra, err)
		}
		if !info.Mode().IsRegular() {
			return types.ToolsManifestTool{}, fmt.Errorf("extra %q is not a regular file", extra)
		}
		src = value
		name = filepath.Base(value)
	} else {
		resolved, lookErr := opts.LookPath(value)
		if lookErr != nil {
			return types.ToolsManifestTool{}, fmt.Errorf("extra %q was not found on PATH: %w", extra, lookErr)
		}
		src = resolved
		name = value
	}
	if !validToolsName(name) {
		return types.ToolsManifestTool{}, fmt.Errorf("extra %q has an unsafe tool name %q", extra, name)
	}
	if usedNames[name] {
		return types.ToolsManifestTool{}, fmt.Errorf("extra tool name %q duplicates an existing tool", name)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return types.ToolsManifestTool{}, fmt.Errorf("reading extra %q: %w", name, err)
	}
	if err := writeStagedToolsFile(stageRoot, path.Join(toolsBinDir, name), data, 0o755); err != nil {
		return types.ToolsManifestTool{}, err
	}
	version := "unknown"
	if canProbe {
		if probed := opts.VersionProbe(src, name); probed != "" {
			version = probed
		}
	}
	entry := types.ToolsManifestTool{
		Name:             name,
		Required:         false,
		Version:          version,
		Source:           "extras",
		ChecksumVerified: false,
		Path:             path.Join(toolsBinDir, name),
		SHA256:           sha256Hex(data),
	}
	var warnings []string
	var licenceFiles []string
	sidecarFound := false
	for _, suffix := range []string{".LICENSE", ".LICENSE.txt", ".LICENSE.md", ".NOTICE", ".NOTICE.txt"} {
		sidecarPath := src + suffix
		sidecarData, readErr := os.ReadFile(sidecarPath)
		if readErr != nil {
			continue
		}
		sidecarFound = true
		fileName := "LICENSE"
		if suffix == ".NOTICE" {
			fileName = "NOTICE"
		}
		rel, writeErr := writeStagedToolsLicence(stageRoot, name, fileName, sidecarData)
		if writeErr != nil {
			return types.ToolsManifestTool{}, writeErr
		}
		licenceFiles = append(licenceFiles, rel)
		if suffix != ".NOTICE" && entry.Licence == "" {
			entry.Licence = detectToolsLicenceText(sidecarData)
		}
	}
	if entry.Licence == "" {
		if known, ok := toolsKnownLicences[name]; ok {
			entry.Licence = known
			rel, err := stageEmbeddedToolsLicence(stageRoot, name, known)
			if err != nil {
				return types.ToolsManifestTool{}, err
			}
			licenceFiles = append(licenceFiles, rel)
		} else {
			entry.Licence = "Unknown"
			warnings = append(warnings, fmt.Sprintf("no licence metadata supplied for extra %q", name))
		}
	}
	if sidecarFound && entry.Licence == "Unknown" {
		warnings = append(warnings, fmt.Sprintf("licence sidecar for extra %q could not be identified", name))
	}
	entry.LicenceFiles = uniqueSortedStrings(licenceFiles)
	entry.Warnings = warnings
	return entry, nil
}

func buildToolsLicences(tools []types.ToolsManifestTool) types.ToolsLicences {
	seen := map[string]bool{}
	var detected []string
	var unknown []string
	for _, tool := range tools {
		licence := tool.Licence
		if licence == "" {
			licence = "Unknown"
		}
		if !seen[licence] {
			seen[licence] = true
			detected = append(detected, licence)
		}
		if licence == "Unknown" {
			unknown = append(unknown, tool.Name)
		}
	}
	sort.Strings(detected)
	sort.Strings(unknown)
	var warnings []string
	if len(detected) > 1 {
		warnings = append(warnings, fmt.Sprintf("mixed licences detected (%s); all tools are packaged with licence metadata", strings.Join(detected, ", ")))
	}
	if len(unknown) > 0 {
		warnings = append(warnings, fmt.Sprintf("one or more tools have unknown licences: %s", strings.Join(unknown, ", ")))
	}
	return types.ToolsLicences{Detected: detected, Warnings: warnings}
}

func renderToolsInstallScript(osName, archName string, tools []types.ToolsManifestTool) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("set -eu\n\n")
	b.WriteString("PREFIX=\"${PREFIX:-/usr/local}\"\n")
	b.WriteString("usage() {\n")
	b.WriteString("  echo \"Usage: ./install.sh [--prefix DIR]\"\n")
	b.WriteString("  echo \"Installs the bundled kod tools into DIR/bin (default /usr/local/bin).\"\n")
	b.WriteString("}\n\n")
	b.WriteString("while [ $# -gt 0 ]; do\n")
	b.WriteString("  case \"$1\" in\n")
	b.WriteString("    --prefix)\n")
	b.WriteString("      shift\n")
	b.WriteString("      if [ $# -eq 0 ]; then echo \"install.sh: --prefix requires a directory\" >&2; exit 2; fi\n")
	b.WriteString("      PREFIX=\"$1\"\n")
	b.WriteString("      ;;\n")
	b.WriteString("    --prefix=*) PREFIX=\"${1#--prefix=}\" ;;\n")
	b.WriteString("    -h|--help) usage; exit 0 ;;\n")
	b.WriteString("    *) echo \"install.sh: unknown argument: $1\" >&2; exit 2 ;;\n")
	b.WriteString("  esac\n")
	b.WriteString("  shift\n")
	b.WriteString("done\n")
	b.WriteString("[ -n \"$PREFIX\" ] || { echo \"install.sh: prefix must not be empty\" >&2; exit 2; }\n\n")
	b.WriteString("SCRIPT_DIR=$(CDPATH= cd \"$(dirname \"$0\")\" && pwd)\n")
	b.WriteString("OS_NAME=$(uname -s 2>/dev/null || echo unknown)\n")
	b.WriteString("ARCH_NAME=$(uname -m 2>/dev/null || echo unknown)\n")
	b.WriteString("case \"$OS_NAME:$ARCH_NAME\" in\n")
	b.WriteString("  Linux:x86_64|Linux:amd64) HOST_PLATFORM=\"linux-amd64\" ;;\n")
	b.WriteString("  Linux:aarch64|Linux:arm64) HOST_PLATFORM=\"linux-arm64\" ;;\n")
	b.WriteString("  Darwin:arm64) HOST_PLATFORM=\"darwin-arm64\" ;;\n")
	b.WriteString("  *) echo \"install.sh: unsupported host platform $OS_NAME/$ARCH_NAME\" >&2; exit 1 ;;\n")
	b.WriteString("esac\n")
	fmt.Fprintf(&b, "EXPECTED_PLATFORM='%s'\n", shSingleQuote(osName+"-"+archName))
	b.WriteString("if [ \"$HOST_PLATFORM\" != \"$EXPECTED_PLATFORM\" ]; then\n")
	b.WriteString("  echo \"install.sh: package is for $EXPECTED_PLATFORM, host is $HOST_PLATFORM\" >&2\n")
	b.WriteString("  exit 1\n")
	b.WriteString("fi\n\n")
	b.WriteString("BIN_DIR=\"$PREFIX/bin\"\n")
	b.WriteString("DOC_DIR=\"$PREFIX/share/doc/kod-tools\"\n")
	b.WriteString("mkdir -p \"$BIN_DIR\"\n")
	b.WriteString("TMP_INSTALL=\"\"\n")
	b.WriteString("cleanup() { if [ -n \"${TMP_INSTALL:-}\" ]; then rm -f \"$TMP_INSTALL\"; fi; }\n")
	b.WriteString("trap cleanup EXIT HUP INT TERM\n")
	b.WriteString("install_file() {\n")
	b.WriteString("  src=\"$1\"; dest=\"$2\"; mode=\"$3\"\n")
	b.WriteString("  [ -f \"$src\" ] || { echo \"install.sh: missing $src\" >&2; exit 1; }\n")
	b.WriteString("  TMP_INSTALL=\"${dest}.tmp.$$\"\n")
	b.WriteString("  rm -f \"$TMP_INSTALL\"\n")
	b.WriteString("  cp \"$src\" \"$TMP_INSTALL\"\n")
	b.WriteString("  chmod \"$mode\" \"$TMP_INSTALL\"\n")
	b.WriteString("  mv -f \"$TMP_INSTALL\" \"$dest\"\n")
	b.WriteString("  TMP_INSTALL=\"\"\n")
	b.WriteString("}\n\n")
	for _, tool := range tools {
		fmt.Fprintf(&b, "[ -x \"$SCRIPT_DIR/%s/%s\" ] || { echo \"install.sh: missing executable %s\" >&2; exit 1; }\n", toolsBinDir, tool.Name, path.Join(toolsBinDir, tool.Name))
		fmt.Fprintf(&b, "install_file \"$SCRIPT_DIR/%s/%s\" \"$BIN_DIR/%s\" 0755\n", toolsBinDir, tool.Name, tool.Name)
	}
	for _, tool := range tools {
		for _, licenceFile := range tool.LicenceFiles {
			base := path.Base(licenceFile)
			destSub := tool.Name
			fmt.Fprintf(&b, "mkdir -p \"$DOC_DIR/%s\"\n", destSub)
			fmt.Fprintf(&b, "install_file \"$SCRIPT_DIR/%s\" \"$DOC_DIR/%s/%s\" 0644\n", licenceFile, destSub, base)
		}
	}
	b.WriteString("\necho \"Installed kod tools into $PREFIX:\"\n")
	for _, tool := range tools {
		fmt.Fprintf(&b, "echo \"  %s %s -> $BIN_DIR/%s\"\n", tool.Name, shDoubleQuoteContent(tool.Version), tool.Name)
	}
	b.WriteString("echo \"  licences -> $DOC_DIR\"\n")
	return b.String()
}

func writeStagedToolsFile(stageRoot, relPath string, data []byte, mode os.FileMode) error {
	dest := filepath.Join(stageRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("creating staging directory for %s: %w", relPath, err)
	}
	if err := os.WriteFile(dest, data, mode); err != nil {
		return fmt.Errorf("writing staged file %s: %w", relPath, err)
	}
	if err := os.Chmod(dest, mode); err != nil {
		return fmt.Errorf("setting mode on staged file %s: %w", relPath, err)
	}
	return nil
}

func stageEmbeddedToolsLicence(stageRoot, toolName, licence string) (string, error) {
	fileName, ok := map[string]string{"Apache-2.0": "Apache-2.0.txt", "MIT": "MIT.txt"}[licence]
	if !ok {
		fileName = ""
	}
	if fileName == "" {
		return "", fmt.Errorf("no embedded licence text for %q", licence)
	}
	data, err := toolsLicenceFS.ReadFile(path.Join("toollicences", fileName))
	if err != nil {
		return "", fmt.Errorf("reading embedded licence text for %q: %w", licence, err)
	}
	return writeStagedToolsLicence(stageRoot, toolName, "LICENSE", data)
}

func writeStagedToolsLicence(stageRoot, toolName, fileName string, data []byte) (string, error) {
	if !validToolsName(toolName) || !validToolsName(fileName) {
		return "", fmt.Errorf("unsafe licence path for tool %q", toolName)
	}
	rel := path.Join(toolsLicenceDir, toolName, fileName)
	if err := writeStagedToolsFile(stageRoot, rel, data, 0o644); err != nil {
		return "", err
	}
	return rel, nil
}

func stageUpstreamToolsLicences(payloadDir, stageRoot, toolName, fallbackLicence string) ([]string, []string, error) {
	var licenceSource string
	var notices []string
	_ = filepath.WalkDir(payloadDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		base := strings.ToLower(d.Name())
		if strings.HasPrefix(base, "license") || base == "copying" {
			if licenceSource == "" {
				licenceSource = p
			}
			return nil
		}
		if strings.HasPrefix(base, "notice") {
			notices = append(notices, p)
		}
		return nil
	})
	var warnings []string
	var licenceFiles []string
	if licenceSource != "" {
		data, readErr := os.ReadFile(licenceSource)
		if readErr != nil {
			return nil, nil, fmt.Errorf("reading upstream licence for %s: %w", toolName, readErr)
		}
		licenceRel, err := writeStagedToolsLicence(stageRoot, toolName, "LICENSE", data)
		if err != nil {
			return nil, nil, err
		}
		licenceFiles = append(licenceFiles, licenceRel)
	} else {
		licenceRel, err := stageEmbeddedToolsLicence(stageRoot, toolName, fallbackLicence)
		if err != nil {
			return nil, nil, err
		}
		licenceFiles = append(licenceFiles, licenceRel)
		warnings = append(warnings, "upstream archive did not include a licence file; embedded canonical "+fallbackLicence+" text used")
	}
	sort.Strings(notices)
	for idx, noticePath := range notices {
		data, readErr := os.ReadFile(noticePath)
		if readErr != nil {
			return nil, nil, fmt.Errorf("reading upstream notice for %s: %w", toolName, readErr)
		}
		fileName := "NOTICE"
		if idx > 0 {
			fileName = fmt.Sprintf("NOTICE.%d", idx)
		}
		rel, err := writeStagedToolsLicence(stageRoot, toolName, fileName, data)
		if err != nil {
			return nil, nil, err
		}
		licenceFiles = append(licenceFiles, rel)
	}
	return uniqueSortedStrings(licenceFiles), warnings, nil
}

func findUpstreamToolsBinary(root, name, preferred string) (string, error) {
	if preferred != "" {
		candidate := filepath.Join(root, filepath.FromSlash(preferred))
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	var matches []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if d.Name() == name {
			if info, statErr := d.Info(); statErr == nil && info.Mode().IsRegular() {
				matches = append(matches, p)
			}
		}
		return nil
	})
	if len(matches) == 0 {
		return "", fmt.Errorf("binary %q not found in archive", name)
	}
	sort.Strings(matches)
	return matches[0], nil
}

func parseToolsChecksum(data []byte, assetName string) (string, error) {
	var bare string
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		hash := strings.ToLower(fields[0])
		if !isHexSHA256(hash) {
			continue
		}
		if len(fields) == 1 {
			bare = hash
			continue
		}
		fileName := strings.TrimPrefix(fields[1], "*")
		if path.Base(strings.ReplaceAll(fileName, `\`, "/")) == assetName {
			return hash, nil
		}
	}
	if bare != "" {
		return bare, nil
	}
	return "", fmt.Errorf("no SHA-256 entry for %s", assetName)
}

func defaultToolsFetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512<<20))
}

func probeToolVersion(binaryPath, name string) string {
	args := []string{"--version"}
	switch name {
	case "helm":
		args = []string{"version", "--short"}
	case "kubectl":
		args = []string{"version", "--client"}
	case "oras", "kod":
		args = []string{"version"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binaryPath, args...).CombinedOutput()
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > 200 {
				line = line[:200]
			}
			return line
		}
	}
	return "unknown"
}

type toolsAtomFeed struct {
	Entries []struct {
		Title string `xml:"title"`
	} `xml:"entry"`
}

func defaultResolveLatestToolsVersion(ctx context.Context, name string, fetch func(context.Context, string) ([]byte, error)) (string, error) {
	switch name {
	case "helm":
		data, err := fetch(ctx, "https://github.com/helm/helm/releases.atom")
		if err != nil {
			return "", err
		}
		return parseToolsAtomVersion(data, "Helm ", "v3.")
	case "helmfile":
		data, err := fetch(ctx, "https://github.com/helmfile/helmfile/releases.atom")
		if err != nil {
			return "", err
		}
		return parseToolsAtomVersion(data, "", "")
	case "oras":
		data, err := fetch(ctx, "https://github.com/oras-project/oras/releases.atom")
		if err != nil {
			return "", err
		}
		return parseToolsAtomVersion(data, "", "")
	case "kubectl":
		data, err := fetch(ctx, "https://dl.k8s.io/release/stable.txt")
		if err != nil {
			return "", err
		}
		version := strings.TrimSpace(string(data))
		if !isStableToolsVersion(version) {
			return "", fmt.Errorf("unexpected stable version %q", version)
		}
		return version, nil
	default:
		return toolsKnownVersions[name], nil
	}
}

func parseToolsAtomVersion(data []byte, titlePrefix, versionPrefix string) (string, error) {
	var feed toolsAtomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return "", fmt.Errorf("parsing release feed: %w", err)
	}
	for _, entry := range feed.Entries {
		title := strings.TrimSpace(entry.Title)
		if titlePrefix != "" {
			if !strings.HasPrefix(title, titlePrefix) {
				continue
			}
			title = strings.TrimSpace(strings.TrimPrefix(title, titlePrefix))
		}
		if versionPrefix != "" && !strings.HasPrefix(title, versionPrefix) {
			continue
		}
		if isStableToolsVersion(title) {
			return title, nil
		}
	}
	return "", fmt.Errorf("no stable release found in feed")
}

func isStableToolsVersion(value string) bool {
	if !strings.HasPrefix(value, "v") {
		return false
	}
	rest := strings.TrimPrefix(value, "v")
	if strings.ContainsAny(rest, "-+") {
		return false
	}
	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func validateToolsBinaryPlatform(data []byte, osName, archName string) error {
	if len(data) >= 4 && data[0] == 0x7f && data[1] == 'E' && data[2] == 'L' && data[3] == 'F' {
		if osName != "linux" {
			return fmt.Errorf("binary is ELF but target OS is %s", osName)
		}
		file, err := elf.NewFile(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("parsing ELF header: %w", err)
		}
		if file.Class != elf.ELFCLASS64 {
			return fmt.Errorf("ELF binary is not 64-bit")
		}
		want := elf.EM_X86_64
		if archName == "arm64" {
			want = elf.EM_AARCH64
		} else if archName != "amd64" {
			return fmt.Errorf("unsupported ELF architecture %s", archName)
		}
		if file.Machine != want {
			return fmt.Errorf("ELF machine %s does not match target %s", file.Machine, archName)
		}
		return nil
	}
	if isToolsMachOBinary(data) {
		if osName != "darwin" {
			return fmt.Errorf("binary is Mach-O but target OS is %s", osName)
		}
		if bytes.Equal(data[:4], []byte{0xca, 0xfe, 0xba, 0xbe}) {
			fat, err := macho.NewFatFile(bytes.NewReader(data))
			if err != nil {
				return fmt.Errorf("parsing fat Mach-O header: %w", err)
			}
			if archName != "arm64" {
				return fmt.Errorf("unsupported Mach-O architecture %s", archName)
			}
			for _, arch := range fat.Arches {
				if arch.Cpu == macho.CpuArm64 {
					return nil
				}
			}
			return fmt.Errorf("fat Mach-O binary does not contain arm64")
		}
		file, err := macho.NewFile(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("parsing Mach-O header: %w", err)
		}
		if archName != "arm64" {
			return fmt.Errorf("unsupported Mach-O architecture %s", archName)
		}
		if file.Cpu != macho.CpuArm64 {
			return fmt.Errorf("Mach-O CPU %s does not match target %s", file.Cpu, archName)
		}
		return nil
	}
	return fmt.Errorf("unrecognised executable format")
}

func isToolsMachOBinary(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	magic := data[:4]
	return bytes.Equal(magic, []byte{0xcf, 0xfa, 0xed, 0xfe}) ||
		bytes.Equal(magic, []byte{0xfe, 0xed, 0xfa, 0xcf}) ||
		bytes.Equal(magic, []byte{0xce, 0xfa, 0xed, 0xfe}) ||
		bytes.Equal(magic, []byte{0xfe, 0xed, 0xfa, 0xce}) ||
		bytes.Equal(magic, []byte{0xca, 0xfe, 0xba, 0xbe})
}

func detectToolsLicenceText(data []byte) string {
	lower := strings.ToLower(string(data))
	if strings.Contains(lower, "apache license") && strings.Contains(lower, "version 2.0") {
		return "Apache-2.0"
	}
	if strings.Contains(lower, "mit license") || strings.Contains(lower, "permission is hereby granted, free of charge") {
		return "MIT"
	}
	return "Unknown"
}

func writeToolsArchive(ctx context.Context, stageRoot, rootName, outPath, format string) error {
	type archiveEntry struct {
		name  string
		path  string
		mode  os.FileMode
		isDir bool
	}
	var entries []archiveEntry
	err := filepath.WalkDir(stageRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(stageRoot, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		entryName := path.Join(rootName, filepath.ToSlash(rel))
		if d.IsDir() {
			entries = append(entries, archiveEntry{name: entryName, mode: 0o755, isDir: true})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to archive non-regular file %s", rel)
		}
		mode := os.FileMode(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			mode = 0o755
		}
		entries = append(entries, archiveEntry{name: entryName, path: p, mode: mode})
		return nil
	})
	if err != nil {
		return fmt.Errorf("collecting archive entries: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	entries = append([]archiveEntry{{name: rootName, mode: 0o755, isDir: true}}, entries...)

	parent := filepath.Dir(outPath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}
	tmp, err := os.CreateTemp(parent, ".kod-tools-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temporary archive: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary archive: %w", err)
	}
	defer os.Remove(tmpPath)
	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	switch format {
	case ToolsFormatTarGz, ToolsFormatTgz, ToolsFormatTarXz:
		if err := setToolsTreeMtime(stageRoot, fixedTime); err != nil {
			return fmt.Errorf("setting archive timestamps: %w", err)
		}
		flag := "-czf"
		if format == ToolsFormatTarXz {
			flag = "-cJf"
		}
		stageParent := filepath.Dir(stageRoot)
		if _, _, err := runToolsTar(ctx, flag, tmpPath, "-C", stageParent, rootName); err != nil {
			return fmt.Errorf("creating tools tar archive: %w", err)
		}
	case ToolsFormatZip:
		tmpFile, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("opening temporary zip archive: %w", err)
		}
		zw := zip.NewWriter(tmpFile)
		for _, entry := range entries {
			header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
			header.Modified = fixedTime
			if entry.isDir {
				header.Name += "/"
				header.SetMode(os.ModeDir | entry.mode)
				if _, err := zw.CreateHeader(header); err != nil {
					zw.Close()
					tmpFile.Close()
					return fmt.Errorf("writing zip directory: %w", err)
				}
				continue
			}
			header.SetMode(entry.mode)
			w, err := zw.CreateHeader(header)
			if err != nil {
				zw.Close()
				tmpFile.Close()
				return fmt.Errorf("writing zip entry: %w", err)
			}
			f, err := os.Open(entry.path)
			if err != nil {
				zw.Close()
				tmpFile.Close()
				return err
			}
			_, copyErr := io.Copy(w, f)
			closeErr := f.Close()
			if copyErr != nil {
				zw.Close()
				tmpFile.Close()
				return fmt.Errorf("writing zip contents: %w", copyErr)
			}
			if closeErr != nil {
				zw.Close()
				tmpFile.Close()
				return closeErr
			}
		}
		if err := zw.Close(); err != nil {
			tmpFile.Close()
			return fmt.Errorf("closing zip writer: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			return fmt.Errorf("closing temporary zip archive: %w", err)
		}
	default:
		return fmt.Errorf("unsupported tools archive format %q", format)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return fmt.Errorf("moving archive into place: %w", err)
	}
	return nil
}

func setToolsTreeMtime(root string, modTime time.Time) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, modTime, modTime)
	})
}

func runToolsTar(ctx context.Context, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "tar", args...)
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

func DetectToolsArchive(archivePath string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	head = head[:n]
	if len(head) >= 4 && head[0] == 'P' && head[1] == 'K' && (head[2] == 3 || head[2] == 5 || head[2] == 7) && (head[3] == 4 || head[3] == 6 || head[3] == 8) {
		return ToolsFormatZip, nil
	}
	if len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b {
		return ToolsFormatTarGz, nil
	}
	if len(head) >= 6 && bytes.Equal(head[:6], []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}) {
		return ToolsFormatTarXz, nil
	}
	if len(head) >= 262 && string(head[257:262]) == "ustar" {
		return "tar", nil
	}
	return "", fmt.Errorf("unsupported archive format for %s (expected tar.gz, tgz, tar.xz, zip or tar)", archivePath)
}

func extractToolsArchiveSafe(ctx context.Context, archivePath, destDir string) error {
	format, err := DetectToolsArchive(archivePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	switch format {
	case ToolsFormatTarGz, ToolsFormatTarXz, "tar":
		return extractTarToolsArchive(ctx, archivePath, destDir)
	case ToolsFormatZip:
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return fmt.Errorf("opening zip archive: %w", err)
		}
		defer zr.Close()
		return extractZipToolsSafe(&zr.Reader, destDir)
	default:
		return fmt.Errorf("unsupported archive format %q", format)
	}
}

func extractTarToolsArchive(ctx context.Context, archivePath, destDir string) error {
	if err := validateTarToolsArchive(ctx, archivePath); err != nil {
		return err
	}
	if _, _, err := runToolsTar(ctx, "-xf", archivePath, "-C", destDir, "--no-same-owner", "--no-same-permissions"); err != nil {
		return fmt.Errorf("extracting tar archive: %w", err)
	}
	return normaliseExtractedToolsTree(destDir)
}

func validateTarToolsArchive(ctx context.Context, archivePath string) error {
	namesOut, _, err := runToolsTar(ctx, "-P", "-tf", archivePath)
	if err != nil {
		return fmt.Errorf("listing tar archive: %w", err)
	}
	verboseOut, _, err := runToolsTar(ctx, "-P", "-tvf", archivePath)
	if err != nil {
		return fmt.Errorf("inspecting tar archive permissions: %w", err)
	}
	names := splitTarListingLines(namesOut)
	verbose := splitTarListingLines(verboseOut)
	if len(names) != len(verbose) {
		return fmt.Errorf("cannot safely inspect tar archive entries")
	}
	seen := map[string]bool{}
	for i, rawName := range names {
		cleanName, err := cleanToolsArchivePath(rawName)
		if err != nil {
			return err
		}
		if cleanName == "" {
			continue
		}
		if seen[cleanName] {
			return fmt.Errorf("duplicate archive entry %q", rawName)
		}
		seen[cleanName] = true
		fields := strings.Fields(verbose[i])
		if len(fields) == 0 {
			return fmt.Errorf("cannot inspect permissions for archive entry %q", rawName)
		}
		if err := validateTarToolsModeToken(fields[0], rawName); err != nil {
			return err
		}
	}
	return nil
}

func splitTarListingLines(data []byte) []string {
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func validateTarToolsModeToken(token, name string) error {
	if len(token) < 10 {
		return fmt.Errorf("cannot inspect permissions for archive entry %q", name)
	}
	switch token[0] {
	case '-', 'd':
	default:
		return fmt.Errorf("archive entry %q is not a regular file or directory", name)
	}
	permissions := token[1:10]
	if permissions[2] == 's' || permissions[2] == 'S' || permissions[5] == 's' || permissions[5] == 'S' || permissions[8] == 't' || permissions[8] == 'T' {
		return fmt.Errorf("archive entry %q has setuid, setgid or sticky permissions", name)
	}
	if permissions[7] == 'w' {
		return fmt.Errorf("archive entry %q is world-writable", name)
	}
	return nil
}

func normaliseExtractedToolsTree(destDir string) error {
	return filepath.WalkDir(destDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == destDir {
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

func extractZipToolsSafe(zr *zip.Reader, destDir string) error {
	seen := map[string]bool{}
	for _, f := range zr.File {
		cleanName, err := cleanToolsArchivePath(f.Name)
		if err != nil {
			return err
		}
		if cleanName == "" {
			continue
		}
		if seen[cleanName] {
			return fmt.Errorf("duplicate archive entry %q", f.Name)
		}
		seen[cleanName] = true
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("archive entry %q is a symlink, which is not allowed", f.Name)
		}
		if mode&os.ModeSetuid != 0 || mode&os.ModeSetgid != 0 || mode&os.ModeSticky != 0 || mode.Perm()&0o002 != 0 {
			return fmt.Errorf("archive entry %q has unsafe permissions", f.Name)
		}
		destPath, err := toolsDestPath(destDir, cleanName)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if mode.Type() != 0 {
			return fmt.Errorf("archive entry %q is not a regular file", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("opening zip entry %q: %w", f.Name, err)
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			rc.Close()
			return err
		}
		outMode := os.FileMode(0o644)
		if mode.Perm()&0o111 != 0 {
			outMode = 0o755
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			rc.Close()
			return fmt.Errorf("creating extracted file %q: %w", f.Name, err)
		}
		_, copyErr := io.Copy(out, rc)
		rcErr := rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return fmt.Errorf("extracting %q: %w", f.Name, copyErr)
		}
		if rcErr != nil {
			return rcErr
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Chmod(destPath, outMode); err != nil {
			return err
		}
	}
	return nil
}

func cleanToolsArchivePath(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("archive entry %q contains a NUL byte", raw)
	}
	if strings.Contains(raw, `\`) {
		return "", fmt.Errorf("archive entry %q contains a backslash", raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("archive entry %q is absolute", raw)
	}
	if len(raw) >= 2 && raw[1] == ':' {
		return "", fmt.Errorf("archive entry %q has a drive prefix", raw)
	}
	clean := path.Clean(raw)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive entry %q escapes the archive root", raw)
	}
	return clean, nil
}

func toolsDestPath(destDir, cleanName string) (string, error) {
	destPath := filepath.Join(destDir, filepath.FromSlash(cleanName))
	rel, err := filepath.Rel(destDir, destPath)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry %q escapes the extraction directory", cleanName)
	}
	return destPath, nil
}

func findAndValidateToolsRoot(destDir, archivePath string) (string, *types.ToolsManifest, error) {
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return "", nil, err
	}
	var rootPath string
	if len(entries) == 1 && entries[0].IsDir() {
		rootPath = filepath.Join(destDir, entries[0].Name())
	} else if installInfo, statErr := os.Stat(filepath.Join(destDir, toolsInstallName)); statErr == nil && installInfo.Mode().IsRegular() {
		rootPath = destDir
	} else {
		return "", nil, fmt.Errorf("tools archive must contain install.sh at its root or a single top-level directory")
	}
	manifest, err := validateToolsRoot(rootPath)
	if err != nil {
		return "", nil, err
	}
	return rootPath, manifest, nil
}

func validateToolsRoot(rootPath string) (*types.ToolsManifest, error) {
	installInfo, err := os.Lstat(filepath.Join(rootPath, toolsInstallName))
	if err != nil {
		return nil, fmt.Errorf("tools archive is missing %s: %w", toolsInstallName, err)
	}
	if !installInfo.Mode().IsRegular() || installInfo.Mode().Perm()&0o111 == 0 {
		return nil, fmt.Errorf("%s must be a regular executable file", toolsInstallName)
	}
	manifestData, err := os.ReadFile(filepath.Join(rootPath, toolsManifestName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading %s: %w", toolsManifestName, err)
	}
	var manifest types.ToolsManifest
	if err := yaml.Unmarshal(manifestData, &manifest); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", toolsManifestName, err)
	}
	if manifest.Format != types.KodToolsFormat {
		return nil, fmt.Errorf("unexpected tools manifest format %q", manifest.Format)
	}
	if manifest.FormatVersion != types.KodToolsFormatVersion {
		return nil, fmt.Errorf("unsupported tools manifest formatVersion %q", manifest.FormatVersion)
	}
	if _, _, err := NormalizeToolsPlatform(manifest.Platform.OS, manifest.Platform.Arch); err != nil {
		return nil, fmt.Errorf("invalid tools manifest platform: %w", err)
	}
	if len(manifest.Tools) == 0 {
		return nil, fmt.Errorf("tools manifest contains no tools")
	}
	seen := map[string]bool{}
	for _, tool := range manifest.Tools {
		if !validToolsName(tool.Name) {
			return nil, fmt.Errorf("tools manifest contains unsafe tool name %q", tool.Name)
		}
		if seen[tool.Name] {
			return nil, fmt.Errorf("tools manifest contains duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = true
		if tool.Path != path.Join(toolsBinDir, tool.Name) {
			return nil, fmt.Errorf("tool %q has unexpected path %q", tool.Name, tool.Path)
		}
		binaryPath, err := toolsDestPath(rootPath, tool.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(binaryPath)
		if err != nil {
			return nil, fmt.Errorf("tool %q binary is missing: %w", tool.Name, err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return nil, fmt.Errorf("tool %q binary must be a regular executable file", tool.Name)
		}
		hash, err := hashToolsFile(binaryPath)
		if err != nil {
			return nil, fmt.Errorf("hashing tool %q binary: %w", tool.Name, err)
		}
		if !strings.EqualFold(hash, tool.SHA256) {
			return nil, fmt.Errorf("tool %q SHA-256 mismatch: manifest %s, file %s", tool.Name, tool.SHA256, hash)
		}
		for _, licenceFile := range tool.LicenceFiles {
			clean, err := cleanToolsArchivePath(licenceFile)
			if err != nil {
				return nil, err
			}
			if clean != licenceFile || !strings.HasPrefix(clean, path.Join(toolsLicenceDir, tool.Name)+"/") {
				return nil, fmt.Errorf("tool %q has unexpected licence path %q", tool.Name, licenceFile)
			}
			licencePath, err := toolsDestPath(rootPath, clean)
			if err != nil {
				return nil, err
			}
			info, err := os.Lstat(licencePath)
			if err != nil {
				return nil, fmt.Errorf("tool %q licence file is missing: %w", tool.Name, err)
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("tool %q licence file %q must be regular", tool.Name, licenceFile)
			}
		}
	}
	return &manifest, nil
}

func UnpackTools(packagePath, outputDir string) (string, error) {
	if strings.TrimSpace(packagePath) == "" {
		return "", fmt.Errorf("tools package path must not be empty")
	}
	if _, err := DetectToolsArchive(packagePath); err != nil {
		return "", err
	}
	if outputDir == "" {
		outputDir = "."
	}
	if info, err := os.Stat(outputDir); err == nil && !info.IsDir() {
		return "", fmt.Errorf("output path %q is not a directory", outputDir)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", fmt.Errorf("creating output directory: %w", err)
	}
	tempDir, err := os.MkdirTemp("", "kod-unpack-tools-")
	if err != nil {
		return "", fmt.Errorf("creating temporary directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := extractToolsArchiveSafe(context.Background(), packagePath, tempDir); err != nil {
		return "", err
	}
	rootPath, _, err := findAndValidateToolsRoot(tempDir, packagePath)
	if err != nil {
		return "", err
	}
	rootName := toolsArchiveRootName(rootPath, tempDir, packagePath)
	dest := filepath.Join(outputDir, rootName)
	if _, err := os.Lstat(dest); err == nil {
		return "", fmt.Errorf("destination %q already exists; refusing to overwrite", dest)
	}
	if err := copyToolsTree(rootPath, dest); err != nil {
		return "", fmt.Errorf("copying extracted tools: %w", err)
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	return absDest, nil
}

func DeployTools(ctx context.Context, packagePath, prefix string, stdout, stderr io.Writer) error {
	if strings.TrimSpace(packagePath) == "" {
		return fmt.Errorf("tools package path must not be empty")
	}
	if _, err := DetectToolsArchive(packagePath); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp("", "kod-deploy-tools-")
	if err != nil {
		return fmt.Errorf("creating temporary directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := extractToolsArchiveSafe(ctx, packagePath, tempDir); err != nil {
		return err
	}
	rootPath, _, err := findAndValidateToolsRoot(tempDir, packagePath)
	if err != nil {
		return err
	}
	scriptPath := filepath.Join(rootPath, toolsInstallName)
	args := []string{}
	if strings.TrimSpace(prefix) != "" {
		args = append(args, "--prefix", prefix)
	}
	cmd := exec.CommandContext(ctx, scriptPath, args...)
	cmd.Dir = rootPath
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running %s: %w", toolsInstallName, err)
	}
	return nil
}

func toolsArchiveRootName(rootPath, tempDir, archivePath string) string {
	if rootPath != tempDir {
		return filepath.Base(rootPath)
	}
	base := filepath.Base(archivePath)
	lower := strings.ToLower(base)
	for _, suffix := range []string{".tar.gz", ".tar.xz", ".tgz", ".zip", ".tar"} {
		if strings.HasSuffix(lower, suffix) {
			base = base[:len(base)-len(suffix)]
			break
		}
	}
	if !validToolsName(base) {
		return "tools-archive"
	}
	return base
}

func copyToolsTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to copy non-regular file %s", rel)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			mode = 0o755
		}
		if err := os.WriteFile(target, data, mode); err != nil {
			return err
		}
		return os.Chmod(target, mode)
	})
}

func hashToolsFile(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func isHexSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validToolsName(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func sanitiseToolsVersion(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "v0.0.0"
	}
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				return r
			}
			return '-'
		}, trimmed)
	}
	return trimmed
}

func shSingleQuote(value string) string {
	return strings.ReplaceAll(value, "'", `'\''`)
}

func shDoubleQuoteContent(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
	return replacer.Replace(value)
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
