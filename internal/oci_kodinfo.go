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
	"net/url"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	OCIArtifactTypeKodinfo               = "application/vnd.bilberrysoftware.kod.kodinfo.v1"
	OCILayerMediaTypeKodinfoBundle       = "application/vnd.bilberrysoftware.kod.kodinfo.v1.tar+xz"
	OCIKodinfoRootAnnotation             = "com.bilberrysoftware.kod.kodinfo.root"
	OCIKodinfoFormatAnnotation           = "com.bilberrysoftware.kod.kodinfo.formatVersion"
	MaxKodinfoArtifactSize         int64 = 512 * 1024 * 1024
	maximumKodinfoBundleEntries          = 200000
)

// KodinfoLoadOptions carries optional settings for loading remote .kodinfo
// inputs. RegistryConfig is an optional ORAS/Docker-style auth config path.
type KodinfoLoadOptions struct {
	RegistryConfig string
}

type OCIKodinfoInfo struct {
	Root           string
	FormatVersion  string
	LayerTitle     string
	LayerDigest    string
	LayerSize      int64
	ManifestDigest string
	ManifestSize   int64
	LayoutTag      string
	Files          []string
}

type OCIPackKodinfoResult struct {
	OutputPath     string
	LayoutTag      string
	Root           string
	ManifestDigest string
	LayerDigest    string
	LayerSize      int64
	ArchiveSHA256  string
}

type OCIPushKodinfoResult struct {
	DestinationRef string
	LayoutTag      string
	Root           string
	ManifestDigest string
	LayerDigest    string
	LayerSize      int64
}

type OCIPullKodinfoResult struct {
	OutputPath     string
	Root           string
	ManifestDigest string
	LayerDigest    string
	LayerSize      int64
}

func isKodinfoOCIRef(input string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(input)), "oci://")
}

func isKodinfoBundleURL(input string) bool {
	lower := strings.ToLower(strings.TrimSpace(input))
	return strings.HasPrefix(lower, "https://") && strings.HasSuffix(lower, ".kodinfo.tar.xz")
}

func validateKodinfoBundleHTTPSURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid kodinfo bundle URL %q: %w", raw, err)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("kodinfo bundle URL %q must use https://", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("kodinfo bundle URL %q must not contain credentials", raw)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("kodinfo bundle URL %q is missing a host", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("kodinfo bundle URL %q must not contain a query or fragment", raw)
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), ".kodinfo.tar.xz") {
		return nil, fmt.Errorf("kodinfo bundle URL %q must end with .kodinfo.tar.xz", raw)
	}
	return u, nil
}

func validateKodinfoOCIURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !isKodinfoOCIRef(trimmed) {
		return "", fmt.Errorf("kodinfo OCI URL %q must start with oci://", raw)
	}
	// Normalise the scheme before validating the registry reference.
	rest := trimmed[len("oci://"):]
	if strings.ContainsAny(rest, "?#\\ \t\r\n") {
		return "", fmt.Errorf("kodinfo OCI URL %q contains unsupported characters", raw)
	}
	if err := ValidateOCIPullReference(rest); err != nil {
		return "", fmt.Errorf("invalid kodinfo OCI URL %q: %w", raw, err)
	}
	return rest, nil
}

func safeKodinfoRootName(root string) error {
	if strings.TrimSpace(root) == "" || root != strings.TrimSpace(root) {
		return fmt.Errorf("kodinfo root annotation %q is invalid", root)
	}
	if strings.ContainsAny(root, `/\`) || strings.Contains(root, "..") || strings.HasPrefix(root, ".") {
		return fmt.Errorf("kodinfo root annotation %q is unsafe", root)
	}
	if !strings.HasSuffix(strings.ToLower(root), ".kodinfo") {
		return fmt.Errorf("kodinfo root annotation %q must end with .kodinfo", root)
	}
	if err := validateKodinfoNameOrPathString(root); err != nil {
		return err
	}
	if !kodinfoNameRE.MatchString(strings.TrimSuffix(strings.TrimSuffix(root, ".kodinfo"), ".KODINFO")) {
		// Allow common filename characters even when the base name is not a chart name.
		for _, r := range strings.TrimSuffix(root, ".kodinfo") {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
				return fmt.Errorf("kodinfo root annotation %q contains unsupported characters", root)
			}
		}
	}
	return nil
}

func kodinfoLayoutTag(root string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(root, ".kodinfo"), ".KODINFO")
	if strings.TrimSpace(base) == "" {
		base = "bundle"
	}
	return layoutTagFor("kodinfo", base)
}

func kodinfoLayerTitle(root string) string {
	return root + ".tar.xz"
}

func validateKodinfoOCIManifest(manifest OCIManifest) (OCIKodinfoInfo, error) {
	info := OCIKodinfoInfo{}
	if manifest.SchemaVersion != 2 {
		return info, fmt.Errorf("manifest schemaVersion must be 2, got %d", manifest.SchemaVersion)
	}
	if manifest.MediaType != OCIManifestMediaType {
		return info, fmt.Errorf("manifest mediaType %q is not %q", manifest.MediaType, OCIManifestMediaType)
	}
	if manifest.ArtifactType != OCIArtifactTypeKodinfo {
		return info, fmt.Errorf("unsupported artifactType %q", manifest.ArtifactType)
	}
	if manifest.Config.MediaType != OCIConfigMediaTypeEmpty || manifest.Config.Digest != OCIConfigEmptyDigest || manifest.Config.Size != OCIConfigEmptySize {
		return info, fmt.Errorf("manifest config is not the OCI empty descriptor")
	}
	if len(manifest.Layers) != 1 {
		return info, fmt.Errorf("kodinfo artefact must have exactly one layer, got %d", len(manifest.Layers))
	}
	layer := manifest.Layers[0]
	if layer.MediaType != OCILayerMediaTypeKodinfoBundle {
		return info, fmt.Errorf("unsupported layer mediaType %q", layer.MediaType)
	}
	if _, err := sha256DigestHex(layer.Digest); err != nil {
		return info, fmt.Errorf("invalid layer digest: %w", err)
	}
	if layer.Size <= 0 || layer.Size > MaxKodinfoArtifactSize {
		return info, fmt.Errorf("invalid layer size %d", layer.Size)
	}
	root := strings.TrimSpace(manifest.Annotations[OCIKodinfoRootAnnotation])
	if root == "" {
		return info, fmt.Errorf("manifest is missing required annotation %q", OCIKodinfoRootAnnotation)
	}
	if root != manifest.Annotations[OCIKodinfoRootAnnotation] {
		return info, fmt.Errorf("kodinfo root annotation has surrounding whitespace")
	}
	if err := safeKodinfoRootName(root); err != nil {
		return info, err
	}
	if manifest.Annotations[OCIKodinfoFormatAnnotation] != "1" {
		return info, fmt.Errorf("unsupported kodinfo formatVersion annotation %q", manifest.Annotations[OCIKodinfoFormatAnnotation])
	}
	title := layer.Annotations["org.opencontainers.image.title"]
	if title == "" {
		title = manifest.Annotations["org.opencontainers.image.title"]
	}
	if title != kodinfoLayerTitle(root) {
		return info, fmt.Errorf("kodinfo layer title %q does not match root %q", title, root)
	}
	info.Root = root
	info.FormatVersion = manifest.Annotations[OCIKodinfoFormatAnnotation]
	info.LayerTitle = title
	info.LayerDigest = layer.Digest
	info.LayerSize = layer.Size
	return info, nil
}

func validateKodinfoOCILayoutDir(layoutDir string, verifyLayerHash bool) (OCIKodinfoInfo, error) {
	var info OCIKodinfoInfo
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
	manifestBytes, err := os.ReadFile(filepath.Join(layoutDir, "blobs", "sha256", manifestHex))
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
	info, err = validateKodinfoOCIManifest(manifest)
	if err != nil {
		return info, err
	}
	if descriptor.ArtifactType != "" && descriptor.ArtifactType != manifest.ArtifactType {
		return info, fmt.Errorf("index descriptor artifactType does not match manifest")
	}
	configHex, err := sha256DigestHex(manifest.Config.Digest)
	if err != nil {
		return info, fmt.Errorf("invalid config digest: %w", err)
	}
	configBytes, err := os.ReadFile(filepath.Join(layoutDir, "blobs", "sha256", configHex))
	if err != nil {
		return info, fmt.Errorf("failed to read config blob: %w", err)
	}
	configHash := sha256.Sum256(configBytes)
	if int64(len(configBytes)) != manifest.Config.Size || "sha256:"+hex.EncodeToString(configHash[:]) != manifest.Config.Digest || string(configBytes) != "{}" {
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
	info.ManifestDigest = descriptor.Digest
	info.ManifestSize = descriptor.Size
	info.LayoutTag = strings.TrimSpace(descriptor.Annotations["org.opencontainers.image.ref.name"])
	if info.LayoutTag != "" && !ociTagPattern.MatchString(info.LayoutTag) {
		return info, fmt.Errorf("unsafe or invalid layout tag %q", info.LayoutTag)
	}
	return info, nil
}

func readKodinfoOCIManifest(manifest OCIManifest) (info OCIKodinfoInfo) {
	info, _ = validateKodinfoOCIManifest(manifest)
	return info
}

func collectKodinfoBundleIncludes(kodinfoPath string) (string, string, []string, error) {
	absPath, err := filepath.Abs(kodinfoPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("resolving kodinfo path: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", nil, fmt.Errorf("kodinfo file %q does not exist or is not a regular file", kodinfoPath)
	}
	if info.Size() > MaxKodinfoSize {
		return "", "", nil, fmt.Errorf("kodinfo file %q is too large (%d bytes; limit %d)", kodinfoPath, info.Size(), MaxKodinfoSize)
	}
	if !strings.HasSuffix(strings.ToLower(absPath), ".kodinfo") {
		return "", "", nil, fmt.Errorf("kodinfo file %q must end with .kodinfo", kodinfoPath)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("reading kodinfo file %q: %w", kodinfoPath, err)
	}
	doc, err := ParseKodinfo(data)
	if err != nil {
		return "", "", nil, err
	}
	rootDir := filepath.Dir(absPath)
	rootName := filepath.Base(absPath)
	includes := []string{rootName}
	seen := map[string]struct{}{rootName: {}}
	var metadataBytes int64
	addPath := func(rel string, metadata bool) error {
		if err := ValidateKodinfoRelativePath(rel); err != nil {
			return err
		}
		clean := normaliseKodinfoRelPath(rel)
		target, err := localKodinfoPath(rootDir, clean)
		if err != nil {
			return err
		}
		stat, err := os.Lstat(target)
		if err != nil {
			return fmt.Errorf("referenced kodinfo resource %q could not be read: %w", clean, err)
		}
		if stat.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("referenced kodinfo resource %q must not be a symbolic link", clean)
		}
		if metadata && stat.Mode().IsRegular() {
			if stat.Size() > MaxKodinfoFileSize {
				return fmt.Errorf("kodinfo metadata file %q is too large (%d bytes; limit %d)", clean, stat.Size(), MaxKodinfoFileSize)
			}
			metadataBytes += stat.Size()
			if metadataBytes > MaxKodinfoBundleSize {
				return fmt.Errorf("kodinfo metadata bundle exceeds the %d byte limit", MaxKodinfoBundleSize)
			}
		} else if metadata && !stat.Mode().IsRegular() {
			return fmt.Errorf("kodinfo metadata %q is not a regular file", clean)
		}
		if _, already := seen[clean]; !already {
			seen[clean] = struct{}{}
			includes = append(includes, clean)
		}
		return nil
	}
	for _, ref := range doc.Hints {
		if err := addPath(ref.Path, true); err != nil {
			return "", "", nil, err
		}
	}
	for _, ref := range doc.Values {
		if err := addPath(ref.Path, true); err != nil {
			return "", "", nil, err
		}
	}
	if doc.Chart != nil && strings.TrimSpace(doc.Chart.Repository) == "" && strings.TrimSpace(doc.Chart.Path) != "" {
		if err := addPath(doc.Chart.Path, false); err != nil {
			return "", "", nil, err
		}
	}
	if doc.Helmfile != nil {
		if err := addPath(doc.Helmfile.Path, true); err != nil {
			return "", "", nil, err
		}
		for idx, ref := range doc.Helmfile.ChartKodinfos {
			kind, err := ClassifyKodinfoReference(ref)
			if err != nil {
				return "", "", nil, fmt.Errorf("helmfile.chartKodinfos[%d]: %w", idx, err)
			}
			if kind != KodinfoRefLocal {
				// Explicit remote references remain external in the bundle.
				continue
			}
			clean := normaliseKodinfoRelPath(ref)
			if err := addPath(clean, true); err != nil {
				return "", "", nil, err
			}
			childDir := pathpkg.Dir(clean)
			childResource := func(resource string) string {
				normalised := normaliseKodinfoRelPath(resource)
				if childDir == "." || childDir == "" {
					return normalised
				}
				return childDir + "/" + normalised
			}
			childPath, err := localKodinfoPath(rootDir, clean)
			if err != nil {
				return "", "", nil, err
			}
			childData, err := readLocalKodinfoFile(childPath, MaxKodinfoSize)
			if err != nil {
				return "", "", nil, err
			}
			childDoc, err := ParseKodinfo(childData)
			if err != nil {
				return "", "", nil, fmt.Errorf("helmfile.chartKodinfos[%d]: %w", idx, err)
			}
			if childDoc.Chart == nil {
				return "", "", nil, fmt.Errorf("helmfile.chartKodinfos[%d] must be a chart-type kodinfo", idx)
			}
			for _, h := range childDoc.Hints {
				if err := addPath(childResource(h.Path), true); err != nil {
					return "", "", nil, err
				}
			}
			for _, v := range childDoc.Values {
				if err := addPath(childResource(v.Path), true); err != nil {
					return "", "", nil, err
				}
			}
			if strings.TrimSpace(childDoc.Chart.Repository) == "" && strings.TrimSpace(childDoc.Chart.Path) != "" {
				if err := addPath(childResource(childDoc.Chart.Path), false); err != nil {
					return "", "", nil, err
				}
			}
		}
	}
	sort.Strings(includes)
	return rootDir, rootName, includes, nil
}

func writeKodinfoBundleLayer(rootDir string, includes []string, layerPath string) ([]string, int64, error) {
	type bundleEntry struct {
		rel  string
		abs  string
		info os.FileInfo
	}
	entries := map[string]bundleEntry{}
	var total int64
	addFile := func(rel, abs string, info os.FileInfo) error {
		rel = filepath.ToSlash(rel)
		if rel == "" || strings.HasPrefix(rel, "../") || rel == ".." || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
			return fmt.Errorf("unsafe kodinfo bundle entry %q", rel)
		}
		if _, exists := entries[rel]; !exists {
			entries[rel] = bundleEntry{rel: rel, abs: abs, info: info}
			total += info.Size()
			if total > MaxKodinfoArtifactSize {
				return fmt.Errorf("kodinfo bundle exceeds the %d byte limit", MaxKodinfoArtifactSize)
			}
		}
		return nil
	}
	for _, include := range includes {
		includeAbs, err := localKodinfoPath(rootDir, include)
		if err != nil {
			return nil, 0, err
		}
		stat, err := os.Lstat(includeAbs)
		if err != nil {
			return nil, 0, err
		}
		if stat.Mode()&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("kodinfo bundle entry %q must not be a symbolic link", include)
		}
		if stat.Mode().IsRegular() {
			if err := addFile(include, includeAbs, stat); err != nil {
				return nil, 0, err
			}
			continue
		}
		if !stat.IsDir() {
			return nil, 0, fmt.Errorf("kodinfo bundle entry %q is not a regular file or directory", include)
		}
		if err := filepath.Walk(includeAbs, func(path string, walkInfo os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path == includeAbs {
				return nil
			}
			if walkInfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("kodinfo bundle entry %q must not be a symbolic link", path)
			}
			rel, err := filepath.Rel(rootDir, path)
			if err != nil {
				return err
			}
			if walkInfo.IsDir() {
				return nil
			}
			if !walkInfo.Mode().IsRegular() {
				return fmt.Errorf("kodinfo bundle entry %q is not a regular file or directory", path)
			}
			return addFile(rel, path, walkInfo)
		}); err != nil {
			return nil, 0, err
		}
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > maximumKodinfoBundleEntries {
		return nil, 0, fmt.Errorf("kodinfo bundle contains too many entries (%d; limit %d)", len(names), maximumKodinfoBundleEntries)
	}
	tarFile, err := os.CreateTemp(filepath.Dir(layerPath), ".kodinfo-bundle-*.tar")
	if err != nil {
		return nil, 0, err
	}
	tarPath := tarFile.Name()
	defer os.Remove(tarPath)
	tw := tar.NewWriter(tarFile)
	for _, name := range names {
		entry := entries[name]
		header := &tar.Header{
			Name:     entry.rel,
			Mode:     0o644,
			Size:     entry.info.Size(),
			ModTime:  zeroModTime(),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(header); err != nil {
			return nil, 0, err
		}
		in, err := os.Open(entry.abs)
		if err != nil {
			return nil, 0, err
		}
		if _, err := io.Copy(tw, io.LimitReader(in, entry.info.Size())); err != nil {
			_ = in.Close()
			return nil, 0, err
		}
		if err := in.Close(); err != nil {
			return nil, 0, err
		}
	}
	if err := tw.Close(); err != nil {
		_ = tarFile.Close()
		return nil, 0, err
	}
	if err := tarFile.Sync(); err != nil {
		_ = tarFile.Close()
		return nil, 0, err
	}
	if err := tarFile.Close(); err != nil {
		return nil, 0, err
	}
	if err := compressKodinfoBundleXZ(tarPath, layerPath); err != nil {
		return nil, 0, err
	}
	digest, size, err := sha256File(layerPath)
	if err != nil {
		return nil, 0, err
	}
	_ = digest
	return names, size, nil
}

func compressKodinfoBundleXZ(inputPath, outputPath string) error {
	if _, err := exec.LookPath("xz"); err != nil {
		return fmt.Errorf("xz is required to create kodinfo bundles: %w", err)
	}
	cmd := exec.Command("xz", "-c", "-T1", inputPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ConfigureCommand(cmd)
	out, err := os.OpenFile(outputPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	cmd.Stdout = out
	runErr := cmd.Run()
	syncErr := out.Sync()
	closeErr := out.Close()
	if runErr != nil {
		return fmt.Errorf("xz compression of kodinfo bundle failed: %v: %s", runErr, strings.TrimSpace(stderr.String()))
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

type kodinfoBundleLimitReader struct {
	r         io.Reader
	remaining int64
}

func (l *kodinfoBundleLimitReader) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		return 0, fmt.Errorf("kodinfo bundle exceeds the %d byte limit", MaxKodinfoArtifactSize)
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	if err == io.EOF && l.remaining <= 0 {
		return n, nil
	}
	return n, err
}

// readKodinfoBundleTar decompresses an xz-compressed kodinfo bundle layer with
// the external xz CLI and passes a streaming tar reader to consume.
func readKodinfoBundleTar(layerPath string, consume func(*tar.Reader) error) error {
	if _, err := exec.LookPath("xz"); err != nil {
		return fmt.Errorf("xz is required to read kodinfo bundles: %w", err)
	}
	cmd := exec.Command("xz", "-dc", layerPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ConfigureCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting xz decompression of kodinfo bundle failed: %w", err)
	}
	limited := &kodinfoBundleLimitReader{r: stdout, remaining: MaxKodinfoArtifactSize + 64*1024*1024}
	consumeErr := consume(tar.NewReader(limited))
	if consumeErr != nil {
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return consumeErr
	}
	_, _ = io.Copy(io.Discard, limited)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("invalid kodinfo bundle layer: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func zeroModTime() time.Time { return time.Unix(0, 0).UTC() }

func runOrasInDir(dir string, args []string) (string, error) {
	orasExec := exec.Command("oras", args...)
	orasExec.Dir = dir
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

func buildKodinfoOCILayout(rootDir, rootName, layerPath, layerMediaType, title string) (layoutDir, layoutTag string, err error) {
	layoutTag = kodinfoLayoutTag(rootName)
	layoutDir, err = os.MkdirTemp("", "kod-kodinfo-layout-*")
	if err != nil {
		return "", "", fmt.Errorf("failed to create temporary OCI layout directory: %w", err)
	}
	annotations := map[string]string{
		OCIKodinfoRootAnnotation:         rootName,
		OCIKodinfoFormatAnnotation:       "1",
		"org.opencontainers.image.title": title,
	}
	args := []string{"push", "--oci-layout", layoutDir + ":" + layoutTag, "--artifact-type", OCIArtifactTypeKodinfo}
	for _, key := range sortedAnnotationKeys(annotations) {
		args = append(args, "--annotation", key+"="+annotations[key])
	}
	args = append(args, filepath.Base(layerPath)+":"+layerMediaType)
	if _, err := runOrasInDir(filepath.Dir(layerPath), args); err != nil {
		_ = os.RemoveAll(layoutDir)
		return "", "", fmt.Errorf("oras push to OCI layout failed: %w", err)
	}
	if _, err := validateKodinfoOCILayoutDir(layoutDir, true); err != nil {
		_ = os.RemoveAll(layoutDir)
		return "", "", fmt.Errorf("generated kodinfo OCI layout is invalid: %w", err)
	}
	return layoutDir, layoutTag, nil
}

func packOCILayoutArchive(layoutDir, outputPath string) error {
	absOutput, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("failed to resolve output path: %w", err)
	}
	if stat, statErr := os.Stat(absOutput); statErr == nil && stat.IsDir() {
		return fmt.Errorf("output path %q is a directory; specify a .kodinfooci file path", outputPath)
	}
	if err := os.MkdirAll(filepath.Dir(absOutput), 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	tempOutput, err := os.CreateTemp(filepath.Dir(absOutput), ".kodinfo-oci-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary output file: %w", err)
	}
	tempOutputPath := tempOutput.Name()
	if err := tempOutput.Close(); err != nil {
		_ = os.Remove(tempOutputPath)
		return err
	}
	defer os.Remove(tempOutputPath)
	tarExec := exec.Command("tar", "-C", layoutDir, "-cf", tempOutputPath, "oci-layout", "index.json", "blobs")
	var tarOutput SaveOutput
	tarOutput.NoEchoToStdOut = true
	tarExec.Stdout = &tarOutput
	tarExec.Stderr = &tarOutput
	ConfigureCommand(tarExec)
	if err := tarExec.Run(); err != nil {
		return fmt.Errorf("failed to create kodinfo OCI archive: %v: %s", err, strings.TrimSpace(tarOutput.String()))
	}
	if err := os.Chmod(tempOutputPath, 0o644); err != nil {
		return err
	}
	if err := replaceFile(tempOutputPath, absOutput); err != nil {
		return fmt.Errorf("failed to write %q: %w", absOutput, err)
	}
	return nil
}

func extractOCILayoutArchive(archivePath, destDir string) error {
	absInput, err := filepath.Abs(archivePath)
	if err != nil {
		return err
	}
	stat, err := os.Stat(absInput)
	if err != nil || !stat.Mode().IsRegular() {
		return fmt.Errorf("kodinfo OCI archive %q does not exist or is not a regular file", archivePath)
	}
	file, err := os.Open(absInput)
	if err != nil {
		return err
	}
	defer file.Close()
	tr := tar.NewReader(file)
	seen := map[string]struct{}{}
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return fmt.Errorf("failed to read kodinfo OCI archive: %w", nextErr)
		}
		clean := strings.TrimSuffix(filepath.ToSlash(header.Name), "/")
		if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.Contains(clean, `\`) {
			return fmt.Errorf("unsafe tar entry name %q in kodinfo OCI archive", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if clean != "blobs" && clean != "blobs/sha256" {
				return fmt.Errorf("unexpected directory entry %q in kodinfo OCI archive", header.Name)
			}
			if _, exists := seen[clean]; exists {
				return fmt.Errorf("duplicate entry %q in kodinfo OCI archive", clean)
			}
			seen[clean] = struct{}{}
			if err := os.MkdirAll(filepath.Join(destDir, filepath.FromSlash(clean)), 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			allowed := clean == "oci-layout" || clean == "index.json" || (strings.HasPrefix(clean, "blobs/sha256/") && len(strings.TrimPrefix(clean, "blobs/sha256/")) == 64 && !strings.Contains(strings.TrimPrefix(clean, "blobs/sha256/"), "/"))
			if !allowed {
				return fmt.Errorf("unexpected file entry %q in kodinfo OCI archive", header.Name)
			}
			if _, exists := seen[clean]; exists {
				return fmt.Errorf("duplicate entry %q in kodinfo OCI archive", clean)
			}
			seen[clean] = struct{}{}
			if header.Size < 0 || header.Size > MaxKodinfoArtifactSize {
				return fmt.Errorf("tar entry %q is too large (%d bytes)", clean, header.Size)
			}
			dest := filepath.Join(destDir, filepath.FromSlash(clean))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, io.LimitReader(tr, header.Size))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported tar entry type %q for %q in kodinfo OCI archive", header.Typeflag, header.Name)
		}
	}
	return nil
}

func PackKodinfoOCI(kodinfoPath, outputPath, creatorVersion string) (OCIPackKodinfoResult, error) {
	var result OCIPackKodinfoResult
	rootDir, rootName, includes, err := collectKodinfoBundleIncludes(kodinfoPath)
	if err != nil {
		return result, err
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	tempDir, err := os.MkdirTemp("", "kod-kodinfo-pack-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)
	layerPath := filepath.Join(tempDir, kodinfoLayerTitle(rootName))
	if _, _, err := writeKodinfoBundleLayer(rootDir, includes, layerPath); err != nil {
		return result, err
	}
	if _, err := validateKodinfoBundleLayerFile(layerPath); err != nil {
		return result, err
	}
	layoutDir, layoutTag, err := buildKodinfoOCILayout(rootDir, rootName, layerPath, OCILayerMediaTypeKodinfoBundle, kodinfoLayerTitle(rootName))
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(layoutDir)
	info, err := validateKodinfoOCILayoutDir(layoutDir, true)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = "kod-kodinfo-" + strings.TrimSuffix(rootName, ".kodinfo") + ".kodinfooci"
	}
	if err := packOCILayoutArchive(layoutDir, outputPath); err != nil {
		return result, err
	}
	absOutput, _ := filepath.Abs(outputPath)
	archiveSHA, _, sumErr := sha256File(absOutput)
	if sumErr != nil {
		return result, sumErr
	}
	result = OCIPackKodinfoResult{
		OutputPath:     absOutput,
		LayoutTag:      layoutTag,
		Root:           info.Root,
		ManifestDigest: info.ManifestDigest,
		LayerDigest:    info.LayerDigest,
		LayerSize:      info.LayerSize,
		ArchiveSHA256:  archiveSHA,
	}
	return result, nil
}

func validateKodinfoBundleLayerFile(layerPath string) ([]string, error) {
	var names []string
	seen := map[string]struct{}{}
	var total int64
	err := readKodinfoBundleTar(layerPath, func(tr *tar.Reader) error {
		for {
			header, nextErr := tr.Next()
			if nextErr == io.EOF {
				break
			}
			if nextErr != nil {
				return fmt.Errorf("invalid kodinfo bundle layer: %w", nextErr)
			}
			clean := filepath.ToSlash(header.Name)
			if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.Contains(clean, `\`) {
				return fmt.Errorf("unsafe kodinfo bundle entry %q", header.Name)
			}
			if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeDir {
				return fmt.Errorf("unsupported kodinfo bundle entry type %q for %q", header.Typeflag, header.Name)
			}
			if _, exists := seen[clean]; exists {
				return fmt.Errorf("duplicate kodinfo bundle entry %q", clean)
			}
			seen[clean] = struct{}{}
			if header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA {
				total += header.Size
				if total > MaxKodinfoArtifactSize {
					return fmt.Errorf("kodinfo bundle exceeds the %d byte limit", MaxKodinfoArtifactSize)
				}
				names = append(names, clean)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return names, nil
}

func InspectKodinfoOCI(archivePath string) (OCIKodinfoInfo, error) {
	var info OCIKodinfoInfo
	tempDir, err := os.MkdirTemp("", "kod-kodinfo-inspect-*")
	if err != nil {
		return info, err
	}
	defer os.RemoveAll(tempDir)
	if err := extractOCILayoutArchive(archivePath, tempDir); err != nil {
		return info, err
	}
	info, err = validateKodinfoOCILayoutDir(tempDir, true)
	if err != nil {
		return info, err
	}
	layerPath := filepath.Join(tempDir, "blobs", "sha256", strings.TrimPrefix(info.LayerDigest, "sha256:"))
	files, err := validateKodinfoBundleLayerFile(layerPath)
	if err != nil {
		return info, err
	}
	foundRoot := false
	for _, name := range files {
		if name == info.Root {
			foundRoot = true
			break
		}
	}
	if !foundRoot {
		return info, fmt.Errorf("kodinfo OCI bundle is missing root file %q", info.Root)
	}
	info.Files = files
	return info, nil
}

func PushKodinfoOCI(kodinfoPath, destinationRef string, opts OCIRegistryOptions, creatorVersion string) (OCIPushKodinfoResult, error) {
	var result OCIPushKodinfoResult
	if err := ValidateOCIPushReference(destinationRef); err != nil {
		return result, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return result, err
	}
	rootDir, rootName, includes, err := collectKodinfoBundleIncludes(kodinfoPath)
	if err != nil {
		return result, err
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	tempDir, err := os.MkdirTemp("", "kod-kodinfo-push-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)
	layerPath := filepath.Join(tempDir, kodinfoLayerTitle(rootName))
	if _, _, err := writeKodinfoBundleLayer(rootDir, includes, layerPath); err != nil {
		return result, err
	}
	layoutDir, layoutTag, err := buildKodinfoOCILayout(rootDir, rootName, layerPath, OCILayerMediaTypeKodinfoBundle, kodinfoLayerTitle(rootName))
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(layoutDir)
	info, err := validateKodinfoOCILayoutDir(layoutDir, true)
	if err != nil {
		return result, err
	}
	args := buildOrasPushArgs(layoutDir, layoutTag, destinationRef, opts)
	output, err := runOras(args)
	if err != nil {
		return result, fmt.Errorf("oras push failed: %w", err)
	}
	match := orasDigestPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		return result, fmt.Errorf("could not verify pushed manifest digest from oras output")
	}
	if match[1] != info.ManifestDigest {
		return result, fmt.Errorf("pushed manifest digest %s does not match local manifest digest %s", match[1], info.ManifestDigest)
	}
	result = OCIPushKodinfoResult{
		DestinationRef: destinationRef,
		LayoutTag:      layoutTag,
		Root:           info.Root,
		ManifestDigest: info.ManifestDigest,
		LayerDigest:    info.LayerDigest,
		LayerSize:      info.LayerSize,
	}
	return result, nil
}

func PushKodinfoOCIArchive(archivePath, destinationRef string, opts OCIRegistryOptions) (OCIPushKodinfoResult, error) {
	var result OCIPushKodinfoResult
	if err := ValidateOCIPushReference(destinationRef); err != nil {
		return result, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return result, err
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	tempDir, err := os.MkdirTemp("", "kod-kodinfo-push-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempDir)
	if err := extractOCILayoutArchive(archivePath, tempDir); err != nil {
		return result, err
	}
	info, err := validateKodinfoOCILayoutDir(tempDir, true)
	if err != nil {
		return result, fmt.Errorf("kodinfo OCI archive is invalid: %w", err)
	}
	layoutTag := info.LayoutTag
	if layoutTag == "" {
		layoutTag = kodinfoLayoutTag(info.Root)
	}
	args := buildOrasPushArgs(tempDir, layoutTag, destinationRef, opts)
	output, err := runOras(args)
	if err != nil {
		return result, fmt.Errorf("oras push failed: %w", err)
	}
	match := orasDigestPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		return result, fmt.Errorf("could not verify pushed manifest digest from oras output")
	}
	if match[1] != info.ManifestDigest {
		return result, fmt.Errorf("pushed manifest digest %s does not match local manifest digest %s", match[1], info.ManifestDigest)
	}
	result = OCIPushKodinfoResult{
		DestinationRef: destinationRef,
		LayoutTag:      layoutTag,
		Root:           info.Root,
		ManifestDigest: info.ManifestDigest,
		LayerDigest:    info.LayerDigest,
		LayerSize:      info.LayerSize,
	}
	return result, nil
}

func PullKodinfoOCI(sourceRef, outputPath string, opts OCIRegistryOptions) (OCIPullKodinfoResult, error) {
	var result OCIPullKodinfoResult
	if err := ValidateOCIPullReference(sourceRef); err != nil {
		return result, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return result, err
	}
	if err := CheckOrasVersion(); err != nil {
		return result, err
	}
	tempRoot, err := os.MkdirTemp("", "kod-kodinfo-pull-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(tempRoot)
	layoutPath := filepath.Join(tempRoot, "layout")
	args := buildOrasPullArgs(sourceRef, layoutPath, "pulled", opts)
	if _, err := runOras(args); err != nil {
		return result, fmt.Errorf("oras pull failed: %w", err)
	}
	info, err := validateKodinfoOCILayoutDir(layoutPath, true)
	if err != nil {
		return result, fmt.Errorf("pulled kodinfo OCI layout is invalid: %w", err)
	}
	indexPath := filepath.Join(layoutPath, "index.json")
	indexBytes, err := os.ReadFile(indexPath)
	if err != nil {
		return result, err
	}
	index := OCIIndex{}
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return result, err
	}
	if len(index.Manifests) != 1 {
		return result, fmt.Errorf("pulled index.json must contain exactly one manifest")
	}
	if index.Manifests[0].Annotations == nil {
		index.Manifests[0].Annotations = map[string]string{}
	}
	index.Manifests[0].Annotations["org.opencontainers.image.ref.name"] = kodinfoLayoutTag(info.Root)
	updated, err := json.Marshal(index)
	if err != nil {
		return result, err
	}
	if err := os.WriteFile(indexPath, updated, 0o644); err != nil {
		return result, err
	}
	if _, err := validateKodinfoOCILayoutDir(layoutPath, true); err != nil {
		return result, fmt.Errorf("pulled kodinfo OCI layout validation failed after tag update: %w", err)
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = "kod-kodinfo-" + strings.TrimSuffix(info.Root, ".kodinfo") + ".kodinfooci"
	}
	if stat, statErr := os.Stat(outputPath); statErr == nil {
		if stat.IsDir() {
			return result, fmt.Errorf("output path %q is a directory; specify a .kodinfooci file path", outputPath)
		}
		return result, fmt.Errorf("output file %q already exists", outputPath)
	}
	if err := packOCILayoutArchive(layoutPath, outputPath); err != nil {
		return result, err
	}
	absOutput, _ := filepath.Abs(outputPath)
	result = OCIPullKodinfoResult{
		OutputPath:     absOutput,
		Root:           info.Root,
		ManifestDigest: info.ManifestDigest,
		LayerDigest:    info.LayerDigest,
		LayerSize:      info.LayerSize,
	}
	return result, nil
}

func extractKodinfoBundleToDir(layerPath, destDir string) (string, error) {
	seen := map[string]struct{}{}
	var total int64
	err := readKodinfoBundleTar(layerPath, func(tr *tar.Reader) error {
		for {
			header, nextErr := tr.Next()
			if nextErr == io.EOF {
				break
			}
			if nextErr != nil {
				return fmt.Errorf("invalid kodinfo bundle layer: %w", nextErr)
			}
			clean := filepath.ToSlash(header.Name)
			if clean == "" || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || clean == ".." || strings.Contains(clean, `\`) || strings.Contains(clean, "..") {
				return fmt.Errorf("unsafe kodinfo bundle entry %q", header.Name)
			}
			switch header.Typeflag {
			case tar.TypeDir:
				if _, exists := seen[clean]; exists {
					return fmt.Errorf("duplicate kodinfo bundle entry %q", clean)
				}
				seen[clean] = struct{}{}
				if err := os.MkdirAll(filepath.Join(destDir, filepath.FromSlash(clean)), 0o755); err != nil {
					return err
				}
			case tar.TypeReg, tar.TypeRegA:
				if header.Size < 0 {
					return fmt.Errorf("invalid kodinfo bundle entry size for %q", clean)
				}
				total += header.Size
				if total > MaxKodinfoArtifactSize {
					return fmt.Errorf("kodinfo bundle exceeds the %d byte limit", MaxKodinfoArtifactSize)
				}
				if _, exists := seen[clean]; exists {
					return fmt.Errorf("duplicate kodinfo bundle entry %q", clean)
				}
				seen[clean] = struct{}{}
				dest := filepath.Join(destDir, filepath.FromSlash(clean))
				if !pathWithinBase(destDir, dest) {
					return fmt.Errorf("kodinfo bundle entry %q escapes the extraction directory", header.Name)
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return err
				}
				out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
				if err != nil {
					return err
				}
				_, copyErr := io.Copy(out, io.LimitReader(tr, header.Size))
				closeErr := out.Close()
				if copyErr != nil {
					return copyErr
				}
				if closeErr != nil {
					return closeErr
				}
			default:
				return fmt.Errorf("unsupported kodinfo bundle entry type %q for %q", header.Typeflag, header.Name)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return "", nil
}

func loadKodinfoFromOCIRef(raw string, opts KodinfoLoadOptions) (*KodinfoLoaded, error) {
	ref, err := validateKodinfoOCIURL(raw)
	if err != nil {
		return nil, err
	}
	if err := checkRegistryConfig(opts.RegistryConfig); err != nil {
		return nil, err
	}
	if err := CheckOrasVersion(); err != nil {
		return nil, err
	}
	tempRoot, err := os.MkdirTemp("", "kodinfo-bundle-*")
	if err != nil {
		return nil, fmt.Errorf("creating kodinfo bundle directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tempRoot) }
	layoutPath := filepath.Join(tempRoot, "layout")
	registryOpts := OCIRegistryOptions{RegistryConfig: opts.RegistryConfig}
	args := buildOrasPullArgs(ref, layoutPath, "pulled", registryOpts)
	if _, err := runOras(args); err != nil {
		cleanup()
		return nil, fmt.Errorf("oras pull failed for kodinfo artefact %s: %w", raw, err)
	}
	info, err := validateKodinfoOCILayoutDir(layoutPath, true)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("pulled kodinfo OCI layout is invalid: %w", err)
	}
	bundleDir := filepath.Join(tempRoot, "bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		cleanup()
		return nil, err
	}
	layerPath := filepath.Join(layoutPath, "blobs", "sha256", strings.TrimPrefix(info.LayerDigest, "sha256:"))
	if _, err := extractKodinfoBundleToDir(layerPath, bundleDir); err != nil {
		cleanup()
		return nil, err
	}
	rootPath := filepath.Join(bundleDir, info.Root)
	if stat, statErr := os.Stat(rootPath); statErr != nil || !stat.Mode().IsRegular() {
		cleanup()
		return nil, fmt.Errorf("kodinfo OCI bundle is missing root file %q", info.Root)
	}
	loaded, err := LoadKodinfoInput(rootPath)
	if err != nil {
		cleanup()
		return nil, err
	}
	loaded.TempDirs = append(loaded.TempDirs, tempRoot)
	return loaded, nil
}

func loadKodinfoFromHTTPSBundle(rawURL string) (*KodinfoLoaded, error) {
	if _, err := validateKodinfoBundleHTTPSURL(rawURL); err != nil {
		return nil, err
	}
	data, err := fetchKodinfoBytes(rawURL, MaxKodinfoArtifactSize)
	if err != nil {
		return nil, err
	}
	tempRoot, err := os.MkdirTemp("", "kodinfo-bundle-*")
	if err != nil {
		return nil, fmt.Errorf("creating kodinfo bundle directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tempRoot) }
	layerPath := filepath.Join(tempRoot, "bundle.tar.xz")
	if err := os.WriteFile(layerPath, data, 0o644); err != nil {
		cleanup()
		return nil, err
	}
	bundleDir := filepath.Join(tempRoot, "bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		cleanup()
		return nil, err
	}
	names, err := validateKodinfoBundleLayerFile(layerPath)
	if err != nil {
		cleanup()
		return nil, err
	}
	if _, err := extractKodinfoBundleToDir(layerPath, bundleDir); err != nil {
		cleanup()
		return nil, err
	}
	roots := []string{}
	for _, name := range names {
		if !strings.Contains(name, "/") && strings.HasSuffix(strings.ToLower(name), ".kodinfo") {
			roots = append(roots, name)
		}
	}
	if len(roots) != 1 {
		cleanup()
		return nil, fmt.Errorf("kodinfo bundle must contain exactly one root .kodinfo file, found %d", len(roots))
	}
	rootPath := filepath.Join(bundleDir, roots[0])
	loaded, err := LoadKodinfoInput(rootPath)
	if err != nil {
		cleanup()
		return nil, err
	}
	loaded.TempDirs = append(loaded.TempDirs, tempRoot)
	return loaded, nil
}
