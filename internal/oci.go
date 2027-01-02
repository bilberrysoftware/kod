/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kod/internal/supplychain"
	"kod/types"
)

const (
	OCIManifestMediaType          = "application/vnd.oci.image.manifest.v1+json"
	OCIIndexMediaType             = "application/vnd.oci.image.index.v1+json"
	OCIArtifactTypeKodPackage     = "application/vnd.bilberrysoftware.kod.package.v1"
	OCIConfigMediaTypeEmpty       = "application/vnd.oci.empty.v1+json"
	OCIConfigEmptyDigest          = "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	OCIConfigEmptySize            = 2
	OCILayerMediaTypeKodpkg       = "application/vnd.bilberrysoftware.kod.kodpkg.v1.tar+xz"
	OCILayoutVersion              = "1.0.0"
	OCIWrapperVersion             = "1"
	defaultKodpkgFormatVersion    = types.KodpkgLegacyFormatVersion
	maximumOCIManifestSize        = 4 * 1024 * 1024
	maximumContainerJSONEntrySize = 2 * 1024 * 1024
)

type OCIDescriptor struct {
	MediaType    string            `json:"mediaType"`
	Digest       string            `json:"digest"`
	Size         int64             `json:"size"`
	Annotations  map[string]string `json:"annotations,omitempty"`
	ArtifactType string            `json:"artifactType,omitempty"`
	Data         string            `json:"data,omitempty"`
}

type OCIManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	ArtifactType  string            `json:"artifactType,omitempty"`
	Config        OCIDescriptor     `json:"config"`
	Layers        []OCIDescriptor   `json:"layers"`
	Annotations   map[string]string `json:"annotations,omitempty"`
}

type OCIIndex struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	Manifests     []OCIDescriptor   `json:"manifests"`
	Annotations   map[string]string `json:"annotations,omitempty"`
}

type OCILayout struct {
	ImageLayoutVersion string `json:"imageLayoutVersion"`
}

type OCIPackOptions struct {
	Architecture       string
	ArchitectureSource string
	CreatorVersion     string
	// PlatformFilename appends -<os>-<arch> before the output extension,
	// replacing any existing recognised platform suffix. Command callers set
	// this; internal callers retain exact output path behaviour by default.
	PlatformFilename bool
}

type OCIPackResult struct {
	OutputPath          string
	LayoutTag           string
	ManifestDigest      string
	PackageName         string
	PackageVersion      string
	Architecture        string
	ArchitectureSource  string
	KodpkgDigest        string
	KodpkgSize          int64
	KodpkgFormatVersion string
}

type OCILayoutInfo struct {
	Manifest           OCIManifest
	ManifestDigest     string
	ManifestSize       int64
	LayerDigest        string
	LayerSize          int64
	PackageName        string
	PackageVersion     string
	PackageType        string
	Architecture       string
	ArchitectureSource string
	LayerTitle         string
	FormatVersion      string
	Created            string
}

type kodpkgMetadata struct {
	Format             string                 `yaml:"format,omitempty"`
	Type               string                 `yaml:"type"`
	Name               string                 `yaml:"name"`
	Version            string                 `yaml:"version"`
	Sources            []string               `yaml:"sources,omitempty"`
	Containers         []types.ContainerImage `yaml:"containers,omitempty"`
	Arch               string                 `yaml:"arch,omitempty"`
	Architecture       string                 `yaml:"architecture,omitempty"`
	FormatVersion      string                 `yaml:"formatVersion,omitempty"`
	Platform           string                 `yaml:"platform,omitempty"`
	SignatureAlgorithm string                 `yaml:"signatureAlgorithm,omitempty"`
}

func CheckOrasVersion() error {
	orasPath, err := exec.LookPath("oras")
	if err != nil {
		return fmt.Errorf("oras CLI (minimum v1.5.0) not found on PATH; install the official ORAS release and retry")
	}
	versionCmd := exec.Command(orasPath, "version")
	ConfigureCommand(versionCmd)
	output, err := versionCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to run oras version: %v: %s", err, strings.TrimSpace(string(output)))
	}
	major, minor, _, versionText, err := parseOrasVersion(string(output))
	if err != nil {
		return fmt.Errorf("could not parse oras version output: %v", err)
	}
	if major < 1 || (major == 1 && minor < 5) {
		return fmt.Errorf("oras version %s is too old; minimum required is v1.5.0", versionText)
	}
	return nil
}

func parseOrasVersion(output string) (int, int, int, string, error) {
	re := regexp.MustCompile(`(?m)^Version:\s+v?(\d+)\.(\d+)\.(\d+)`)
	m := re.FindStringSubmatch(output)
	if len(m) != 4 {
		return 0, 0, 0, "", fmt.Errorf("no Version: x.y.z line found")
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, "", fmt.Errorf("invalid version components")
	}
	return major, minor, patch, fmt.Sprintf("%d.%d.%d", major, minor, patch), nil
}

// ValidateOCIArchitecture validates a user-supplied architecture value for OCI
// wrapper metadata. It accepts the same aliases as the OCI packer.
func ValidateOCIArchitecture(arch string) error {
	_, err := normalizeArchitecture(arch)
	return err
}

// NormalizeArchitecture returns the canonical architecture name accepted by
// OCI wrapper metadata and platform selection.
func NormalizeArchitecture(arch string) (string, error) {
	return normalizeArchitecture(arch)
}

func normalizeArchitecture(arch string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(arch))
	switch value {
	case "x86_64", "x86-64":
		value = "amd64"
	case "aarch64":
		value = "arm64"
	}
	switch value {
	case "amd64", "arm64", "arm", "386", "ppc64le", "s390x", "riscv64", "loong64", "mips", "mipsle", "mips64", "mips64le", "wasm", "multi":
		return value, nil
	default:
		return "", fmt.Errorf("unsupported architecture %q", arch)
	}
}

func ociCreatedTimestamp() (string, error) {
	if value := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); value != "" {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid SOURCE_DATE_EPOCH %q: %w", value, err)
		}
		return time.Unix(seconds, 0).UTC().Format(time.RFC3339), nil
	}
	return time.Now().UTC().Format(time.RFC3339), nil
}

func readKodpkgMetadata(packagePath string) (kodpkgMetadata, string, error) {
	folderName, err := GetFirstSubfolderFast(packagePath)
	if err != nil {
		return kodpkgMetadata{}, "", fmt.Errorf("failed to list kodpkg archive: %w", err)
	}
	folderName = strings.TrimRight(strings.TrimSpace(folderName), "/")
	if folderName == "" {
		return kodpkgMetadata{}, "", fmt.Errorf("archive has no top-level folder; not a valid .kodpkg")
	}
	var output SaveOutput
	output.NoEchoToStdOut = true
	cmd := exec.Command("tar", "-xJf", packagePath, "-O", folderName+"/kod-package.yaml")
	cmd.Stdout = &output
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ConfigureCommand(cmd)
	if err := cmd.Run(); err != nil {
		return kodpkgMetadata{}, "", fmt.Errorf("failed to read kod-package.yaml from archive: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	meta := kodpkgMetadata{}
	if err := yaml.Unmarshal(output.SavedOutput, &meta); err != nil {
		return kodpkgMetadata{}, "", fmt.Errorf("failed to parse kod-package.yaml: %w", err)
	}
	if strings.TrimSpace(meta.Name) == "" || strings.TrimSpace(meta.Version) == "" || strings.TrimSpace(meta.Type) == "" {
		return kodpkgMetadata{}, "", fmt.Errorf("kod-package.yaml is missing required name, version or type")
	}
	expectedFolder := "kod-" + meta.Name + "-" + meta.Version
	if folderName != expectedFolder {
		return kodpkgMetadata{}, "", fmt.Errorf("archive top-level folder %q does not match kod-package.yaml (expected %q)", folderName, expectedFolder)
	}
	if strings.TrimSpace(meta.Format) == "" || meta.Format == "kodpkg" {
		meta.Format = types.KodpkgFormat
	}
	if strings.TrimSpace(meta.FormatVersion) == "" {
		meta.FormatVersion = defaultKodpkgFormatVersion
	}
	if meta.Format != types.KodpkgFormat {
		return kodpkgMetadata{}, "", fmt.Errorf("unsupported kod-package format %q", meta.Format)
	}
	if meta.FormatVersion != types.KodpkgFormatVersion && meta.FormatVersion != types.KodpkgLegacyFormatVersion {
		return kodpkgMetadata{}, "", fmt.Errorf("unsupported kod-package formatVersion %q", meta.FormatVersion)
	}
	return meta, folderName, nil
}

// KodpkgPackageType reads the package type from a .kodpkg archive metadata file.
func KodpkgPackageType(packagePath string) (string, error) {
	meta, _, err := readKodpkgMetadata(packagePath)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(meta.Type), nil
}

func resolveArchitecture(meta kodpkgMetadata, opts OCIPackOptions, packagePath, folderName string) (string, string, error) {
	explicitArch := ""
	if strings.TrimSpace(opts.Architecture) != "" {
		arch, err := normalizeArchitecture(opts.Architecture)
		if err != nil {
			return "", "", fmt.Errorf("invalid --arch value: %w", err)
		}
		explicitArch = arch
	}
	if strings.TrimSpace(meta.Arch) != "" {
		arch, err := normalizeArchitecture(meta.Arch)
		if err != nil {
			return "", "", fmt.Errorf("invalid architecture %q in package metadata: %w", meta.Arch, err)
		}
		if explicitArch != "" {
			if explicitArch != arch {
				return "", "", fmt.Errorf("--arch %q conflicts with package metadata arch %q", explicitArch, arch)
			}
			source := strings.TrimSpace(opts.ArchitectureSource)
			if source == "" {
				source = "flag"
			}
			return arch, source, nil
		}
		return arch, "metadata", nil
	}
	if explicitArch != "" {
		source := strings.TrimSpace(opts.ArchitectureSource)
		if source == "" {
			source = "flag"
		}
		return explicitArch, source, nil
	}
	if strings.TrimSpace(meta.Architecture) != "" {
		arch, err := normalizeArchitecture(meta.Architecture)
		if err != nil {
			return "", "", fmt.Errorf("invalid architecture %q in package metadata: %w", meta.Architecture, err)
		}
		return arch, "metadata", nil
	}
	architectures, err := containerArchitectures(packagePath, folderName)
	if err != nil {
		return "", "", fmt.Errorf("architecture could not be inferred from package metadata or container images (%v); pass --arch <architecture>", err)
	}
	if len(architectures) == 0 {
		return "", "", fmt.Errorf("architecture could not be inferred from package metadata or container images; pass --arch <architecture>")
	}
	if len(architectures) > 1 {
		return "", "", fmt.Errorf("container images contain multiple architectures (%s); pass --arch <architecture>", strings.Join(architectures, ", "))
	}
	arch, err := normalizeArchitecture(architectures[0])
	if err != nil {
		return "", "", fmt.Errorf("container image architecture is unsupported: %w", err)
	}
	return arch, "containers", nil
}

func containerArchitectures(packagePath, folderName string) ([]string, error) {
	var listOutput SaveOutput
	listOutput.NoEchoToStdOut = true
	listExec := exec.Command("tar", "-tJf", packagePath)
	listExec.Stdout = &listOutput
	var listStderr bytes.Buffer
	listExec.Stderr = &listStderr
	ConfigureCommand(listExec)
	if err := listExec.Run(); err != nil {
		return nil, fmt.Errorf("failed listing archive entries: %v: %s", err, strings.TrimSpace(listStderr.String()))
	}
	prefix := folderName + "/containers/"
	entries := []string{}
	for _, line := range strings.Split(listOutput.String(), "\n") {
		entry := strings.TrimSpace(line)
		if entry != "" && strings.HasPrefix(entry, prefix) && strings.HasSuffix(entry, ".tar") {
			entries = append(entries, entry)
		}
	}
	found := map[string]struct{}{}
	for _, entry := range entries {
		archs, err := containerArchiveArchitectures(packagePath, entry)
		if err != nil {
			return nil, err
		}
		for _, a := range archs {
			found[a] = struct{}{}
		}
	}
	result := make([]string, 0, len(found))
	for a := range found {
		result = append(result, a)
	}
	sort.Strings(result)
	return result, nil
}

func containerArchiveArchitectures(packagePath, entry string) ([]string, error) {
	cmd := exec.Command("tar", "-xJf", packagePath, "-O", entry)
	ConfigureCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	tr := tar.NewReader(stdout)
	jsonFiles := map[string][]byte{}
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			_ = cmd.Wait()
			return nil, fmt.Errorf("reading container archive %s: %w", entry, nextErr)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if hdr.Size <= 0 || hdr.Size > maximumContainerJSONEntrySize {
			continue
		}
		base := strings.ToLower(path.Base(hdr.Name))
		isBlob := strings.HasPrefix(filepath.ToSlash(hdr.Name), "blobs/sha256/")
		if base != "manifest.json" && !strings.HasSuffix(base, ".json") && !isBlob {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(tr, maximumContainerJSONEntrySize))
		if readErr != nil {
			_ = cmd.Wait()
			return nil, fmt.Errorf("reading %s from container archive %s: %w", hdr.Name, entry, readErr)
		}
		jsonFiles[hdr.Name] = data
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("extracting container archive %s failed: %v: %s", entry, err, strings.TrimSpace(stderr.String()))
	}

	archs := map[string]struct{}{}
	if manifestData, ok := jsonFiles["manifest.json"]; ok {
		var manifests []struct {
			Config string `json:"Config"`
		}
		if json.Unmarshal(manifestData, &manifests) == nil {
			for _, manifest := range manifests {
				if manifest.Config == "" {
					continue
				}
				if data, ok := jsonFiles[manifest.Config]; ok {
					addArchitectureFromJSON(data, archs)
					continue
				}
				for name, data := range jsonFiles {
					if path.Base(name) == path.Base(manifest.Config) {
						addArchitectureFromJSON(data, archs)
					}
				}
			}
		}
	}
	if indexData, ok := jsonFiles["index.json"]; ok {
		var index struct {
			Manifests []struct {
				Platform struct {
					Architecture string `json:"architecture"`
				} `json:"platform"`
			} `json:"manifests"`
		}
		if json.Unmarshal(indexData, &index) == nil {
			for _, manifest := range index.Manifests {
				arch := strings.ToLower(strings.TrimSpace(manifest.Platform.Architecture))
				if arch != "" {
					archs[arch] = struct{}{}
				}
			}
		}
	}
	if len(archs) == 0 {
		for _, data := range jsonFiles {
			addArchitectureFromJSON(data, archs)
		}
	}
	if len(archs) == 0 {
		return nil, fmt.Errorf("no architecture field found in container archive %s", entry)
	}
	result := make([]string, 0, len(archs))
	for a := range archs {
		result = append(result, a)
	}
	sort.Strings(result)
	return result, nil
}

func addArchitectureFromJSON(data []byte, archs map[string]struct{}) {
	var obj map[string]interface{}
	if json.Unmarshal(data, &obj) != nil {
		return
	}
	if arch, ok := obj["architecture"].(string); ok {
		arch = strings.ToLower(strings.TrimSpace(arch))
		if arch != "" {
			archs[arch] = struct{}{}
		}
	}
}

func buildOCIAnnotations(meta kodpkgMetadata, arch, archSource, layerDigest string, layerSize int64, filename, creatorVersion, created string) map[string]string {
	annotations := map[string]string{
		"org.opencontainers.image.title":                      "kod-" + meta.Name + "-" + meta.Version,
		"org.opencontainers.image.version":                    meta.Version,
		"org.opencontainers.image.created":                    created,
		"com.bilberrysoftware.kod.oci.wrapperVersion":         OCIWrapperVersion,
		"com.bilberrysoftware.kod.kodpkg.format":              "kodpkg",
		"com.bilberrysoftware.kod.kodpkg.formatVersion":       meta.FormatVersion,
		"com.bilberrysoftware.kod.kodpkg.filename":            filename,
		"com.bilberrysoftware.kod.kodpkg.digest":              layerDigest,
		"com.bilberrysoftware.kod.kodpkg.size":                strconv.FormatInt(layerSize, 10),
		"com.bilberrysoftware.kod.package.name":               meta.Name,
		"com.bilberrysoftware.kod.package.version":            meta.Version,
		"com.bilberrysoftware.kod.package.type":               meta.Type,
		"com.bilberrysoftware.kod.package.architecture":       arch,
		"com.bilberrysoftware.kod.package.architectureSource": archSource,
		"com.bilberrysoftware.kod.creator.name":               "kod",
		"com.bilberrysoftware.kod.creator.version":            nonEmptyOr(creatorVersion, "unknown"),
		"com.bilberrysoftware.kod.package.containerCount":     strconv.Itoa(len(meta.Containers)),
	}
	if len(meta.Sources) > 0 {
		if encoded, err := json.Marshal(meta.Sources); err == nil {
			annotations["com.bilberrysoftware.kod.package.sources"] = string(encoded)
		}
	}
	if platform := strings.TrimSpace(meta.Platform); platform != "" {
		annotations["com.bilberrysoftware.kod.package.platform"] = platform
	}
	if signatureAlgorithm := strings.TrimSpace(meta.SignatureAlgorithm); signatureAlgorithm != "" {
		annotations[supplychain.OCIAnnotationSignatureAlgorithm] = signatureAlgorithm
	}
	return annotations
}

func nonEmptyOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func buildOCIManifest(layerDigest string, layerSize int64, filename string, annotations map[string]string) OCIManifest {
	return OCIManifest{
		SchemaVersion: 2,
		MediaType:     OCIManifestMediaType,
		ArtifactType:  OCIArtifactTypeKodPackage,
		Config: OCIDescriptor{
			MediaType: OCIConfigMediaTypeEmpty,
			Digest:    OCIConfigEmptyDigest,
			Size:      OCIConfigEmptySize,
		},
		Layers: []OCIDescriptor{
			{
				MediaType: OCILayerMediaTypeKodpkg,
				Digest:    layerDigest,
				Size:      layerSize,
				Annotations: map[string]string{
					"org.opencontainers.image.title": filename,
				},
			},
		},
		Annotations: annotations,
	}
}

func layoutTagFor(name, version string) string {
	tag := "kod-" + name + "-" + version
	var builder strings.Builder
	for i, r := range tag {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !valid {
			r = '-'
		}
		if i == 0 && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			builder.WriteRune('_')
		}
		builder.WriteRune(r)
	}
	result := builder.String()
	if len(result) > 128 {
		result = result[:128]
	}
	if result == "" {
		return "kod"
	}
	return result
}

func sha256File(filename string) (string, int64, error) {
	file, err := os.Open(filename)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), size, nil
}

func safeKodpkgFilename(filename string) error {
	if filename == "" {
		return fmt.Errorf("empty layer filename")
	}
	if strings.ContainsAny(filename, `/\`) || filename == "." || filename == ".." || strings.Contains(filename, "..") {
		return fmt.Errorf("unsafe layer filename %q", filename)
	}
	if strings.HasPrefix(filename, ".") {
		return fmt.Errorf("unsafe layer filename %q", filename)
	}
	if !strings.HasSuffix(filename, ".kodpkg") {
		return fmt.Errorf("layer filename %q must end with .kodpkg", filename)
	}
	if path.Base(filename) != filename || filepath.Base(filename) != filename {
		return fmt.Errorf("layer filename %q must be a basename", filename)
	}
	return nil
}

func sha256DigestHex(digest string) (string, error) {
	if !strings.HasPrefix(digest, "sha256:") {
		return "", fmt.Errorf("unsupported digest %q (expected sha256:...)", digest)
	}
	hexPart := strings.TrimPrefix(digest, "sha256:")
	if len(hexPart) != 64 {
		return "", fmt.Errorf("invalid sha256 digest %q", digest)
	}
	if _, err := hex.DecodeString(hexPart); err != nil {
		return "", fmt.Errorf("invalid sha256 digest %q: %w", digest, err)
	}
	return strings.ToLower(hexPart), nil
}

func validateOCIManifestContract(manifest OCIManifest) (OCILayoutInfo, error) {
	info := OCILayoutInfo{Manifest: manifest}
	if manifest.SchemaVersion != 2 {
		return info, fmt.Errorf("manifest schemaVersion must be 2, got %d", manifest.SchemaVersion)
	}
	if manifest.MediaType != OCIManifestMediaType {
		return info, fmt.Errorf("manifest mediaType %q is not %q", manifest.MediaType, OCIManifestMediaType)
	}
	if manifest.ArtifactType != OCIArtifactTypeKodPackage {
		return info, fmt.Errorf("unsupported artifactType %q", manifest.ArtifactType)
	}
	if manifest.Config.MediaType != OCIConfigMediaTypeEmpty || manifest.Config.Digest != OCIConfigEmptyDigest || manifest.Config.Size != OCIConfigEmptySize {
		return info, fmt.Errorf("manifest config is not the OCI empty descriptor")
	}
	if len(manifest.Layers) != 1 {
		return info, fmt.Errorf("wrapper v1 must have exactly one layer, got %d", len(manifest.Layers))
	}
	layer := manifest.Layers[0]
	if layer.MediaType != OCILayerMediaTypeKodpkg {
		return info, fmt.Errorf("unsupported layer mediaType %q", layer.MediaType)
	}
	if _, err := sha256DigestHex(layer.Digest); err != nil {
		return info, fmt.Errorf("invalid layer digest: %w", err)
	}
	if layer.Size <= 0 {
		return info, fmt.Errorf("layer size must be positive, got %d", layer.Size)
	}
	title := layer.Annotations["org.opencontainers.image.title"]
	if err := safeKodpkgFilename(title); err != nil {
		return info, err
	}
	required := []string{
		"org.opencontainers.image.title",
		"org.opencontainers.image.version",
		"org.opencontainers.image.created",
		"com.bilberrysoftware.kod.oci.wrapperVersion",
		"com.bilberrysoftware.kod.kodpkg.format",
		"com.bilberrysoftware.kod.kodpkg.formatVersion",
		"com.bilberrysoftware.kod.kodpkg.filename",
		"com.bilberrysoftware.kod.kodpkg.digest",
		"com.bilberrysoftware.kod.kodpkg.size",
		"com.bilberrysoftware.kod.package.name",
		"com.bilberrysoftware.kod.package.version",
		"com.bilberrysoftware.kod.package.type",
		"com.bilberrysoftware.kod.package.architecture",
		"com.bilberrysoftware.kod.package.architectureSource",
		"com.bilberrysoftware.kod.creator.name",
		"com.bilberrysoftware.kod.creator.version",
	}
	for _, key := range required {
		if strings.TrimSpace(manifest.Annotations[key]) == "" {
			return info, fmt.Errorf("manifest is missing required annotation %q", key)
		}
	}
	if manifest.Annotations["com.bilberrysoftware.kod.oci.wrapperVersion"] != OCIWrapperVersion {
		return info, fmt.Errorf("unsupported wrapperVersion %q", manifest.Annotations["com.bilberrysoftware.kod.oci.wrapperVersion"])
	}
	if manifest.Annotations["com.bilberrysoftware.kod.kodpkg.format"] != "kodpkg" {
		return info, fmt.Errorf("unsupported kodpkg format %q", manifest.Annotations["com.bilberrysoftware.kod.kodpkg.format"])
	}
	if manifest.Annotations["com.bilberrysoftware.kod.kodpkg.digest"] != layer.Digest {
		return info, fmt.Errorf("kodpkg digest annotation does not match layer digest")
	}
	if manifest.Annotations["com.bilberrysoftware.kod.kodpkg.size"] != strconv.FormatInt(layer.Size, 10) {
		return info, fmt.Errorf("kodpkg size annotation does not match layer size")
	}
	if manifest.Annotations["com.bilberrysoftware.kod.kodpkg.filename"] != title {
		return info, fmt.Errorf("kodpkg filename annotation does not match layer title")
	}
	if manifest.Annotations["org.opencontainers.image.version"] != manifest.Annotations["com.bilberrysoftware.kod.package.version"] {
		return info, fmt.Errorf("image version annotation does not match package version")
	}
	expectedTitle := "kod-" + manifest.Annotations["com.bilberrysoftware.kod.package.name"] + "-" + manifest.Annotations["com.bilberrysoftware.kod.package.version"]
	if manifest.Annotations["org.opencontainers.image.title"] != expectedTitle {
		return info, fmt.Errorf("image title annotation does not match package name and version")
	}
	if _, err := normalizeArchitecture(manifest.Annotations["com.bilberrysoftware.kod.package.architecture"]); err != nil {
		return info, fmt.Errorf("invalid package architecture annotation: %w", err)
	}
	info.LayerDigest = layer.Digest
	info.LayerSize = layer.Size
	info.PackageName = manifest.Annotations["com.bilberrysoftware.kod.package.name"]
	info.PackageVersion = manifest.Annotations["com.bilberrysoftware.kod.package.version"]
	info.PackageType = manifest.Annotations["com.bilberrysoftware.kod.package.type"]
	info.Architecture = manifest.Annotations["com.bilberrysoftware.kod.package.architecture"]
	info.ArchitectureSource = manifest.Annotations["com.bilberrysoftware.kod.package.architectureSource"]
	info.LayerTitle = title
	info.FormatVersion = manifest.Annotations["com.bilberrysoftware.kod.kodpkg.formatVersion"]
	info.Created = manifest.Annotations["org.opencontainers.image.created"]
	return info, nil
}

func validateOCILayoutDir(layoutDir string, verifyLayerHash bool) (OCILayoutInfo, error) {
	var info OCILayoutInfo
	layoutBytes, err := os.ReadFile(filepath.Join(layoutDir, "oci-layout"))
	if err != nil {
		return info, fmt.Errorf("failed to read oci-layout: %w", err)
	}
	layout := OCILayout{}
	if err := json.Unmarshal(layoutBytes, &layout); err != nil {
		return info, fmt.Errorf("invalid oci-layout: %w", err)
	}
	if layout.ImageLayoutVersion != OCILayoutVersion {
		return info, fmt.Errorf("unsupported OCI layout version %q", layout.ImageLayoutVersion)
	}
	indexBytes, err := os.ReadFile(filepath.Join(layoutDir, "index.json"))
	if err != nil {
		return info, fmt.Errorf("failed to read index.json: %w", err)
	}
	index := OCIIndex{}
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return info, fmt.Errorf("invalid index.json: %w", err)
	}
	if index.SchemaVersion != 2 || index.MediaType != OCIIndexMediaType {
		return info, fmt.Errorf("invalid index.json schemaVersion or mediaType")
	}
	if len(index.Manifests) != 1 {
		return info, fmt.Errorf("index.json must contain exactly one manifest, got %d", len(index.Manifests))
	}
	descriptor := index.Manifests[0]
	if descriptor.MediaType != OCIManifestMediaType {
		return info, fmt.Errorf("unsupported index manifest mediaType %q", descriptor.MediaType)
	}
	manifestHex, err := sha256DigestHex(descriptor.Digest)
	if err != nil {
		return info, fmt.Errorf("invalid manifest digest: %w", err)
	}
	if descriptor.Size <= 0 || descriptor.Size > maximumOCIManifestSize {
		return info, fmt.Errorf("invalid manifest size %d", descriptor.Size)
	}
	manifestPath := filepath.Join(layoutDir, "blobs", "sha256", manifestHex)
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return info, fmt.Errorf("failed to read manifest blob: %w", err)
	}
	if int64(len(manifestBytes)) != descriptor.Size {
		return info, fmt.Errorf("manifest size mismatch: index says %d, blob is %d", descriptor.Size, len(manifestBytes))
	}
	manifestHash := sha256.Sum256(manifestBytes)
	if "sha256:"+hex.EncodeToString(manifestHash[:]) != descriptor.Digest {
		return info, fmt.Errorf("manifest digest mismatch")
	}
	manifest := OCIManifest{}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return info, fmt.Errorf("invalid manifest JSON: %w", err)
	}
	info, err = validateOCIManifestContract(manifest)
	if err != nil {
		return info, err
	}
	info.ManifestDigest = descriptor.Digest
	info.ManifestSize = descriptor.Size
	if descriptor.ArtifactType != "" && descriptor.ArtifactType != manifest.ArtifactType {
		return info, fmt.Errorf("index descriptor artifactType does not match manifest")
	}
	configHex, err := sha256DigestHex(manifest.Config.Digest)
	if err != nil {
		return info, fmt.Errorf("invalid config digest: %w", err)
	}
	configPath := filepath.Join(layoutDir, "blobs", "sha256", configHex)
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		return info, fmt.Errorf("failed to read config blob: %w", err)
	}
	if int64(len(configBytes)) != manifest.Config.Size {
		return info, fmt.Errorf("config size mismatch")
	}
	configHash := sha256.Sum256(configBytes)
	if "sha256:"+hex.EncodeToString(configHash[:]) != manifest.Config.Digest || string(configBytes) != "{}" {
		return info, fmt.Errorf("config blob is not the expected empty JSON object")
	}
	layerHex, err := sha256DigestHex(manifest.Layers[0].Digest)
	if err != nil {
		return info, fmt.Errorf("invalid layer digest: %w", err)
	}
	layerPath := filepath.Join(layoutDir, "blobs", "sha256", layerHex)
	layerStat, err := os.Stat(layerPath)
	if err != nil {
		return info, fmt.Errorf("failed to stat layer blob: %w", err)
	}
	if !layerStat.Mode().IsRegular() {
		return info, fmt.Errorf("layer blob is not a regular file")
	}
	if layerStat.Size() != manifest.Layers[0].Size {
		return info, fmt.Errorf("layer size mismatch: manifest says %d, blob is %d", manifest.Layers[0].Size, layerStat.Size())
	}
	if verifyLayerHash {
		digest, size, err := sha256File(layerPath)
		if err != nil {
			return info, fmt.Errorf("failed to hash layer blob: %w", err)
		}
		if digest != manifest.Layers[0].Digest || size != manifest.Layers[0].Size {
			return info, fmt.Errorf("layer digest/size mismatch")
		}
	}
	return info, nil
}

func sortedAnnotationKeys(annotations map[string]string) []string {
	keys := make([]string, 0, len(annotations))
	for key := range annotations {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func PackOCIFromKodpkg(packagePath, outputPath string, opts OCIPackOptions) (OCIPackResult, error) {
	var result OCIPackResult
	absPackagePath, err := filepath.Abs(packagePath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve package path: %w", err)
	}
	packageStat, err := os.Stat(absPackagePath)
	if err != nil {
		return result, fmt.Errorf("package %q does not exist: %w", packagePath, err)
	}
	if !packageStat.Mode().IsRegular() {
		return result, fmt.Errorf("package %q is not a regular file", packagePath)
	}
	filename := filepath.Base(absPackagePath)
	if err := safeKodpkgFilename(filename); err != nil {
		return result, err
	}
	meta, folderName, err := readKodpkgMetadata(absPackagePath)
	if err != nil {
		return result, err
	}
	architecture, architectureSource, err := resolveArchitecture(meta, opts, absPackagePath, folderName)
	if err != nil {
		return result, err
	}
	layerDigest, layerSize, err := sha256File(absPackagePath)
	if err != nil {
		return result, fmt.Errorf("failed to hash package: %w", err)
	}
	created, err := ociCreatedTimestamp()
	if err != nil {
		return result, err
	}
	if opts.PlatformFilename {
		if strings.TrimSpace(outputPath) == "" {
			outputPath = strings.TrimSuffix(absPackagePath, filepath.Ext(absPackagePath)) + ".kodoci"
		}
		outputPath = ArchiveFilenameForPlatform(outputPath, PlatformOSFromFilenameOrDefault(absPackagePath), architecture)
	} else if strings.TrimSpace(outputPath) == "" {
		outputPath = strings.TrimSuffix(absPackagePath, filepath.Ext(absPackagePath)) + ".kodoci"
	}
	absOutputPath, err := filepath.Abs(outputPath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve output path: %w", err)
	}
	if stat, statErr := os.Stat(absOutputPath); statErr == nil && stat.IsDir() {
		return result, fmt.Errorf("output path %q is a directory; specify a .kodoci file path", outputPath)
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Dir(absOutputPath), 0o755); err != nil {
		return result, fmt.Errorf("failed to create output directory: %w", err)
	}
	annotations := buildOCIAnnotations(meta, architecture, architectureSource, layerDigest, layerSize, filename, opts.CreatorVersion, created)
	layoutTag := layoutTagFor(meta.Name, meta.Version)

	layoutDir, err := os.MkdirTemp("", "kod-oci-layout-")
	if err != nil {
		return result, fmt.Errorf("failed to create temporary OCI layout directory: %w", err)
	}
	defer os.RemoveAll(layoutDir)
	if err := os.MkdirAll(layoutDir, 0o755); err != nil {
		return result, fmt.Errorf("failed to prepare temporary OCI layout directory: %w", err)
	}

	args := []string{"push", "--oci-layout", layoutDir + ":" + layoutTag, "--artifact-type", OCIArtifactTypeKodPackage}
	for _, key := range sortedAnnotationKeys(annotations) {
		args = append(args, "--annotation", key+"="+annotations[key])
	}
	args = append(args, filename+":"+OCILayerMediaTypeKodpkg)
	orasExec := exec.Command("oras", args...)
	orasExec.Dir = filepath.Dir(absPackagePath)
	var orasOutput SaveOutput
	orasOutput.NoEchoToStdOut = true
	orasExec.Stdout = &orasOutput
	orasExec.Stderr = &orasOutput
	ConfigureCommand(orasExec)
	if err := orasExec.Run(); err != nil {
		return result, fmt.Errorf("oras push to OCI layout failed: %v: %s", err, strings.TrimSpace(orasOutput.String()))
	}
	info, err := validateOCILayoutDir(layoutDir, false)
	if err != nil {
		return result, fmt.Errorf("generated OCI layout is invalid: %w", err)
	}
	if _, err := supplychain.WriteSumfile(layoutDir); err != nil {
		return result, fmt.Errorf("failed to write outer OCI layout sumfile: %w", err)
	}

	tempOutput, err := os.CreateTemp(filepath.Dir(absOutputPath), ".kodoci-*")
	if err != nil {
		return result, fmt.Errorf("failed to create temporary output file: %w", err)
	}
	tempOutputPath := tempOutput.Name()
	if err := tempOutput.Close(); err != nil {
		_ = os.Remove(tempOutputPath)
		return result, fmt.Errorf("failed to prepare temporary output file: %w", err)
	}
	defer os.Remove(tempOutputPath)

	tarExec := exec.Command("tar", "-C", layoutDir, "-cf", tempOutputPath, "oci-layout", "index.json", "blobs", supplychain.SumfileName)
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
	if err := replaceFile(tempOutputPath, absOutputPath); err != nil {
		return result, fmt.Errorf("failed to write %q: %w", absOutputPath, err)
	}
	result = OCIPackResult{
		OutputPath:          absOutputPath,
		LayoutTag:           layoutTag,
		ManifestDigest:      info.ManifestDigest,
		PackageName:         meta.Name,
		PackageVersion:      meta.Version,
		Architecture:        architecture,
		ArchitectureSource:  architectureSource,
		KodpkgDigest:        layerDigest,
		KodpkgSize:          layerSize,
		KodpkgFormatVersion: meta.FormatVersion,
	}
	return result, nil
}

func replaceFile(sourcePath, destinationPath string) error {
	if err := os.Rename(sourcePath, destinationPath); err == nil {
		return nil
	}
	if _, err := os.Stat(destinationPath); err == nil {
		if removeErr := os.Remove(destinationPath); removeErr != nil {
			return removeErr
		}
		return os.Rename(sourcePath, destinationPath)
	}
	return os.Rename(sourcePath, destinationPath)
}

func validateOCITarEntry(name string, typeflag byte) error {
	clean := strings.TrimSuffix(name, "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return fmt.Errorf("unsafe tar entry name %q", name)
	}
	switch typeflag {
	case tar.TypeDir:
		if clean != "blobs" && clean != "blobs/sha256" {
			return fmt.Errorf("unexpected directory entry %q in .kodoci", name)
		}
		return nil
	case tar.TypeReg, tar.TypeRegA:
		if clean == "oci-layout" || clean == "index.json" || clean == supplychain.SumfileName {
			return nil
		}
		if strings.HasPrefix(clean, "blobs/sha256/") {
			hexPart := strings.TrimPrefix(clean, "blobs/sha256/")
			if len(hexPart) != 64 || strings.Contains(hexPart, "/") {
				return fmt.Errorf("invalid blob entry %q in .kodoci", name)
			}
			if _, err := hex.DecodeString(hexPart); err != nil {
				return fmt.Errorf("invalid blob digest in entry %q", name)
			}
			return nil
		}
		return fmt.Errorf("unexpected file entry %q in .kodoci", name)
	default:
		return fmt.Errorf("unsupported tar entry type %q for %q in .kodoci", typeflag, name)
	}
}

func readSmallTarFile(tr *tar.Reader, header *tar.Header, limit int64) ([]byte, error) {
	if header.Size > limit {
		return nil, fmt.Errorf("tar entry %q is too large (%d bytes)", header.Name, header.Size)
	}
	return io.ReadAll(io.LimitReader(tr, header.Size))
}

func UnpackOCIKodoci(kodociPath, outputDir string) (string, error) {
	absInput, err := filepath.Abs(kodociPath)
	if err != nil {
		return "", fmt.Errorf("failed to resolve .kodoci path: %w", err)
	}
	inputStat, err := os.Stat(absInput)
	if err != nil {
		return "", fmt.Errorf(".kodoci file %q does not exist: %w", kodociPath, err)
	}
	if !inputStat.Mode().IsRegular() {
		return "", fmt.Errorf(".kodoci path %q is not a regular file", kodociPath)
	}
	if strings.TrimSpace(outputDir) == "" {
		outputDir = "."
	}
	absOutputDir, err := filepath.Abs(outputDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output directory: %w", err)
	}

	// First pass: validate entries, read oci-layout and index.json, collect blob names.
	file, err := os.Open(absInput)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(file)
	var layoutBytes, indexBytes []byte
	blobNames := map[string]struct{}{}
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			file.Close()
			return "", fmt.Errorf("failed to read .kodoci archive: %w", nextErr)
		}
		if err := validateOCITarEntry(header.Name, header.Typeflag); err != nil {
			file.Close()
			return "", err
		}
		clean := strings.TrimSuffix(header.Name, "/")
		switch clean {
		case "oci-layout":
			if layoutBytes != nil {
				file.Close()
				return "", fmt.Errorf("duplicate oci-layout entry")
			}
			layoutBytes, err = readSmallTarFile(tr, header, maximumOCIManifestSize)
			if err != nil {
				file.Close()
				return "", err
			}
		case "index.json":
			if indexBytes != nil {
				file.Close()
				return "", fmt.Errorf("duplicate index.json entry")
			}
			indexBytes, err = readSmallTarFile(tr, header, maximumOCIManifestSize)
			if err != nil {
				file.Close()
				return "", err
			}
		case supplychain.SumfileName:
			if _, err := readSmallTarFile(tr, header, 16*1024*1024); err != nil {
				file.Close()
				return "", err
			}
		default:
			if strings.HasPrefix(clean, "blobs/sha256/") {
				if _, exists := blobNames[clean]; exists {
					file.Close()
					return "", fmt.Errorf("duplicate blob entry %q", clean)
				}
				blobNames[clean] = struct{}{}
			}
		}
	}
	trailing, err := io.ReadAll(file)
	if err != nil {
		file.Close()
		return "", fmt.Errorf("failed to read .kodoci trailing data: %w", err)
	}
	if len(bytes.Trim(trailing, "\x00")) > 0 {
		file.Close()
		return "", fmt.Errorf("unexpected non-zero trailing data in .kodoci")
	}
	file.Close()

	if layoutBytes == nil {
		return "", fmt.Errorf("oci-layout entry is missing")
	}
	layout := OCILayout{}
	if err := json.Unmarshal(layoutBytes, &layout); err != nil {
		return "", fmt.Errorf("invalid oci-layout: %w", err)
	}
	if layout.ImageLayoutVersion != OCILayoutVersion {
		return "", fmt.Errorf("unsupported OCI layout version %q", layout.ImageLayoutVersion)
	}
	if indexBytes == nil {
		return "", fmt.Errorf("index.json entry is missing")
	}
	index := OCIIndex{}
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return "", fmt.Errorf("invalid index.json: %w", err)
	}
	if index.SchemaVersion != 2 || index.MediaType != OCIIndexMediaType {
		return "", fmt.Errorf("invalid index.json schemaVersion or mediaType")
	}
	if len(index.Manifests) != 1 {
		return "", fmt.Errorf("index.json must contain exactly one manifest, got %d", len(index.Manifests))
	}
	descriptor := index.Manifests[0]
	if descriptor.MediaType != OCIManifestMediaType {
		return "", fmt.Errorf("unsupported index manifest mediaType %q", descriptor.MediaType)
	}
	manifestHex, err := sha256DigestHex(descriptor.Digest)
	if err != nil {
		return "", fmt.Errorf("invalid manifest digest: %w", err)
	}
	if descriptor.Size <= 0 || descriptor.Size > maximumOCIManifestSize {
		return "", fmt.Errorf("invalid manifest size %d", descriptor.Size)
	}
	manifestBlobName := "blobs/sha256/" + manifestHex
	if _, exists := blobNames[manifestBlobName]; !exists {
		return "", fmt.Errorf("manifest blob %s is missing from .kodoci", manifestBlobName)
	}

	// Second pass: read the manifest blob by its index digest.
	manifestBytes, err := readOCITarBlob(absInput, manifestBlobName, maximumOCIManifestSize)
	if err != nil {
		return "", err
	}
	if int64(len(manifestBytes)) != descriptor.Size {
		return "", fmt.Errorf("manifest size mismatch: index says %d, blob is %d", descriptor.Size, len(manifestBytes))
	}
	manifestHash := sha256.Sum256(manifestBytes)
	if "sha256:"+hex.EncodeToString(manifestHash[:]) != descriptor.Digest {
		return "", fmt.Errorf("manifest digest mismatch")
	}
	manifest := OCIManifest{}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return "", fmt.Errorf("invalid manifest JSON: %w", err)
	}
	info, err := validateOCIManifestContract(manifest)
	if err != nil {
		return "", err
	}
	if descriptor.ArtifactType != "" && descriptor.ArtifactType != manifest.ArtifactType {
		return "", fmt.Errorf("index descriptor artifactType does not match manifest")
	}
	configHex, err := sha256DigestHex(manifest.Config.Digest)
	if err != nil {
		return "", fmt.Errorf("invalid config digest: %w", err)
	}
	configBlobName := "blobs/sha256/" + configHex
	if _, exists := blobNames[configBlobName]; !exists {
		return "", fmt.Errorf("config blob %s is missing from .kodoci", configBlobName)
	}
	configBytes, err := readOCITarBlob(absInput, configBlobName, maximumOCIManifestSize)
	if err != nil {
		return "", err
	}
	configHash := sha256.Sum256(configBytes)
	if int64(len(configBytes)) != manifest.Config.Size || "sha256:"+hex.EncodeToString(configHash[:]) != manifest.Config.Digest || string(configBytes) != "{}" {
		return "", fmt.Errorf("config blob is not the expected empty JSON object")
	}
	layerHex, err := sha256DigestHex(manifest.Layers[0].Digest)
	if err != nil {
		return "", fmt.Errorf("invalid layer digest: %w", err)
	}
	layerBlobName := "blobs/sha256/" + layerHex
	if _, exists := blobNames[layerBlobName]; !exists {
		return "", fmt.Errorf("layer blob %s is missing from .kodoci", layerBlobName)
	}
	if err := safeKodpkgFilename(info.LayerTitle); err != nil {
		return "", err
	}
	destinationPath := filepath.Join(absOutputDir, info.LayerTitle)
	if _, statErr := os.Stat(destinationPath); statErr == nil {
		return "", fmt.Errorf("output file %q already exists", destinationPath)
	}
	if err := os.MkdirAll(absOutputDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create output directory: %w", err)
	}
	layerTemp, err := os.CreateTemp(absOutputDir, ".kod-oci-layer-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temporary layer file: %w", err)
	}
	layerTempPath := layerTemp.Name()
	if err := layerTemp.Close(); err != nil {
		_ = os.Remove(layerTempPath)
		return "", err
	}
	cleanupLayer := true
	defer func() {
		if cleanupLayer {
			_ = os.Remove(layerTempPath)
		}
	}()
	layerDigest, layerWritten, err := streamOCITarBlob(absInput, layerBlobName, layerTempPath)
	if err != nil {
		return "", err
	}
	if layerWritten != manifest.Layers[0].Size {
		return "", fmt.Errorf("layer size mismatch: manifest says %d, archive has %d", manifest.Layers[0].Size, layerWritten)
	}
	if layerDigest != manifest.Layers[0].Digest {
		return "", fmt.Errorf("layer digest mismatch")
	}
	if err := os.Chmod(layerTempPath, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(layerTempPath, destinationPath); err != nil {
		return "", fmt.Errorf("failed to write restored package %q: %w", destinationPath, err)
	}
	cleanupLayer = false
	return destinationPath, nil
}

func readOCITarBlob(kodociPath, blobName string, limit int64) ([]byte, error) {
	file, err := os.Open(kodociPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	tr := tar.NewReader(file)
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("failed to read .kodoci archive: %w", nextErr)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		if strings.TrimSuffix(header.Name, "/") == blobName {
			return readSmallTarFile(tr, header, limit)
		}
	}
	return nil, fmt.Errorf("blob %s is missing from .kodoci", blobName)
}

func streamOCITarBlob(kodociPath, blobName, destinationPath string) (string, int64, error) {
	file, err := os.Open(kodociPath)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	tr := tar.NewReader(file)
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", 0, fmt.Errorf("failed to read .kodoci archive: %w", nextErr)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		if strings.TrimSuffix(header.Name, "/") != blobName {
			continue
		}
		outFile, createErr := os.Create(destinationPath)
		if createErr != nil {
			return "", 0, createErr
		}
		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(outFile, hash), tr)
		closeErr := outFile.Close()
		if copyErr != nil {
			return "", 0, copyErr
		}
		if closeErr != nil {
			return "", 0, closeErr
		}
		return "sha256:" + hex.EncodeToString(hash.Sum(nil)), written, nil
	}
	return "", 0, fmt.Errorf("blob %s is missing from .kodoci", blobName)
}
