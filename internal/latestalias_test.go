/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal/supplychain"
	"kod/types"

	"gopkg.in/yaml.v3"
)

func TestResolveLatestTagAliasLongestAndTieBreak(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	tags := []string{"latest", "v1", "v1-slim", "longer-alias", "tie-b", "tie-a", "wrong"}
	resolve := func(_ string, tag, _, _ string) (SourceImageDigestInfo, error) {
		if tag == "wrong" {
			return SourceImageDigestInfo{SourceManifestDigest: "sha256:" + strings.Repeat("b", 64)}, nil
		}
		return SourceImageDigestInfo{SourceManifestDigest: digest}, nil
	}
	result, err := ResolveLatestTagAlias("docker://example/repo", digest, "linux", "amd64", func(string) ([]string, error) { return tags, nil }, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if result.Alias != "longer-alias" {
		t.Fatalf("alias = %q, want longer-alias", result.Alias)
	}
	if len(result.Candidates) != 5 {
		t.Fatalf("candidates = %#v, want 5 verified", result.Candidates)
	}
	if result.Candidates[0] != "longer-alias" || result.Candidates[len(result.Candidates)-1] != "v1-slim" {
		t.Fatalf("candidates not sorted: %#v", result.Candidates)
	}
	// Equal-length tie-break is lexicographically ascending.
	tieTags := []string{"latest", "tie-b", "tie-a"}
	tieResult, err := ResolveLatestTagAlias("docker://example/repo", digest, "linux", "amd64", func(string) ([]string, error) { return tieTags, nil }, resolve)
	if err != nil || tieResult.Alias != "tie-a" {
		t.Fatalf("tie-break alias = %q, %v; want tie-a", tieResult.Alias, err)
	}
}

func TestResolveLatestTagAliasErrorsAndNonMatches(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	// Platform-mismatch candidate is recorded as a non-match and skipped.
	resolvePlatform := func(_ string, tag, _, _ string) (SourceImageDigestInfo, error) {
		if tag == "arm-only" {
			return SourceImageDigestInfo{}, errors.New("no image found in image index for architecture \"amd64\"")
		}
		return SourceImageDigestInfo{SourceManifestDigest: digest}, nil
	}
	result, err := ResolveLatestTagAlias("docker://example/repo", digest, "linux", "amd64", func(string) ([]string, error) { return []string{"latest", "arm-only", "good"}, nil }, resolvePlatform)
	if err != nil || result.Alias != "good" || len(result.NonMatches) != 1 {
		t.Fatalf("platform skip result = %#v, %v", result, err)
	}
	// Transport/auth/inspect errors fail clearly and are not treated as non-matches.
	resolveTransport := func(string, string, string, string) (SourceImageDigestInfo, error) {
		return SourceImageDigestInfo{}, errors.New("unauthorized: authentication required")
	}
	if _, err := ResolveLatestTagAlias("docker://example/repo", digest, "linux", "amd64", func(string) ([]string, error) { return []string{"candidate"}, nil }, resolveTransport); err == nil || !strings.Contains(err.Error(), "resolving alias candidate") {
		t.Fatalf("transport error = %v; want clear candidate failure", err)
	}
	if _, err := ResolveLatestTagAlias("docker://example/repo", digest, "linux", "amd64", func(string) ([]string, error) { return nil, errors.New("registry unreachable") }, resolvePlatform); err == nil || !strings.Contains(err.Error(), "listing repository tags") {
		t.Fatalf("list error = %v; want listing failure", err)
	}
}

func TestSynchroniseHintsWithAliasProvenance(t *testing.T) {
	dir := t.TempDir()
	hints := types.HintsFile{
		Format:        types.KodHintsFormat,
		FormatVersion: types.KodHintsFormatVersion,
		ChartRef:      types.HelmChartReference{Name: "demo", Version: "1.0.0"},
		Images: []types.ContainerImageHint{{
			ParentPath: "image", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", DigestPath: "digest",
			PackagedImage: types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "latest"},
		}},
	}
	data, err := yaml.Marshal(hints)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "demo-1.0.0-hints.yaml"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	container := types.ContainerImage{
		Registry: "docker.io", Repository: "example/app", Tag: "v1.0-slim", Digest: "sha256:" + strings.Repeat("a", 64),
		RequestedTag: "latest", AliasTag: "v1.0-slim", AliasCandidates: []string{"v1.0", "v1.0-slim"}, LatestResolution: "resolve-alias",
	}
	if err := SynchroniseHintsWithContainers(dir, []types.ContainerImage{container}); err != nil {
		t.Fatal(err)
	}
	updatedData, err := os.ReadFile(filepath.Join(dir, "demo-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var updated types.HintsFile
	if err := yaml.Unmarshal(updatedData, &updated); err != nil {
		t.Fatal(err)
	}
	img := updated.Images[0].PackagedImage
	if img.Tag != "v1.0-slim" || img.RequestedTag != "latest" || img.AliasTag != "v1.0-slim" || img.LatestResolution != "resolve-alias" || len(img.AliasCandidates) != 2 {
		t.Fatalf("alias provenance not propagated: %#v", img)
	}
	if _, err := supplychain.WriteSumfile(dir); err != nil {
		t.Fatalf("sumfile with alias provenance failed: %v", err)
	}
	if _, _, err := supplychain.VerifySumfileDir(dir, false); err != nil {
		t.Fatalf("sumfile verification with alias provenance failed: %v", err)
	}
	if _, _, err := supplychain.WriteSPDXSBOM(dir, supplychain.SBOMInput{Name: "demo", Version: "1.0.0", SignatureAlgorithm: supplychain.TierBoth}); err != nil {
		t.Fatalf("SBOM with alias provenance failed: %v", err)
	}
}

func TestValidateKodPackageLocalProvenanceMismatch(t *testing.T) {
	pkg := types.Package{
		Format: types.KodpkgFormat, FormatVersion: types.KodpkgFormatVersion, Arch: "amd64", Type: "helm", Name: "demo", Version: "1.0.0",
		Containers: []types.ContainerImage{{
			Registry: "docker.io", Repository: "example/app", Tag: "v1.0", Digest: "sha256:" + strings.Repeat("a", 64),
			RequestedTag: "latest", AliasTag: "v1.0", AliasCandidates: []string{"v1.0", "v1.0-slim"}, LatestResolution: "resolve-alias",
		}},
	}
	local := types.KodPackageLocal{
		Format: types.KodPackageLocalFormat, FormatVersion: types.KodPackageLocalFormatVersion, Arch: "amd64", Type: "helm", Name: "demo", Version: "1.0.0",
		Containers: []types.KodPackageLocalContainer{{
			Registry: "docker.io", Repository: "example/app", Tag: "v1.0", Digest: "sha256:" + strings.Repeat("a", 64),
			RequestedTag: "latest", AliasTag: "v1.0", AliasCandidates: []string{"v1.0", "v1.0-slim"}, LatestResolution: "resolve-alias",
			Local: types.ContainerImage{Registry: "registry.example", Repository: "kod/containers/docker.io/example/app", Tag: "v1.0", Digest: "sha256:" + strings.Repeat("a", 64)},
		}},
	}
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err != nil {
		t.Fatalf("matching provenance rejected: %v", err)
	}
	local.Containers[0].AliasTag = "v1.0-other"
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err == nil {
		t.Fatal("mismatched local provenance accepted")
	}
}
