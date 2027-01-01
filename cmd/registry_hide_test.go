/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
	"kod/types"
)

func TestRegistryMatchesHideRegexps(t *testing.T) {
	regexps, errs := compileHideRegistryRegexps([]string{`myinternalregistry\.local`})
	if len(errs) != 0 {
		t.Fatalf("unexpected compile errors: %v", errs)
	}
	if !registryMatchesHideRegexps("myinternalregistry.local", regexps) {
		t.Fatal("expected anchored pattern to match the registry")
	}
	if registryMatchesHideRegexps("myinternalregistry.local.example", regexps) {
		t.Fatal("anchored pattern must not match a longer registry name")
	}
	if registryMatchesHideRegexps("docker.io", regexps) {
		t.Fatal("unrelated registry must not match")
	}

	regexps, errs = compileHideRegistryRegexps([]string{`internal\.local`, `other\.local`})
	if len(errs) != 0 {
		t.Fatalf("unexpected compile errors for repeated patterns: %v", errs)
	}
	if !registryMatchesHideRegexps("internal.local", regexps) || !registryMatchesHideRegexps("other.local", regexps) {
		t.Fatal("expected each repeated pattern to match")
	}
	if registryMatchesHideRegexps("docker.io", regexps) {
		t.Fatal("unrelated registry must not match repeated patterns")
	}

	regexps, errs = compileHideRegistryRegexps([]string{`.*`})
	if len(errs) != 0 {
		t.Fatalf("unexpected compile errors for .*: %v", errs)
	}
	for _, registry := range []string{"docker.io", "quay.io", "ghcr.io", "internal.local", ""} {
		if !registryMatchesHideRegexps(registry, regexps) {
			t.Fatalf(".* should match registry %q", registry)
		}
	}
}

func TestHideMatchedRegistriesInContainersPreservesFields(t *testing.T) {
	containers := []types.ContainerImage{
		{Registry: "myinternalregistry.local", Repository: "docker.io/MYNAME", Tag: "myinternalregistry.local", Digest: "sha256:aaa"},
		{Registry: "docker.io", Repository: "library/redis", Tag: "7.0", Digest: "sha256:bbb"},
		{Registry: "other.local", Repository: "docker.io/OTHER", Tag: "1.0.0", Digest: "sha256:ccc"},
	}
	regexps, errs := compileHideRegistryRegexps([]string{`myinternalregistry\.local`})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	hideMatchedRegistriesInContainers(containers, regexps)
	if containers[0].Registry != "" {
		t.Fatalf("expected hidden registry to be cleared, got %q", containers[0].Registry)
	}
	if containers[0].Repository != "docker.io/MYNAME" || containers[0].Tag != "myinternalregistry.local" || containers[0].Digest != "sha256:aaa" {
		t.Fatalf("repository/tag/digest must be preserved: %#v", containers[0])
	}
	if containers[1].Registry != "docker.io" || containers[2].Registry != "other.local" {
		t.Fatalf("unmatched registries must be preserved: %#v", containers)
	}

	allRegexps, _ := compileHideRegistryRegexps([]string{`.*`})
	hideMatchedRegistriesInContainers(containers, allRegexps)
	for _, ctr := range containers {
		if ctr.Registry != "" {
			t.Fatalf(".* should hide all registries, got %q", ctr.Registry)
		}
	}
	if containers[0].Repository != "docker.io/MYNAME" || containers[0].Tag != "myinternalregistry.local" || containers[0].Digest != "sha256:aaa" {
		t.Fatalf(".* must preserve repository/tag/digest: %#v", containers[0])
	}
}

func TestHideMatchedRegistriesInHintsPreservesFields(t *testing.T) {
	hints := types.HintsFile{
		ChartRef: types.HelmChartReference{Name: "demo", Version: "1.0.0"},
		Images: []types.ContainerImageHint{
			{
				ParentPath:     "image",
				RegistryPath:   "registry",
				RepositoryPath: "repository",
				TagPath:        "tag",
				DigestPath:     "digest",
				PackagedImage: types.ContainerImage{
					Registry:   "myinternalregistry.local",
					Repository: "docker.io/MYNAME",
					Tag:        "myinternalregistry.local",
					Digest:     "sha256:aaa",
				},
			},
			{
				ParentPath:     "image",
				RegistryPath:   "registry",
				RepositoryPath: "repository",
				TagPath:        "tag",
				DigestPath:     "digest",
				PackagedImage: types.ContainerImage{
					Registry:   "quay.io",
					Repository: "prometheus/app",
					Tag:        "v1.0.0",
					Digest:     "sha256:bbb",
				},
			},
		},
	}
	regexps, _ := compileHideRegistryRegexps([]string{`myinternalregistry\.local`})
	hideMatchedRegistriesInHints(&hints, regexps)
	if hints.Images[0].PackagedImage.Registry != "" {
		t.Fatal("expected matching hint registry to be hidden")
	}
	if hints.Images[0].PackagedImage.Repository != "docker.io/MYNAME" ||
		hints.Images[0].PackagedImage.Tag != "myinternalregistry.local" ||
		hints.Images[0].PackagedImage.Digest != "sha256:aaa" {
		t.Fatalf("hint repository/tag/digest must be preserved: %#v", hints.Images[0].PackagedImage)
	}
	if hints.Images[0].ParentPath != "image" || hints.Images[0].RegistryPath != "registry" || hints.Images[0].TagPath != "tag" {
		t.Fatalf("hint paths must be preserved: %#v", hints.Images[0])
	}
	if hints.Images[1].PackagedImage.Registry != "quay.io" || hints.Images[1].PackagedImage.Tag != "v1.0.0" {
		t.Fatalf("unmatched hint must be unchanged: %#v", hints.Images[1].PackagedImage)
	}
}

func TestRewriteHintsFilesForHiddenRegistries(t *testing.T) {
	chartsDir := t.TempDir()
	rootHints := types.HintsFile{
		ChartRef: types.HelmChartReference{Name: "root", Version: "1.0.0"},
		Images: []types.ContainerImageHint{{
			ParentPath:     "image",
			RepositoryPath: "repository",
			TagPath:        "tag",
			PackagedImage: types.ContainerImage{
				Registry:   "internal.local",
				Repository: "docker.io/root",
				Tag:        "internal.local",
				Digest:     "sha256:root",
			},
		}},
	}
	childHints := types.HintsFile{
		ChartRef: types.HelmChartReference{Name: "child", Version: "2.0.0"},
		Images: []types.ContainerImageHint{{
			ParentPath:     "child.image",
			RepositoryPath: "repository",
			TagPath:        "tag",
			PackagedImage: types.ContainerImage{
				Registry:   "internal.local",
				Repository: "docker.io/child",
				Tag:        "2.0.0",
				Digest:     "sha256:child",
			},
		}},
	}
	for name, hints := range map[string]types.HintsFile{
		"root-1.0.0-hints.yaml":  rootHints,
		"child-2.0.0-hints.yaml": childHints,
	} {
		data, err := yaml.Marshal(hints)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(chartsDir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	regexps, _ := compileHideRegistryRegexps([]string{`internal\.local`})
	if err := rewriteHintsFilesForHiddenRegistries(chartsDir, regexps); err != nil {
		t.Fatal(err)
	}
	for name, wantRepo := range map[string]string{
		"root-1.0.0-hints.yaml":  "docker.io/root",
		"child-2.0.0-hints.yaml": "docker.io/child",
	} {
		data, err := os.ReadFile(filepath.Join(chartsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		hints := types.HintsFile{}
		if err := yaml.Unmarshal(data, &hints); err != nil {
			t.Fatal(err)
		}
		if len(hints.Images) != 1 || hints.Images[0].PackagedImage.Registry != "" {
			t.Fatalf("%s: expected registry hidden, got %#v", name, hints.Images)
		}
		if hints.Images[0].PackagedImage.Repository != wantRepo {
			t.Fatalf("%s: repository changed: %#v", name, hints.Images[0].PackagedImage)
		}
		if hints.Images[0].PackagedImage.Tag == "" || hints.Images[0].PackagedImage.Digest == "" {
			t.Fatalf("%s: tag/digest lost: %#v", name, hints.Images[0].PackagedImage)
		}
	}
}
