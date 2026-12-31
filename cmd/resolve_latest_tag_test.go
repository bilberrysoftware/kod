/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

func setupFakeResolveLatestSkopeo(t *testing.T, tags []string) string {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	quoted := make([]string, 0, len(tags))
	for _, tag := range tags {
		quoted = append(quoted, `"`+tag+`"`)
	}
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$SKOPEO_LOG"
` + fakeSkopeoDigestPrelude + `
if [ "$1" = "list-tags" ]; then
  printf '{"Tags":[` + strings.Join(quoted, ",") + `]}'
  exit 0
fi
exit 0
`
	installFakeCommand(t, binDir, "skopeo", script)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	logPath := filepath.Join(t.TempDir(), "skopeo.log")
	t.Setenv("SKOPEO_LOG", logPath)
	t.Setenv("TMPDIR", t.TempDir())
	return logPath
}

func TestResolveLatestTagFlagRegisteredSeparateAndCombinable(t *testing.T) {
	resolveFlag := packageCmd.Flags().Lookup("resolve-latest-tag")
	if resolveFlag == nil || resolveFlag.DefValue != "false" {
		t.Fatalf("package --resolve-latest-tag flag missing or default not false: %#v", resolveFlag)
	}
	allowFlag := packageCmd.Flags().Lookup("allow-latest-tag")
	if allowFlag == nil || allowFlag.DefValue != "false" {
		t.Fatalf("package --allow-latest-tag must remain separate and default false: %#v", allowFlag)
	}
	for _, cmd := range []struct {
		name string
		has  func(string) bool
	}{
		{"populate", func(n string) bool { return populateCmd.Flags().Lookup(n) != nil }},
		{"deploy", func(n string) bool { return deployCmd.Flags().Lookup(n) != nil }},
		{"oci pack", func(n string) bool { return ociPackCmd.Flags().Lookup(n) != nil }},
	} {
		if cmd.has("resolve-latest-tag") {
			t.Fatalf("%s must not register --resolve-latest-tag", cmd.name)
		}
	}
	// Both flags can be parsed together; there is no mutual-exclusion check.
	if err := packageCmd.Flags().Parse([]string{"--allow-latest-tag", "--resolve-latest-tag"}); err != nil {
		t.Fatalf("separate flags should be combinable: %v", err)
	}
	packageAllowLatestTag, packageResolveLatestTag = false, false
}

func TestFinaliseLatestTagAliasModes(t *testing.T) {
	cases := []struct {
		name           string
		tags           []string
		opts           ContainerDigestOptions
		wantErr        string
		wantTag        string
		wantAlias      string
		wantResolution string
		wantListTags   bool
	}{
		{
			name: "resolve only uses longest verified alias", tags: []string{"latest", "v1.0", "v1.0-slim"},
			opts: ContainerDigestOptions{ResolveLatest: true}, wantTag: "v1.0-slim", wantAlias: "v1.0-slim", wantResolution: "resolve-alias", wantListTags: true,
		},
		{
			name: "resolve only no alias fails with advice", tags: []string{"latest"},
			opts: ContainerDigestOptions{ResolveLatest: true}, wantErr: "--allow-latest-tag", wantListTags: true,
		},
		{
			name: "both flags no alias leaves latest", tags: []string{"latest"},
			opts: ContainerDigestOptions{AllowLatest: true, ResolveLatest: true}, wantTag: "latest", wantResolution: "allow-latest-unresolved", wantListTags: true,
		},
		{
			name: "allow only does not search aliases", tags: []string{"latest", "v1.0"},
			opts: ContainerDigestOptions{AllowLatest: true}, wantTag: "latest", wantResolution: "allow-latest", wantListTags: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logPath := setupFakeResolveLatestSkopeo(t, tc.tags)
			tempPath := t.TempDir()
			ctr := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "latest", RequestedTag: "latest"}
			writeFakeDigestArchive(t, containerArchivePath(tempPath, ctr))
			final, _, err := finaliseContainerDigestsWithOptions(tempPath, []types.ContainerImage{ctr}, []string{"docker.io"}, "linux", "amd64", tc.opts, filepath.Join(tempPath, "charts"), "", nil)
			logData, _ := os.ReadFile(logPath)
			didList := strings.Contains(string(logData), "list-tags")
			if didList != tc.wantListTags {
				t.Fatalf("list-tags invoked = %v, want %v (log=%s)", didList, tc.wantListTags, logData)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(final) != 1 {
				t.Fatalf("final containers = %#v", final)
			}
			got := final[0]
			if got.Tag != tc.wantTag || got.LatestResolution != tc.wantResolution || got.AliasTag != tc.wantAlias {
				t.Fatalf("final container = %#v; want tag=%q alias=%q resolution=%q", got, tc.wantTag, tc.wantAlias, tc.wantResolution)
			}
			if got.Digest == "" || len(got.AliasCandidates) != len(tc.tags)-1 && tc.wantAlias != "" {
				t.Fatalf("digest/candidates not recorded: %#v", got)
			}
			if tc.wantAlias != "" {
				if _, err := os.Stat(containerArchivePath(tempPath, got)); err != nil {
					t.Fatalf("alias archive missing: %v", err)
				}
				if _, err := os.Stat(containerArchivePath(tempPath, ctr)); !os.IsNotExist(err) {
					t.Fatalf("original latest archive still present: %v", err)
				}
			}
		})
	}
}

func TestGenerateDeploymentValuesAliasAndNoDigests(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	hint := types.ContainerImageHint{
		ParentPath: "image", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", DigestPath: "digest",
		PackagedImage: types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "v1.0-slim", Digest: digest},
	}
	hints := types.HintsFile{Images: []types.ContainerImageHint{hint}}
	containerFiles := map[string]string{"docker.io/example/app:v1.0-slim": "/tmp/alias.tar"}
	values := generateDeploymentValuesTo(hints, containerFiles, nil, nil, false, &bytes.Buffer{})
	imageMap := values["image"].(map[string]string)
	if imageMap["tag"] != "v1.0-slim" || imageMap["digest"] != digest {
		t.Fatalf("alias/digest values = %#v", imageMap)
	}
	if strings.Contains(imageMap["tag"], "latest") {
		t.Fatal("alias values unexpectedly contain latest")
	}
	noDigestValues := generateDeploymentValuesTo(hints, containerFiles, nil, nil, true, &bytes.Buffer{})
	noDigestMap := noDigestValues["image"].(map[string]string)
	if noDigestMap["tag"] != "v1.0-slim" {
		t.Fatalf("no-digests alias tag = %#v", noDigestMap)
	}
	if _, exists := noDigestMap["digest"]; exists {
		t.Fatalf("no-digests values unexpectedly include digest: %#v", noDigestMap)
	}
	// Allow-only latest still renders latest and digest where the hint supports it.
	allowHint := hint
	allowHint.PackagedImage.Tag = "latest"
	allowHints := types.HintsFile{Images: []types.ContainerImageHint{allowHint}}
	allowValues := generateDeploymentValuesTo(allowHints, map[string]string{"docker.io/example/app:latest": "/tmp/latest.tar"}, nil, nil, false, &bytes.Buffer{})
	allowMap := allowValues["image"].(map[string]string)
	if allowMap["tag"] != "latest" || allowMap["digest"] != digest {
		t.Fatalf("allow-only values = %#v", allowMap)
	}
}

func TestFinaliseLatestTagAbsentTagAlias(t *testing.T) {
	setupFakeResolveLatestSkopeo(t, []string{"latest", "v1.0"})
	tempPath := t.TempDir()
	ctr := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "", RequestedTag: ""}
	writeFakeDigestArchive(t, containerArchivePath(tempPath, ctr))
	final, _, err := finaliseContainerDigestsWithOptions(tempPath, []types.ContainerImage{ctr}, []string{"docker.io"}, "linux", "amd64", ContainerDigestOptions{ResolveLatest: true}, filepath.Join(tempPath, "charts"), "", nil)
	if err != nil {
		t.Fatalf("absent-tag alias resolution failed: %v", err)
	}
	if len(final) != 1 || final[0].Tag != "v1.0" || final[0].AliasTag != "v1.0" || final[0].LatestResolution != "resolve-alias" {
		t.Fatalf("absent-tag alias result = %#v", final)
	}
	if _, err := os.Stat(containerArchivePath(tempPath, final[0])); err != nil {
		t.Fatalf("absent-tag alias archive missing: %v", err)
	}
}
