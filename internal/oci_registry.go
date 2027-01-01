/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type OCIRegistryOptions struct {
	RegistryConfig string
	Insecure       bool
	PlainHTTP      bool
	// PlatformFilename appends -<os>-<arch> before the generated .kodoci
	// extension. Command callers set this for pull; internal callers retain
	// exact output path behaviour by default.
	PlatformFilename bool
}

type OCIKodociSummary struct {
	LayoutTag      string
	ManifestDigest string
	Info           OCILayoutInfo
}

type OCIPushResult struct {
	DestinationRef string
	LayoutTag      string
	ManifestDigest string
	KodpkgDigest   string
	KodpkgSize     int64
	PackageName    string
	PackageVersion string
	Architecture   string
}

type OCIPullResult struct {
	OutputPath     string
	ManifestDigest string
	KodpkgDigest   string
	KodpkgSize     int64
	PackageName    string
	PackageVersion string
	Architecture   string
}

var ociTagPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
var orasDigestPattern = regexp.MustCompile(`(?m)^Digest:\s+(sha256:[0-9a-f]{64})\s*$`)

type OCIInspectPackage struct {
	Name               string `json:"name"`
	Version            string `json:"version"`
	Type               string `json:"type"`
	Architecture       string `json:"architecture"`
	ArchitectureSource string `json:"architectureSource"`
}

type OCIInspectFormat struct {
	Kodpkg              string `json:"kodpkg"`
	KodpkgFormatVersion string `json:"kodpkgFormatVersion"`
	WrapperVersion      string `json:"wrapperVersion"`
}

type OCIInspectLayer struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	Title     string `json:"title"`
}

type OCIInspectManifest struct {
	MediaType    string `json:"mediaType"`
	Digest       string `json:"digest"`
	Size         int64  `json:"size"`
	ArtifactType string `json:"artifactType"`
}

type OCIInspectResult struct {
	Valid              bool               `json:"valid"`
	SignatureAlgorithm string             `json:"signatureAlgorithm,omitempty"`
	Package            OCIInspectPackage  `json:"package"`
	Format             OCIInspectFormat   `json:"format"`
	Layer              OCIInspectLayer    `json:"layer"`
	Manifest           OCIInspectManifest `json:"manifest"`
	LayoutTag          string             `json:"layoutTag"`
	Created            string             `json:"created"`
}

func InspectOCIKodoci(kodociPath string) (OCIInspectResult, error) {
	var result OCIInspectResult
	summary, err := ValidateOCIKodoci(kodociPath)
	if err != nil {
		return result, err
	}
	layer := summary.Info.Manifest.Layers[0]
	result = OCIInspectResult{
		Valid:              true,
		SignatureAlgorithm: summary.Info.Manifest.Annotations["com.bilberrysoftware.kod.signature.algorithm"],
		Package: OCIInspectPackage{
			Name:               summary.Info.PackageName,
			Version:            summary.Info.PackageVersion,
			Type:               summary.Info.PackageType,
			Architecture:       summary.Info.Architecture,
			ArchitectureSource: summary.Info.ArchitectureSource,
		},
		Format: OCIInspectFormat{
			Kodpkg:              summary.Info.Manifest.Annotations["com.bilberrysoftware.kod.kodpkg.format"],
			KodpkgFormatVersion: summary.Info.FormatVersion,
			WrapperVersion:      summary.Info.Manifest.Annotations["com.bilberrysoftware.kod.oci.wrapperVersion"],
		},
		Layer: OCIInspectLayer{
			MediaType: layer.MediaType,
			Digest:    summary.Info.LayerDigest,
			Size:      summary.Info.LayerSize,
			Title:     summary.Info.LayerTitle,
		},
		Manifest: OCIInspectManifest{
			MediaType:    summary.Info.Manifest.MediaType,
			Digest:       summary.ManifestDigest,
			Size:         summary.Info.ManifestSize,
			ArtifactType: summary.Info.Manifest.ArtifactType,
		},
		LayoutTag: summary.LayoutTag,
		Created:   summary.Info.Created,
	}
	return result, nil
}

func readOCIKodociSummary(kodociPath string) (OCIKodociSummary, error) {
	var summary OCIKodociSummary
	file, err := os.Open(kodociPath)
	if err != nil {
		return summary, err
	}
	defer file.Close()
	tr := tar.NewReader(file)
	var indexBytes []byte
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return summary, fmt.Errorf("failed to read .kodoci archive: %w", nextErr)
		}
		if err := validateOCITarEntry(header.Name, header.Typeflag); err != nil {
			return summary, err
		}
		if strings.TrimSuffix(header.Name, "/") == "index.json" {
			if indexBytes != nil {
				return summary, fmt.Errorf("duplicate index.json entry")
			}
			indexBytes, err = readSmallTarFile(tr, header, maximumOCIManifestSize)
			if err != nil {
				return summary, err
			}
		}
	}
	if indexBytes == nil {
		return summary, fmt.Errorf("index.json entry is missing")
	}
	index := OCIIndex{}
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return summary, fmt.Errorf("invalid index.json: %w", err)
	}
	if index.SchemaVersion != 2 || index.MediaType != OCIIndexMediaType {
		return summary, fmt.Errorf("invalid index.json schemaVersion or mediaType")
	}
	if len(index.Manifests) != 1 {
		return summary, fmt.Errorf("index.json must contain exactly one manifest, got %d", len(index.Manifests))
	}
	descriptor := index.Manifests[0]
	if descriptor.MediaType != OCIManifestMediaType {
		return summary, fmt.Errorf("unsupported index manifest mediaType %q", descriptor.MediaType)
	}
	manifestHex, err := sha256DigestHex(descriptor.Digest)
	if err != nil {
		return summary, fmt.Errorf("invalid manifest digest: %w", err)
	}
	layoutTag := strings.TrimSpace(descriptor.Annotations["org.opencontainers.image.ref.name"])
	if layoutTag == "" {
		return summary, fmt.Errorf("index.json manifest is missing org.opencontainers.image.ref.name")
	}
	if !ociTagPattern.MatchString(layoutTag) {
		return summary, fmt.Errorf("unsafe or invalid layout tag %q", layoutTag)
	}
	manifestBytes, err := readOCITarBlob(kodociPath, "blobs/sha256/"+manifestHex, maximumOCIManifestSize)
	if err != nil {
		return summary, err
	}
	if int64(len(manifestBytes)) != descriptor.Size {
		return summary, fmt.Errorf("manifest size mismatch: index says %d, blob is %d", descriptor.Size, len(manifestBytes))
	}
	manifestHash := sha256.Sum256(manifestBytes)
	if "sha256:"+hex.EncodeToString(manifestHash[:]) != descriptor.Digest {
		return summary, fmt.Errorf("manifest digest mismatch")
	}
	manifest := OCIManifest{}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return summary, fmt.Errorf("invalid manifest JSON: %w", err)
	}
	info, err := validateOCIManifestContract(manifest)
	if err != nil {
		return summary, err
	}
	if descriptor.ArtifactType != "" && descriptor.ArtifactType != manifest.ArtifactType {
		return summary, fmt.Errorf("index descriptor artifactType does not match manifest")
	}
	info.ManifestDigest = descriptor.Digest
	info.ManifestSize = descriptor.Size
	summary = OCIKodociSummary{
		LayoutTag:      layoutTag,
		ManifestDigest: descriptor.Digest,
		Info:           info,
	}
	return summary, nil
}

// ValidateOCIKodoci fully validates a .kodoci before any registry operation.
// ValidateOCIPushReference validates a destination reference for an OCI push.
func ValidateOCIPushReference(ref string) error {
	return validateRegistryReference(ref, true)
}

// ValidateOCIPullReference validates a source reference for an OCI pull.
func ValidateOCIPullReference(ref string) error {
	return validateRegistryReference(ref, false)
}

// ValidateRegistryConfigPath validates an optional ORAS/Docker-style registry
// authentication config path.
func ValidateRegistryConfigPath(path string) error {
	return checkRegistryConfig(path)
}

func ValidateOCIKodoci(kodociPath string) (OCIKodociSummary, error) {
	absolutePath, err := filepath.Abs(kodociPath)
	if err != nil {
		return OCIKodociSummary{}, fmt.Errorf("failed to resolve .kodoci path: %w", err)
	}
	stat, err := os.Stat(absolutePath)
	if err != nil {
		return OCIKodociSummary{}, fmt.Errorf(".kodoci file %q does not exist: %w", kodociPath, err)
	}
	if !stat.Mode().IsRegular() {
		return OCIKodociSummary{}, fmt.Errorf(".kodoci path %q is not a regular file", kodociPath)
	}
	summary, err := readOCIKodociSummary(absolutePath)
	if err != nil {
		return summary, err
	}
	tempDir, err := os.MkdirTemp("", "kod-oci-validate-*")
	if err != nil {
		return summary, fmt.Errorf("failed to create temporary validation directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if _, err := UnpackOCIKodoci(absolutePath, tempDir); err != nil {
		return summary, err
	}
	return summary, nil
}

func validateRegistryReference(ref string, push bool) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("registry reference is empty")
	}
	if strings.Contains(ref, "://") {
		return fmt.Errorf("registry reference must not contain a URL scheme or credentials")
	}
	if strings.ContainsAny(ref, " \t\r\n\\?#") {
		return fmt.Errorf("registry reference contains unsupported characters: %q", ref)
	}
	for _, r := range ref {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("registry reference contains control characters")
		}
	}
	lastSlash := strings.LastIndex(ref, "/")
	if lastSlash <= 0 || lastSlash == len(ref)-1 {
		return fmt.Errorf("registry reference %q must include a registry and repository", ref)
	}
	if strings.Count(ref, "@") > 1 {
		return fmt.Errorf("registry reference contains multiple '@' characters: %q", ref)
	}
	if at := strings.Index(ref, "@"); at != -1 && at < lastSlash {
		return fmt.Errorf("credentials or userinfo in registry references are not supported")
	}
	lastSegment := ref[lastSlash+1:]
	at := strings.Index(lastSegment, "@")
	if push {
		if at != -1 {
			return fmt.Errorf("push destination must use a tag, not a digest: %q", ref)
		}
		colon := strings.Index(lastSegment, ":")
		if colon == -1 || colon == len(lastSegment)-1 {
			return fmt.Errorf("push destination must include a tag, for example registry/repo:tag: %q", ref)
		}
		tag := lastSegment[colon+1:]
		if !ociTagPattern.MatchString(tag) {
			return fmt.Errorf("invalid tag %q in registry reference", tag)
		}
		return nil
	}
	if at != -1 {
		digest := lastSegment[at+1:]
		if _, err := sha256DigestHex(digest); err != nil {
			return fmt.Errorf("invalid digest in registry reference: %w", err)
		}
		prefix := lastSegment[:at]
		if colon := strings.Index(prefix, ":"); colon != -1 {
			tag := prefix[colon+1:]
			if !ociTagPattern.MatchString(tag) {
				return fmt.Errorf("invalid tag %q in registry reference", tag)
			}
		}
		return nil
	}
	colon := strings.Index(lastSegment, ":")
	if colon == -1 || colon == len(lastSegment)-1 {
		return fmt.Errorf("pull reference must include a tag or digest, for example registry/repo:tag: %q", ref)
	}
	tag := lastSegment[colon+1:]
	if !ociTagPattern.MatchString(tag) {
		return fmt.Errorf("invalid tag %q in registry reference", tag)
	}
	return nil
}

func checkRegistryConfig(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	stat, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("registry config %q cannot be read: %w", path, err)
	}
	if !stat.Mode().IsRegular() {
		return fmt.Errorf("registry config %q is not a regular file", path)
	}
	return nil
}

func buildOrasPushArgs(absKodociPath, layoutTag, destinationRef string, opts OCIRegistryOptions) []string {
	args := []string{"cp", "--from-oci-layout", absKodociPath + ":" + layoutTag}
	if opts.RegistryConfig != "" {
		args = append(args, "--to-registry-config", opts.RegistryConfig)
	}
	if opts.Insecure {
		args = append(args, "--to-insecure")
	}
	if opts.PlainHTTP {
		args = append(args, "--to-plain-http")
	}
	args = append(args, destinationRef)
	return args
}

func buildOrasPullArgs(sourceRef, layoutPath, temporaryTag string, opts OCIRegistryOptions) []string {
	args := []string{"cp", "--to-oci-layout"}
	if opts.RegistryConfig != "" {
		args = append(args, "--from-registry-config", opts.RegistryConfig)
	}
	if opts.Insecure {
		args = append(args, "--from-insecure")
	}
	if opts.PlainHTTP {
		args = append(args, "--from-plain-http")
	}
	args = append(args, sourceRef, layoutPath+":"+temporaryTag)
	return args
}

func runOras(args []string) (string, error) {
	orasExec := exec.Command("oras", args...)
	var output SaveOutput
	output.NoEchoToStdOut = true
	orasExec.Stdout = &output
	orasExec.Stderr = &output
	ConfigureCommand(orasExec)
	if err := orasExec.Run(); err != nil {
		return output.String(), WrapCIError(fmt.Errorf("%v: %s", err, strings.TrimSpace(output.String())), "preconfigure ORAS login or --registry-config before running with --ci (passwords are never passed on the command line)")
	}
	return output.String(), nil
}

func PushOCIKodoci(kodociPath, destinationRef string, opts OCIRegistryOptions) (OCIPushResult, error) {
	var result OCIPushResult
	if err := validateRegistryReference(destinationRef, true); err != nil {
		return result, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return result, err
	}
	absKodociPath, err := filepath.Abs(kodociPath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve .kodoci path: %w", err)
	}
	// Validate the complete local wrapper before any external network-capable tool runs.
	summary, err := ValidateOCIKodoci(absKodociPath)
	if err != nil {
		return result, err
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	args := buildOrasPushArgs(absKodociPath, summary.LayoutTag, destinationRef, opts)
	output, err := runOras(args)
	if err != nil {
		return result, fmt.Errorf("oras push failed: %w", err)
	}
	match := orasDigestPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		return result, fmt.Errorf("could not verify pushed manifest digest from oras output")
	}
	if match[1] != summary.ManifestDigest {
		return result, fmt.Errorf("pushed manifest digest %s does not match local manifest digest %s", match[1], summary.ManifestDigest)
	}
	result = OCIPushResult{
		DestinationRef: destinationRef,
		LayoutTag:      summary.LayoutTag,
		ManifestDigest: summary.ManifestDigest,
		KodpkgDigest:   summary.Info.LayerDigest,
		KodpkgSize:     summary.Info.LayerSize,
		PackageName:    summary.Info.PackageName,
		PackageVersion: summary.Info.PackageVersion,
		Architecture:   summary.Info.Architecture,
	}
	return result, nil
}

func PullOCIKodoci(sourceRef, outputPath string, opts OCIRegistryOptions) (OCIPullResult, error) {
	var result OCIPullResult
	if err := validateRegistryReference(sourceRef, false); err != nil {
		return result, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return result, err
	}
	if strings.TrimSpace(outputPath) != "" {
		absOutput, err := filepath.Abs(outputPath)
		if err != nil {
			return result, fmt.Errorf("failed to resolve output path: %w", err)
		}
		if stat, statErr := os.Stat(absOutput); statErr == nil {
			if stat.IsDir() {
				return result, fmt.Errorf("output path %q is a directory; specify a .kodoci file path", outputPath)
			}
			return result, fmt.Errorf("output file %q already exists", outputPath)
		}
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	tempRoot, err := os.MkdirTemp("", "kod-oci-pull-*")
	if err != nil {
		return result, fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer os.RemoveAll(tempRoot)
	layoutPath := filepath.Join(tempRoot, "layout")
	args := buildOrasPullArgs(sourceRef, layoutPath, "pulled", opts)
	if _, err := runOras(args); err != nil {
		return result, fmt.Errorf("oras pull failed: %w", err)
	}
	info, err := validateOCILayoutDir(layoutPath, true)
	if err != nil {
		return result, fmt.Errorf("pulled OCI layout is invalid: %w", err)
	}
	canonicalTag := layoutTagFor(info.PackageName, info.PackageVersion)
	indexPath := filepath.Join(layoutPath, "index.json")
	indexBytes, err := os.ReadFile(indexPath)
	if err != nil {
		return result, fmt.Errorf("failed to read pulled index.json: %w", err)
	}
	index := OCIIndex{}
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return result, fmt.Errorf("failed to parse pulled index.json: %w", err)
	}
	if len(index.Manifests) != 1 {
		return result, fmt.Errorf("pulled index.json must contain exactly one manifest")
	}
	if index.Manifests[0].Annotations == nil {
		index.Manifests[0].Annotations = map[string]string{}
	}
	index.Manifests[0].Annotations["org.opencontainers.image.ref.name"] = canonicalTag
	updatedIndex, err := json.Marshal(index)
	if err != nil {
		return result, fmt.Errorf("failed to encode pulled index.json: %w", err)
	}
	if err := os.WriteFile(indexPath, updatedIndex, 0o644); err != nil {
		return result, fmt.Errorf("failed to update pulled index.json: %w", err)
	}
	if _, err := validateOCILayoutDir(layoutPath, false); err != nil {
		return result, fmt.Errorf("pulled OCI layout validation failed after tag update: %w", err)
	}

	destinationPath := strings.TrimSpace(outputPath)
	if destinationPath == "" {
		defaultName := "kod-" + info.PackageName + "-" + info.PackageVersion + ".kodoci"
		if err := safeKodociFilename(defaultName); err != nil {
			return result, err
		}
		destinationPath = defaultName
	}
	if opts.PlatformFilename {
		platformOS := runtime.GOOS
		if parsedOS, _, ok := ParsePlatformSuffix(info.LayerTitle); ok {
			platformOS = parsedOS
		}
		platformArch := strings.TrimSpace(info.Architecture)
		if normalized, normErr := normalizeArchitecture(platformArch); normErr == nil {
			platformArch = normalized
		} else {
			platformArch = runtime.GOARCH
		}
		destinationPath = ArchiveFilenameForPlatform(destinationPath, platformOS, platformArch)
		if stat, statErr := os.Stat(destinationPath); statErr == nil {
			if stat.IsDir() {
				return result, fmt.Errorf("output path %q is a directory; specify a .kodoci file path", destinationPath)
			}
			return result, fmt.Errorf("output file %q already exists", destinationPath)
		}
	}
	absDestination, err := filepath.Abs(destinationPath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve output path: %w", err)
	}
	if _, statErr := os.Stat(absDestination); statErr == nil {
		return result, fmt.Errorf("output file %q already exists", destinationPath)
	}
	if err := os.MkdirAll(filepath.Dir(absDestination), 0o755); err != nil {
		return result, fmt.Errorf("failed to create output directory: %w", err)
	}
	tempOutput, err := os.CreateTemp(filepath.Dir(absDestination), ".kodoci-*")
	if err != nil {
		return result, fmt.Errorf("failed to create temporary output file: %w", err)
	}
	tempOutputPath := tempOutput.Name()
	if err := tempOutput.Close(); err != nil {
		_ = os.Remove(tempOutputPath)
		return result, fmt.Errorf("failed to prepare temporary output file: %w", err)
	}
	defer os.Remove(tempOutputPath)
	tarExec := exec.Command("tar", "-C", layoutPath, "-cf", tempOutputPath, "oci-layout", "index.json", "blobs")
	var tarOutput SaveOutput
	tarOutput.NoEchoToStdOut = true
	tarExec.Stdout = &tarOutput
	tarExec.Stderr = &tarOutput
	ConfigureCommand(tarExec)
	if err := tarExec.Run(); err != nil {
		return result, fmt.Errorf("failed to create .kodoci archive: %v: %s", err, strings.TrimSpace(tarOutput.String()))
	}
	if err := os.Chmod(tempOutputPath, 0o644); err != nil {
		return result, fmt.Errorf("failed to set permissions on temporary output: %w", err)
	}
	if err := replaceFile(tempOutputPath, absDestination); err != nil {
		return result, fmt.Errorf("failed to write %q: %w", absDestination, err)
	}
	result = OCIPullResult{
		OutputPath:     absDestination,
		ManifestDigest: info.ManifestDigest,
		KodpkgDigest:   info.LayerDigest,
		KodpkgSize:     info.LayerSize,
		PackageName:    info.PackageName,
		PackageVersion: info.PackageVersion,
		Architecture:   info.Architecture,
	}
	return result, nil
}

func safeKodociFilename(filename string) error {
	if filename == "" {
		return fmt.Errorf("empty .kodoci filename")
	}
	if strings.ContainsAny(filename, `/\`) || filename == "." || filename == ".." || strings.Contains(filename, "..") {
		return fmt.Errorf("unsafe .kodoci filename %q", filename)
	}
	if strings.HasPrefix(filename, ".") {
		return fmt.Errorf("unsafe .kodoci filename %q", filename)
	}
	if !strings.HasSuffix(filename, ".kodoci") {
		return fmt.Errorf(".kodoci filename %q must end with .kodoci", filename)
	}
	if pathBase(filename) != filename {
		return fmt.Errorf(".kodoci filename %q must be a basename", filename)
	}
	return nil
}

func pathBase(filename string) string {
	if idx := strings.LastIndexAny(filename, `/\`); idx != -1 {
		return filename[idx+1:]
	}
	return filename
}
