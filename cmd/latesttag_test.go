/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"strings"
	"testing"

	"kod/types"
)

func TestValidateContainerTagList(t *testing.T) {
	pinned := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: "1.2.3"}
	latest := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: "latest"}
	implicit := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: ""}
	pinnedDigest := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: "1.2.3", Digest: "sha256:" + strings.Repeat("a", 64)}
	latestDigest := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: "latest", Digest: "sha256:" + strings.Repeat("a", 64)}
	digestOnly := types.ContainerImage{Registry: "docker.io", Repository: "library/app", Tag: "", Digest: "sha256:" + strings.Repeat("a", 64)}

	cases := []struct {
		name           string
		containers     []types.ContainerImage
		digestsEnabled bool
		allowLatest    bool
		wantErr        string
	}{
		{"pinned tag allowed", []types.ContainerImage{pinned, pinnedDigest}, true, false, ""},
		{"explicit latest rejected", []types.ContainerImage{latest}, true, false, "uses the 'latest' tag"},
		{"implicit latest rejected", []types.ContainerImage{implicit}, true, false, "has no tag and resolves to 'latest'"},
		{"latest rejected names image", []types.ContainerImage{latest}, true, false, `docker.io/library/app:latest`},
		{"digest-pinned latest allowed when digests enabled", []types.ContainerImage{latestDigest, digestOnly}, true, false, ""},
		{"digest-pinned latest rejected when no-digests", []types.ContainerImage{latestDigest}, false, false, "uses the 'latest' tag"},
		{"allow-latest override permits latest", []types.ContainerImage{latest, implicit}, true, true, ""},
		{"error mentions override flag", []types.ContainerImage{latest}, true, false, "--allow-latest-tag"},
		{"error mentions resolve flag", []types.ContainerImage{latest}, true, false, "--resolve-latest-tag"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateContainerTagList(tc.containers, tc.digestsEnabled, tc.allowLatest)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateLocalOverlayContainerTags(t *testing.T) {
	local := types.KodPackageLocal{
		Containers: []types.KodPackageLocalContainer{{
			Registry:   "ghcr.io",
			Repository: "example/app",
			Tag:        "latest",
			Local:      types.ContainerImage{Registry: "registry.example", Repository: "kod/containers/ghcr.io/example/app", Tag: "latest"},
		}},
	}
	if err := validateLocalOverlayContainerTags(local, true, false); err == nil || !strings.Contains(err.Error(), "registry.example/kod/containers/ghcr.io/example/app:latest") {
		t.Fatalf("expected latest local overlay rejection naming local image, got %v", err)
	}
	if err := validateLocalOverlayContainerTags(local, true, true); err != nil {
		t.Fatalf("allow-latest should accept local overlay: %v", err)
	}
	local.Containers[0].Local.Tag = "1.0.0"
	if err := validateLocalOverlayContainerTags(local, true, false); err != nil {
		t.Fatalf("pinned local tag should be accepted: %v", err)
	}
}

func TestAllowLatestTagFlagsRegisteredAndScoped(t *testing.T) {
	checks := []struct {
		name string
		fn   func() bool
	}{
		{"package", func() bool { return packageCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"populate", func() bool { return populateCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"deploy", func() bool { return deployCmd.Flags().Lookup("allow-latest-tag") != nil }},
	}
	for _, check := range checks {
		if !check.fn() {
			t.Fatalf("%s command must register --allow-latest-tag", check.name)
		}
	}
	flag := packageCmd.Flags().Lookup("allow-latest-tag")
	if flag == nil || !strings.Contains(flag.Usage, "latest") || !strings.Contains(flag.Usage, "rejecting") {
		t.Fatalf("unexpected package allow-latest-tag help: %#v", flag)
	}
	if flag.DefValue != "false" {
		t.Fatalf("expected --allow-latest-tag default false, got %q", flag.DefValue)
	}
	excluded := []struct {
		name string
		fn   func() bool
	}{
		{"oci pack", func() bool { return ociPackCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"oci unpack", func() bool { return ociUnpackCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"oci push", func() bool { return ociPushCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"oci pull", func() bool { return ociPullCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"oci inspect", func() bool { return ociInspectCmd.Flags().Lookup("allow-latest-tag") != nil }},
		{"oci unpack/unpack", func() bool { return unpackCmd.Flags().Lookup("allow-latest-tag") != nil }},
	}
	for _, check := range excluded {
		if check.fn() {
			t.Fatalf("%s must remain outside the latest-tag rule and not register --allow-latest-tag", check.name)
		}
	}
}
