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
	"strings"

	"kod/types"
)

// SourceImageDigestInfo contains the verified digest identity of the single
// target-platform image selected from a source reference.
type SourceImageDigestInfo struct {
	SourceIndexDigest    string
	SourceManifestDigest string
	SourceConfigDigest   string
	SourceLayerDigests   []string
	SourceDiffIDs        []string
	SourceOS             string
	SourceArchitecture   string
	RawConfig            []byte
}

// PackagedArchiveInfo contains the verified identity of a docker-archive.
type PackagedArchiveInfo struct {
	ManifestDigest string
	ConfigDigest   string
	LayerDigests   []string
	RawConfig      []byte
	OS             string
	Architecture   string
}

// TargetImageDigestInfo contains the observed identity of a populated target image.
type TargetImageDigestInfo struct {
	ManifestDigest string
	ConfigDigest   string
	DiffIDs        []string
	OS             string
	Architecture   string
	RawConfig      []byte
}

type digestManifestDocument struct {
	MediaType string `json:"mediaType"`
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
			Variant      string `json:"variant"`
		} `json:"platform"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Layers []struct {
		Digest string `json:"digest"`
	} `json:"layers"`
}

type digestConfigDocument struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	RootFS       struct {
		Type    string   `json:"type"`
		DiffIDs []string `json:"diff_ids"`
	} `json:"rootfs"`
}

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func digestsEqual(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !digestsEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func skopeoInspectRaw(ref string) ([]byte, error) {
	cmd := exec.Command("skopeo", "inspect", "--raw", ref)
	ConfigureCommand(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("skopeo inspect --raw %s failed: %v: %s", ref, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func skopeoInspectRawConfig(ref string) ([]byte, error) {
	cmd := exec.Command("skopeo", "inspect", "--raw", "--config", ref)
	ConfigureCommand(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("skopeo inspect --raw --config %s failed: %v: %s", ref, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func parseDigestManifest(raw []byte, ref string) (digestManifestDocument, error) {
	doc := digestManifestDocument{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, fmt.Errorf("could not parse raw manifest for %s: %w", ref, err)
	}
	return doc, nil
}

func parseDigestConfig(raw []byte, ref string) (digestConfigDocument, error) {
	doc := digestConfigDocument{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, fmt.Errorf("could not parse raw config for %s: %w", ref, err)
	}
	return doc, nil
}

func platformMatches(osName, arch, targetOS, targetArch string) bool {
	if !strings.EqualFold(strings.TrimSpace(osName), strings.TrimSpace(targetOS)) {
		return false
	}
	found := strings.ToLower(strings.TrimSpace(arch))
	if normalized, err := normalizeArchitecture(found); err == nil {
		found = normalized
	}
	target := strings.ToLower(strings.TrimSpace(targetArch))
	if normalized, err := normalizeArchitecture(target); err == nil {
		target = normalized
	}
	return found == target
}

// ResolveSourceImageDigests resolves the selected target-platform manifest and
// its raw config from a source repository and tag. The top-level index digest
// is retained only as provenance.
func ResolveSourceImageDigests(repoRef, tag, targetOS, targetArch string) (SourceImageDigestInfo, error) {
	info := SourceImageDigestInfo{}
	sourceRef := repoRef
	if strings.TrimSpace(tag) != "" {
		sourceRef += ":" + strings.TrimSpace(tag)
	}
	raw, err := skopeoInspectRaw(sourceRef)
	if err != nil {
		return info, err
	}
	doc, err := parseDigestManifest(raw, sourceRef)
	if err != nil {
		return info, err
	}
	configRef := ""
	if len(doc.Manifests) > 0 {
		info.SourceIndexDigest = digestBytes(raw)
		selected := ""
		for _, descriptor := range doc.Manifests {
			if platformMatches(descriptor.Platform.OS, descriptor.Platform.Architecture, targetOS, targetArch) {
				selected = strings.TrimSpace(descriptor.Digest)
				break
			}
		}
		if selected == "" {
			return info, fmt.Errorf("no image found in image index for architecture %q, variant \"\", OS %q", targetArch, targetOS)
		}
		childRef := repoRef + "@" + selected
		childRaw, childErr := skopeoInspectRaw(childRef)
		if childErr != nil {
			return info, childErr
		}
		if !digestsEqual(digestBytes(childRaw), selected) {
			return info, fmt.Errorf("selected platform manifest digest mismatch for %s: got %s, expected %s", childRef, digestBytes(childRaw), selected)
		}
		childDoc, childParseErr := parseDigestManifest(childRaw, childRef)
		if childParseErr != nil {
			return info, childParseErr
		}
		if len(childDoc.Manifests) > 0 {
			return info, fmt.Errorf("selected platform reference %s unexpectedly resolved to another index", childRef)
		}
		info.SourceManifestDigest = selected
		doc = childDoc
		configRef = childRef
	} else {
		info.SourceManifestDigest = digestBytes(raw)
		configRef = repoRef + "@" + info.SourceManifestDigest
	}
	if strings.TrimSpace(doc.Config.Digest) == "" {
		return info, fmt.Errorf("source manifest for %s is missing config digest", sourceRef)
	}
	info.SourceConfigDigest = strings.TrimSpace(doc.Config.Digest)
	info.SourceLayerDigests = make([]string, 0, len(doc.Layers))
	for _, layer := range doc.Layers {
		if strings.TrimSpace(layer.Digest) == "" {
			return info, fmt.Errorf("source manifest for %s contains a layer with an empty digest", sourceRef)
		}
		info.SourceLayerDigests = append(info.SourceLayerDigests, strings.TrimSpace(layer.Digest))
	}
	configRaw, err := skopeoInspectRawConfig(configRef)
	if err != nil {
		return info, err
	}
	if !digestsEqual(digestBytes(configRaw), info.SourceConfigDigest) {
		return info, fmt.Errorf("source config digest mismatch for %s: got %s, expected %s", configRef, digestBytes(configRaw), info.SourceConfigDigest)
	}
	cfg, err := parseDigestConfig(configRaw, configRef)
	if err != nil {
		return info, err
	}
	if strings.TrimSpace(cfg.OS) == "" || strings.TrimSpace(cfg.Architecture) == "" {
		return info, fmt.Errorf("source config for %s is missing OS or architecture metadata", configRef)
	}
	if archErr := ValidateTargetImageArchitecture(repoRef, cfg.OS, cfg.Architecture, targetOS, targetArch); archErr != nil {
		return info, archErr
	}
	if len(info.SourceLayerDigests) > 0 && len(cfg.RootFS.DiffIDs) != len(info.SourceLayerDigests) {
		return info, fmt.Errorf("source config for %s has %d rootfs diff IDs for %d layers", configRef, len(cfg.RootFS.DiffIDs), len(info.SourceLayerDigests))
	}
	info.SourceDiffIDs = make([]string, 0, len(cfg.RootFS.DiffIDs))
	for _, diffID := range cfg.RootFS.DiffIDs {
		if strings.TrimSpace(diffID) == "" {
			return info, fmt.Errorf("source config for %s contains an empty rootfs diff ID", configRef)
		}
		info.SourceDiffIDs = append(info.SourceDiffIDs, strings.TrimSpace(diffID))
	}
	info.SourceOS = strings.ToLower(strings.TrimSpace(cfg.OS))
	info.SourceArchitecture = strings.ToLower(strings.TrimSpace(cfg.Architecture))
	info.RawConfig = append([]byte(nil), configRaw...)
	return info, nil
}

// ContainerDigests converts verified source metadata into the optional package
// schema block.
func (info SourceImageDigestInfo) ContainerDigests(packagedManifestDigest string) *types.ContainerImageDigests {
	return &types.ContainerImageDigests{
		SourceIndexDigest:      info.SourceIndexDigest,
		SourceManifestDigest:   info.SourceManifestDigest,
		SourceConfigDigest:     info.SourceConfigDigest,
		SourceLayerDigests:     append([]string(nil), info.SourceLayerDigests...),
		SourceDiffIDs:          append([]string(nil), info.SourceDiffIDs...),
		PackagedManifestDigest: packagedManifestDigest,
	}
}

// SourceDigestInfoFromMetadata recreates the fields needed to verify an
// existing docker-archive from recorded package metadata.
func SourceDigestInfoFromMetadata(metadata *types.ContainerImageDigests) SourceImageDigestInfo {
	if metadata == nil {
		return SourceImageDigestInfo{}
	}
	return SourceImageDigestInfo{
		SourceIndexDigest:    metadata.SourceIndexDigest,
		SourceManifestDigest: metadata.SourceManifestDigest,
		SourceConfigDigest:   metadata.SourceConfigDigest,
		SourceLayerDigests:   append([]string(nil), metadata.SourceLayerDigests...),
		SourceDiffIDs:        append([]string(nil), metadata.SourceDiffIDs...),
	}
}

// VerifyDockerArchive verifies the archive manifest, config and layer content
// against the selected source image metadata. Docker-archive stores
// uncompressed layers equal to the source config rootfs.diff_ids.
func VerifyDockerArchive(archivePath string, expected SourceImageDigestInfo) (PackagedArchiveInfo, error) {
	info := PackagedArchiveInfo{}
	archiveRef := "docker-archive:" + archivePath
	raw, err := skopeoInspectRaw(archiveRef)
	if err != nil {
		return info, err
	}
	doc, err := parseDigestManifest(raw, archiveRef)
	if err != nil {
		return info, err
	}
	if len(doc.Manifests) > 0 {
		return info, fmt.Errorf("docker archive %s unexpectedly resolved to an index", archivePath)
	}
	info.ManifestDigest = digestBytes(raw)
	if !digestsEqual(doc.Config.Digest, expected.SourceConfigDigest) {
		return info, fmt.Errorf("docker archive %s config digest %s does not match source config digest %s", archivePath, doc.Config.Digest, expected.SourceConfigDigest)
	}
	archiveLayers := make([]string, 0, len(doc.Layers))
	for _, layer := range doc.Layers {
		archiveLayers = append(archiveLayers, strings.TrimSpace(layer.Digest))
	}
	if !stringSlicesEqual(archiveLayers, expected.SourceDiffIDs) {
		return info, fmt.Errorf("docker archive %s layer digests do not match source rootfs diff IDs", archivePath)
	}
	cfgRaw, err := skopeoInspectRawConfig(archiveRef)
	if err != nil {
		return info, err
	}
	if !digestsEqual(digestBytes(cfgRaw), expected.SourceConfigDigest) {
		return info, fmt.Errorf("docker archive %s config bytes do not match source config digest %s", archivePath, expected.SourceConfigDigest)
	}
	if err := verifyDockerArchiveTar(archivePath, expected.SourceConfigDigest, expected.SourceDiffIDs); err != nil {
		return info, err
	}
	archiveConfig, err := parseDigestConfig(cfgRaw, archiveRef)
	if err != nil {
		return info, err
	}
	info.ConfigDigest = expected.SourceConfigDigest
	info.LayerDigests = append([]string(nil), expected.SourceDiffIDs...)
	info.RawConfig = append([]byte(nil), cfgRaw...)
	info.OS = strings.ToLower(strings.TrimSpace(archiveConfig.OS))
	info.Architecture = strings.ToLower(strings.TrimSpace(archiveConfig.Architecture))
	return info, nil
}

func verifyDockerArchiveTar(archivePath, expectedConfigDigest string, expectedLayerDigests []string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("could not open docker archive %s: %w", archivePath, err)
	}
	defer file.Close()
	tr := tar.NewReader(file)
	fileDigests := map[string]string{}
	var manifestBytes []byte
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return fmt.Errorf("could not read docker archive %s: %w", archivePath, nextErr)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		cleanName := path.Clean(strings.TrimPrefix(strings.ReplaceAll(header.Name, "\\", "/"), "./"))
		if cleanName == "manifest.json" {
			data, readErr := io.ReadAll(io.LimitReader(tr, 1<<20))
			if readErr != nil {
				return fmt.Errorf("could not read docker archive manifest.json: %w", readErr)
			}
			manifestBytes = data
			continue
		}
		hash := sha256.New()
		if _, copyErr := io.Copy(hash, tr); copyErr != nil {
			return fmt.Errorf("could not hash docker archive member %s: %w", header.Name, copyErr)
		}
		fileDigests[cleanName] = "sha256:" + hex.EncodeToString(hash.Sum(nil))
	}
	if len(manifestBytes) == 0 {
		return fmt.Errorf("docker archive %s is missing manifest.json", archivePath)
	}
	var manifests []struct {
		Config string   `json:"Config"`
		Layers []string `json:"Layers"`
	}
	if err := json.Unmarshal(manifestBytes, &manifests); err != nil {
		return fmt.Errorf("could not parse docker archive %s manifest.json: %w", archivePath, err)
	}
	if len(manifests) == 0 {
		return fmt.Errorf("docker archive %s manifest.json has no image entries", archivePath)
	}
	entry := manifests[0]
	configName := path.Clean(strings.TrimPrefix(strings.ReplaceAll(entry.Config, "\\", "/"), "./"))
	if got := fileDigests[configName]; !digestsEqual(got, expectedConfigDigest) {
		return fmt.Errorf("docker archive %s config member %s digest %s does not match source config digest %s", archivePath, configName, got, expectedConfigDigest)
	}
	if len(entry.Layers) != len(expectedLayerDigests) {
		return fmt.Errorf("docker archive %s manifest lists %d layers but source has %d", archivePath, len(entry.Layers), len(expectedLayerDigests))
	}
	for idx, layerName := range entry.Layers {
		cleanLayer := path.Clean(strings.TrimPrefix(strings.ReplaceAll(layerName, "\\", "/"), "./"))
		if got := fileDigests[cleanLayer]; !digestsEqual(got, expectedLayerDigests[idx]) {
			return fmt.Errorf("docker archive %s layer member %s digest %s does not match source diff ID %s", archivePath, cleanLayer, got, expectedLayerDigests[idx])
		}
	}
	return nil
}

// ResolveTargetImageDigests inspects a populated target reference and returns
// the actual manifest/config/diff ID identity exposed by the registry.
func ResolveTargetImageDigests(ref string) (TargetImageDigestInfo, error) {
	info := TargetImageDigestInfo{}
	raw, err := skopeoInspectRaw(ref)
	if err != nil {
		return info, err
	}
	doc, err := parseDigestManifest(raw, ref)
	if err != nil {
		return info, err
	}
	if len(doc.Manifests) > 0 {
		return info, fmt.Errorf("target image %s resolved to an index; expected a single-platform manifest", ref)
	}
	if strings.TrimSpace(doc.Config.Digest) == "" {
		return info, fmt.Errorf("target manifest for %s is missing config digest", ref)
	}
	info.ManifestDigest = digestBytes(raw)
	info.ConfigDigest = strings.TrimSpace(doc.Config.Digest)
	cfgRaw, err := skopeoInspectRawConfig(ref)
	if err != nil {
		return info, err
	}
	if !digestsEqual(digestBytes(cfgRaw), info.ConfigDigest) {
		return info, fmt.Errorf("target config digest mismatch for %s: got %s, expected %s", ref, digestBytes(cfgRaw), info.ConfigDigest)
	}
	cfg, err := parseDigestConfig(cfgRaw, ref)
	if err != nil {
		return info, err
	}
	info.OS = strings.ToLower(strings.TrimSpace(cfg.OS))
	info.Architecture = strings.ToLower(strings.TrimSpace(cfg.Architecture))
	info.DiffIDs = make([]string, 0, len(cfg.RootFS.DiffIDs))
	for _, diffID := range cfg.RootFS.DiffIDs {
		info.DiffIDs = append(info.DiffIDs, strings.TrimSpace(diffID))
	}
	info.RawConfig = append([]byte(nil), cfgRaw...)
	return info, nil
}

func stripNullValues(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		out := map[string]interface{}{}
		for key, child := range typed {
			if child == nil {
				continue
			}
			out[key] = stripNullValues(child)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(typed))
		for i, child := range typed {
			out[i] = stripNullValues(child)
		}
		return out
	default:
		return value
	}
}

func configsSemanticallyEqual(sourceRaw, targetRaw []byte) (bool, error) {
	sourceValue := interface{}(nil)
	targetValue := interface{}(nil)
	if err := json.Unmarshal(sourceRaw, &sourceValue); err != nil {
		return false, err
	}
	if err := json.Unmarshal(targetRaw, &targetValue); err != nil {
		return false, err
	}
	sourceValue = stripNullValues(sourceValue)
	targetValue = stripNullValues(targetValue)
	sourceMap, sourceOK := sourceValue.(map[string]interface{})
	targetMap, targetOK := targetValue.(map[string]interface{})
	if sourceOK && targetOK {
		normaliseDockerV1Config(sourceMap)
		normaliseDockerV1Config(targetMap)
	}
	if sourceOK && targetOK {
		sourceConfig, sourceConfigOK := sourceMap["config"].(map[string]interface{})
		targetConfig, targetConfigOK := targetMap["config"].(map[string]interface{})
		if sourceConfigOK && targetConfigOK {
			if _, targetHasHealthcheck := targetConfig["Healthcheck"]; !targetHasHealthcheck {
				// Docker-to-OCI registry conversion drops Docker-specific
				// Healthcheck metadata; it is not part of Kubernetes image identity.
				delete(sourceConfig, "Healthcheck")
			}
		}
	}
	sourceCanonical, err := json.Marshal(sourceValue)
	if err != nil {
		return false, err
	}
	targetCanonical, err := json.Marshal(targetValue)
	if err != nil {
		return false, err
	}
	return bytes.Equal(sourceCanonical, targetCanonical), nil
}

// normaliseDockerV1Config removes Docker-v1-only image/container metadata and
// empty default config fields that registry conversions to OCI image configs
// omit. Runtime image configuration (Cmd, Entrypoint, Env, User, WorkingDir,
// Labels, ExposedPorts, Volumes, StopSignal, Healthcheck, etc.) is retained.
// Shell is a Docker image-config field that the OCI image config specification
// does not include, so registries drop it when converting manifests to OCI.
func normaliseDockerV1Config(doc map[string]interface{}) {
	for _, key := range []string{"container", "container_config", "docker_version"} {
		delete(doc, key)
	}
	for key := range doc {
		if strings.HasPrefix(key, "moby.buildkit.") {
			delete(doc, key)
		}
	}
	config, ok := doc["config"].(map[string]interface{})
	if !ok {
		return
	}
	for _, key := range []string{
		"AttachStderr", "AttachStdin", "AttachStdout", "Domainname",
		"Hostname", "Image", "OnBuild", "OpenStdin", "Shell", "StdinOnce",
		"StopTimeout", "Tty",
	} {
		delete(config, key)
	}
	for key, value := range config {
		if isEmptyConfigValue(value) {
			delete(config, key)
		}
	}
	if len(config) == 0 {
		delete(doc, "config")
	}
}

func isEmptyConfigValue(value interface{}) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case bool:
		return !typed
	case []interface{}:
		return len(typed) == 0
	case map[string]interface{}:
		return len(typed) == 0
	default:
		return false
	}
}

// ConfigsSemanticallyEqualRaw compares two raw image config blobs while
// ignoring JSON key order and null-valued optional fields.
func ConfigsSemanticallyEqualRaw(sourceRaw, targetRaw []byte) (bool, error) {
	sourceConfig := digestConfigDocument{}
	if err := json.Unmarshal(sourceRaw, &sourceConfig); err != nil {
		return false, err
	}
	targetConfig := digestConfigDocument{}
	if err := json.Unmarshal(targetRaw, &targetConfig); err != nil {
		return false, err
	}
	if strings.TrimSpace(sourceConfig.OS) == "" || strings.TrimSpace(sourceConfig.Architecture) == "" || sourceConfig.RootFS.DiffIDs == nil {
		return false, fmt.Errorf("source data is not an image config")
	}
	if strings.TrimSpace(targetConfig.OS) == "" || strings.TrimSpace(targetConfig.Architecture) == "" || targetConfig.RootFS.DiffIDs == nil {
		return false, fmt.Errorf("target data is not an image config")
	}
	return configsSemanticallyEqual(sourceRaw, targetRaw)
}

// VerifyTargetImageAgainstSource verifies that a populated target manifest
// carries the selected source platform identity. Registry rewrites may reorder
// config keys or drop null optional fields, so configs are compared
// semantically while rootfs.diff_ids remain strictly ordered.
func VerifyTargetImageAgainstSource(ref string, expected SourceImageDigestInfo) (TargetImageDigestInfo, error) {
	target, err := ResolveTargetImageDigests(ref)
	if err != nil {
		return target, err
	}
	if expected.SourceOS != "" && target.OS != expected.SourceOS {
		return target, fmt.Errorf("target image %s OS %q does not match source OS %q", ref, target.OS, expected.SourceOS)
	}
	if expected.SourceArchitecture != "" && target.Architecture != expected.SourceArchitecture {
		return target, fmt.Errorf("target image %s architecture %q does not match source architecture %q", ref, target.Architecture, expected.SourceArchitecture)
	}
	if len(expected.SourceDiffIDs) != len(target.DiffIDs) || !stringSlicesEqual(target.DiffIDs, expected.SourceDiffIDs) {
		return target, fmt.Errorf("target image %s rootfs diff IDs do not match source rootfs diff IDs", ref)
	}
	if len(expected.RawConfig) > 0 {
		equal, compareErr := configsSemanticallyEqual(expected.RawConfig, target.RawConfig)
		if compareErr != nil {
			return target, fmt.Errorf("could not compare source and target configs for %s: %w", ref, compareErr)
		}
		if !equal {
			return target, fmt.Errorf("target image %s config does not semantically match source config", ref)
		}
	}
	return target, nil
}

// VerifyTargetImageStable verifies that a target still exposes the exact
// manifest/config/diff ID identity recorded after populate.
func VerifyTargetImageStable(ref string, expected types.ContainerImageDigests) error {
	if strings.TrimSpace(expected.TargetManifestDigest) == "" {
		return fmt.Errorf("target image %s has no recorded target manifest digest", ref)
	}
	target, err := ResolveTargetImageDigests(ref)
	if err != nil {
		return err
	}
	if !digestsEqual(target.ManifestDigest, expected.TargetManifestDigest) {
		return fmt.Errorf("target image %s manifest digest %s does not match recorded target digest %s", ref, target.ManifestDigest, expected.TargetManifestDigest)
	}
	if strings.TrimSpace(expected.TargetConfigDigest) != "" && !digestsEqual(target.ConfigDigest, expected.TargetConfigDigest) {
		return fmt.Errorf("target image %s config digest %s does not match recorded target config digest %s", ref, target.ConfigDigest, expected.TargetConfigDigest)
	}
	if len(expected.TargetDiffIDs) > 0 && !stringSlicesEqual(target.DiffIDs, expected.TargetDiffIDs) {
		return fmt.Errorf("target image %s rootfs diff IDs do not match recorded target diff IDs", ref)
	}
	return nil
}
