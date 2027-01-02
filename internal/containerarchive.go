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
	"sort"
	"strings"
	"time"

	"kod/types"
)

const (
	OCIArchiveLayoutTag         = "kod-image"
	maxOCIArchiveMetadataBlob   = 8 * 1024 * 1024
	maxOCIArchiveLayoutMetadata = 4 * 1024 * 1024
)

// NormalizeContainerImageFormat returns the canonical container image archive
// format. An empty value means the legacy Docker-archive format.
func NormalizeContainerImageFormat(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "docker", types.ContainerImageFormatDockerArchive:
		return types.ContainerImageFormatDockerArchive, nil
	case "oci", "oci-layout", types.ContainerImageFormatOCIArchive:
		return types.ContainerImageFormatOCIArchive, nil
	default:
		return "", fmt.Errorf("unsupported container image format %q (supported: docker-archive, oci-archive)", value)
	}
}

// CopyImageToOCIArchive copies a remote image into an OCI image layout archive
// using ORAS. The source reference may use the Skopeo docker:// prefix.
func CopyImageToOCIArchive(sourceRef, archivePath, targetOS, targetArch, registryConfig string) (string, error) {
	source := strings.TrimSpace(sourceRef)
	source = strings.TrimPrefix(source, "docker://")
	if source == "" {
		return "", fmt.Errorf("source image reference is empty")
	}
	tempRoot, err := os.MkdirTemp("", "kod-oci-image-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tempRoot)
	layoutDir := filepath.Join(tempRoot, "layout")
	args := []string{"cp", "--platform", targetOS + "/" + targetArch, "--to-oci-layout"}
	if strings.TrimSpace(registryConfig) != "" {
		args = append(args, "--from-registry-config", registryConfig)
	}
	args = append(args, source, layoutDir+":"+OCIArchiveLayoutTag)
	cmd := exec.Command("oras", args...)
	var output SaveOutput
	output.NoEchoToStdOut = true
	cmd.Stdout = &output
	cmd.Stderr = &output
	ConfigureCommand(cmd)
	runErr := cmd.Run()
	outputText := output.String()
	if runErr != nil {
		return outputText, fmt.Errorf("oras cp failed for %s: %w: %s", source, runErr, strings.TrimSpace(outputText))
	}
	if err := writeOCIArchiveFromLayout(layoutDir, archivePath); err != nil {
		return outputText, err
	}
	return outputText, nil
}

func writeOCIArchiveFromLayout(layoutDir, archivePath string) error {
	for _, required := range []string{"oci-layout", "index.json"} {
		info, err := os.Stat(filepath.Join(layoutDir, required))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("OCI layout %s is missing %s", layoutDir, required)
		}
	}
	files := []string{"oci-layout", "index.json"}
	blobRoot := filepath.Join(layoutDir, "blobs")
	if stat, err := os.Stat(blobRoot); err == nil && stat.IsDir() {
		err = filepath.WalkDir(blobRoot, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("OCI layout contains non-regular file %s", p)
			}
			rel, err := filepath.Rel(layoutDir, p)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(files[2:])
	parent := filepath.Dir(archivePath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".kod-oci-archive-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	tw := tar.NewWriter(tmp)
	modTime := time.Unix(0, 0).UTC()
	for _, dir := range []string{"blobs/", "blobs/sha256/"} {
		if _, err := os.Stat(filepath.Join(layoutDir, filepath.FromSlash(dir))); err != nil {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: dir, Mode: 0o755, ModTime: modTime, Typeflag: tar.TypeDir}); err != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return err
		}
	}
	for _, rel := range files {
		abs := filepath.Join(layoutDir, filepath.FromSlash(rel))
		info, err := os.Stat(abs)
		if err != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: rel, Mode: 0o644, Size: info.Size(), ModTime: modTime, Typeflag: tar.TypeReg}); err != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return err
		}
		in, err := os.Open(abs)
		if err != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return err
		}
		_, copyErr := io.Copy(tw, in)
		closeErr := in.Close()
		if copyErr != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return copyErr
		}
		if closeErr != nil {
			_ = tw.Close()
			_ = tmp.Close()
			return closeErr
		}
	}
	if err := tw.Close(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, archivePath)
}

// VerifyContainerArchive verifies a packaged container archive against source
// provenance metadata, dispatching on the recorded image archive format.
func VerifyContainerArchive(archivePath, imageFormat string, expected SourceImageDigestInfo) (PackagedArchiveInfo, error) {
	format, err := NormalizeContainerImageFormat(imageFormat)
	if err != nil {
		return PackagedArchiveInfo{}, err
	}
	switch format {
	case types.ContainerImageFormatOCIArchive:
		return VerifyOCIArchive(archivePath, expected)
	default:
		return VerifyDockerArchive(archivePath, expected)
	}
}

// InspectOCIArchive validates an OCI layout archive and returns its manifest,
// config and layer identity.
func InspectOCIArchive(archivePath string) (PackagedArchiveInfo, error) {
	return inspectOCIArchive(archivePath, "")
}

// VerifyOCIArchive verifies an OCI layout archive against source provenance.
func VerifyOCIArchive(archivePath string, expected SourceImageDigestInfo) (PackagedArchiveInfo, error) {
	info, err := inspectOCIArchive(archivePath, expected.SourceManifestDigest)
	if err != nil {
		return info, err
	}
	if strings.TrimSpace(expected.SourceManifestDigest) != "" && !digestsEqual(info.ManifestDigest, expected.SourceManifestDigest) {
		return info, fmt.Errorf("OCI archive %s manifest digest %s does not match source manifest digest %s", archivePath, info.ManifestDigest, expected.SourceManifestDigest)
	}
	if strings.TrimSpace(expected.SourceConfigDigest) != "" && !digestsEqual(info.ConfigDigest, expected.SourceConfigDigest) {
		return info, fmt.Errorf("OCI archive %s config digest %s does not match source config digest %s", archivePath, info.ConfigDigest, expected.SourceConfigDigest)
	}
	if len(expected.SourceLayerDigests) > 0 && !stringSlicesEqual(info.LayerDigests, expected.SourceLayerDigests) {
		return info, fmt.Errorf("OCI archive %s layer digests do not match source layers", archivePath)
	}
	cfg, err := parseDigestConfig(info.RawConfig, archivePath)
	if err != nil {
		return info, err
	}
	if expected.SourceDiffIDs != nil && !stringSlicesEqual(cfg.RootFS.DiffIDs, expected.SourceDiffIDs) {
		return info, fmt.Errorf("OCI archive %s config rootfs diff IDs do not match source", archivePath)
	}
	if expected.SourceOS != "" && !strings.EqualFold(info.OS, expected.SourceOS) {
		return info, fmt.Errorf("OCI archive %s OS %q does not match source OS %q", archivePath, info.OS, expected.SourceOS)
	}
	if expected.SourceArchitecture != "" && !strings.EqualFold(info.Architecture, expected.SourceArchitecture) {
		return info, fmt.Errorf("OCI archive %s architecture %q does not match source architecture %q", archivePath, info.Architecture, expected.SourceArchitecture)
	}
	return info, nil
}

func inspectOCIArchive(archivePath, expectedManifestDigest string) (PackagedArchiveInfo, error) {
	var info PackagedArchiveInfo
	file, err := os.Open(archivePath)
	if err != nil {
		return info, err
	}
	defer file.Close()
	tr := tar.NewReader(file)
	var layoutBytes, indexBytes []byte
	smallBlobs := map[string][]byte{}
	blobSizes := map[string]int64{}
	seen := map[string]struct{}{}
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return info, fmt.Errorf("reading OCI archive %s: %w", archivePath, nextErr)
		}
		name := path.Clean(strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./"))
		if name == "." || name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.Contains(name, "\\") {
			return info, fmt.Errorf("unsafe OCI archive entry %q in %s", hdr.Name, archivePath)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return info, fmt.Errorf("unsupported OCI archive entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
		if _, exists := seen[name]; exists {
			return info, fmt.Errorf("duplicate OCI archive entry %q", name)
		}
		seen[name] = struct{}{}
		switch {
		case name == "oci-layout" || name == "index.json":
			if hdr.Size < 0 || hdr.Size > maxOCIArchiveLayoutMetadata {
				return info, fmt.Errorf("OCI archive metadata %s is too large (%d bytes)", name, hdr.Size)
			}
			data, readErr := io.ReadAll(io.LimitReader(tr, maxOCIArchiveLayoutMetadata))
			if readErr != nil {
				return info, fmt.Errorf("reading %s from OCI archive %s: %w", name, archivePath, readErr)
			}
			if int64(len(data)) != hdr.Size {
				return info, fmt.Errorf("short read for %s in OCI archive %s", name, archivePath)
			}
			if name == "oci-layout" {
				layoutBytes = data
			} else {
				indexBytes = data
			}
		case strings.HasPrefix(name, "blobs/sha256/"):
			digestHex := strings.TrimPrefix(name, "blobs/sha256/")
			if len(digestHex) != 64 || strings.ContainsAny(digestHex, "/") {
				return info, fmt.Errorf("invalid OCI blob path %q", name)
			}
			if _, err := hex.DecodeString(digestHex); err != nil {
				return info, fmt.Errorf("invalid OCI blob digest %q", digestHex)
			}
			if hdr.Size < 0 {
				return info, fmt.Errorf("invalid size for OCI blob %s", name)
			}
			hasher := sha256.New()
			buf := &bytes.Buffer{}
			writer := io.Writer(hasher)
			if hdr.Size <= maxOCIArchiveMetadataBlob {
				writer = io.MultiWriter(hasher, buf)
			}
			n, copyErr := io.Copy(writer, tr)
			if copyErr != nil {
				return info, fmt.Errorf("reading OCI blob %s: %w", name, copyErr)
			}
			if n != hdr.Size {
				return info, fmt.Errorf("short read for OCI blob %s", name)
			}
			if actual := hex.EncodeToString(hasher.Sum(nil)); actual != digestHex {
				return info, fmt.Errorf("OCI blob %s digest mismatch: got %s", name, actual)
			}
			blobSizes[digestHex] = hdr.Size
			if hdr.Size <= maxOCIArchiveMetadataBlob {
				smallBlobs[digestHex] = buf.Bytes()
			}
		default:
			// ORAS may create empty ingest directories; ignore other directory-like entries.
			if strings.HasPrefix(name, "ingest/") {
				continue
			}
			return info, fmt.Errorf("unexpected OCI archive entry %q", name)
		}
	}
	if layoutBytes == nil {
		return info, fmt.Errorf("OCI archive %s is missing oci-layout", archivePath)
	}
	if indexBytes == nil {
		return info, fmt.Errorf("OCI archive %s is missing index.json", archivePath)
	}
	var layout OCILayout
	if err := json.Unmarshal(layoutBytes, &layout); err != nil || layout.ImageLayoutVersion != OCILayoutVersion {
		return info, fmt.Errorf("OCI archive %s has invalid oci-layout", archivePath)
	}
	var index OCIIndex
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return info, fmt.Errorf("OCI archive %s has invalid index.json: %w", archivePath, err)
	}
	if index.SchemaVersion != 2 || (index.MediaType != "" && index.MediaType != OCIIndexMediaType && index.MediaType != "application/vnd.docker.distribution.manifest.list.v2+json") {
		return info, fmt.Errorf("OCI archive %s has unsupported index.json metadata", archivePath)
	}
	if len(index.Manifests) == 0 {
		return info, fmt.Errorf("OCI archive %s index.json has no manifests", archivePath)
	}
	var descriptor OCIDescriptor
	if strings.TrimSpace(expectedManifestDigest) != "" {
		for _, candidate := range index.Manifests {
			if digestsEqual(candidate.Digest, expectedManifestDigest) {
				descriptor = candidate
				break
			}
		}
		if descriptor.Digest == "" {
			return info, fmt.Errorf("OCI archive %s does not contain manifest digest %s", archivePath, expectedManifestDigest)
		}
	} else if len(index.Manifests) == 1 {
		descriptor = index.Manifests[0]
	} else {
		return info, fmt.Errorf("OCI archive %s contains %d manifests; expected one", archivePath, len(index.Manifests))
	}
	manifestHex, err := sha256DigestHex(descriptor.Digest)
	if err != nil {
		return info, fmt.Errorf("OCI archive %s manifest digest: %w", archivePath, err)
	}
	if _, ok := blobSizes[manifestHex]; !ok {
		return info, fmt.Errorf("OCI archive %s is missing manifest blob %s", archivePath, manifestHex)
	}
	if descriptor.Size > 0 && blobSizes[manifestHex] != descriptor.Size {
		return info, fmt.Errorf("OCI archive %s manifest size mismatch", archivePath)
	}
	if descriptor.MediaType != OCIManifestMediaType && descriptor.MediaType != "application/vnd.docker.distribution.manifest.v2+json" {
		return info, fmt.Errorf("OCI archive %s has unsupported manifest media type %q", archivePath, descriptor.MediaType)
	}
	manifestBytes, ok := smallBlobs[manifestHex]
	if !ok {
		return info, fmt.Errorf("OCI archive %s manifest blob is too large", archivePath)
	}
	var manifest OCIManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return info, fmt.Errorf("OCI archive %s has invalid manifest: %w", archivePath, err)
	}
	if manifest.SchemaVersion != 2 {
		return info, fmt.Errorf("OCI archive %s manifest schemaVersion must be 2", archivePath)
	}
	if manifest.MediaType != "" && manifest.MediaType != OCIManifestMediaType && manifest.MediaType != "application/vnd.docker.distribution.manifest.v2+json" {
		return info, fmt.Errorf("OCI archive %s has unsupported manifest media type %q", archivePath, manifest.MediaType)
	}
	configHex, err := sha256DigestHex(manifest.Config.Digest)
	if err != nil {
		return info, fmt.Errorf("OCI archive %s config digest: %w", archivePath, err)
	}
	configBytes, ok := smallBlobs[configHex]
	if !ok {
		return info, fmt.Errorf("OCI archive %s is missing or has an oversize config blob %s", archivePath, configHex)
	}
	if manifest.Config.Size > 0 && int64(len(configBytes)) != manifest.Config.Size {
		return info, fmt.Errorf("OCI archive %s config size mismatch", archivePath)
	}
	if _, ok := blobSizes[configHex]; !ok {
		return info, fmt.Errorf("OCI archive %s is missing config blob %s", archivePath, configHex)
	}
	cfg, err := parseDigestConfig(configBytes, archivePath)
	if err != nil {
		return info, err
	}
	layerDigests := make([]string, 0, len(manifest.Layers))
	for idx, layer := range manifest.Layers {
		layerHex, err := sha256DigestHex(layer.Digest)
		if err != nil {
			return info, fmt.Errorf("OCI archive %s layer %d digest: %w", archivePath, idx, err)
		}
		size, ok := blobSizes[layerHex]
		if !ok {
			return info, fmt.Errorf("OCI archive %s is missing layer blob %s", archivePath, layerHex)
		}
		if layer.Size > 0 && size != layer.Size {
			return info, fmt.Errorf("OCI archive %s layer %s size mismatch", archivePath, layerHex)
		}
		layerDigests = append(layerDigests, strings.ToLower(layer.Digest))
	}
	if len(cfg.RootFS.DiffIDs) > 0 && len(cfg.RootFS.DiffIDs) != len(layerDigests) {
		return info, fmt.Errorf("OCI archive %s config has %d rootfs diff IDs for %d layers", archivePath, len(cfg.RootFS.DiffIDs), len(layerDigests))
	}
	info.ManifestDigest = strings.ToLower(descriptor.Digest)
	info.ConfigDigest = strings.ToLower(manifest.Config.Digest)
	info.LayerDigests = layerDigests
	info.RawConfig = append([]byte(nil), configBytes...)
	info.OS = strings.ToLower(strings.TrimSpace(cfg.OS))
	info.Architecture = strings.ToLower(strings.TrimSpace(cfg.Architecture))
	return info, nil
}
