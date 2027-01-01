/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"strings"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func TestSelectContainerTagFromRepoTags(t *testing.T) {
	cases := []struct {
		name         string
		requestedTag string
		repoTags     []string
		want         string
	}{
		{name: "requested version present", requestedTag: "1.2.3", repoTags: []string{"latest", "1.2.3", "1.2.2"}, want: "1.2.3"},
		{name: "requested version present after v prefix correction", requestedTag: "1.2.3", repoTags: []string{"latest", "v1.2.3"}, want: "v1.2.3"},
		{name: "requested v version present without v", requestedTag: "v1.2.3", repoTags: []string{"latest", "1.2.3"}, want: "1.2.3"},
		{name: "missing requested version falls back to latest", requestedTag: "9.9.9", repoTags: []string{"1.2.3", "latest", "1.1.0"}, want: "latest"},
		{name: "missing requested version and no latest uses first listed", requestedTag: "9.9.9", repoTags: []string{"2026.12.01", "2026.11.01", "2026.10.01"}, want: "2026.12.01"},
		{name: "empty requested tag chooses latest", requestedTag: "", repoTags: []string{"1.2.3", "latest"}, want: "latest"},
		{name: "empty requested tag with no latest uses first listed", requestedTag: "", repoTags: []string{"2.0.0", "1.0.0"}, want: "2.0.0"},
		{name: "empty repo tags keeps requested tag", requestedTag: "1.2.3", repoTags: nil, want: "1.2.3"},
		{name: "blank repo tags ignored", requestedTag: "1.2.3", repoTags: []string{"", " ", "latest"}, want: "latest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SelectContainerTagFromRepoTags(tc.requestedTag, tc.repoTags); got != tc.want {
				t.Fatalf("SelectContainerTagFromRepoTags(%q, %v) = %q, want %q", tc.requestedTag, tc.repoTags, got, tc.want)
			}
		})
	}
}

func TestSelectContainerTagFromInspectParsesRepresentativeSkopeoJSON(t *testing.T) {
	inspectJSON := []byte(`{
  "Name": "quay.io/example/component",
  "Digest": "sha256:0123456789abcdef",
  "RepoTags": ["latest", "2.4.0", "2.3.1"],
  "Created": "2026-12-01T10:00:00Z",
  "Architecture": "amd64",
  "Os": "linux"
}`)
	var inspect types.SkopeoInspectResult
	if err := yaml.Unmarshal(inspectJSON, &inspect); err != nil {
		t.Fatalf("failed to unmarshal representative skopeo inspect JSON: %v", err)
	}
	if got := SelectContainerTagFromInspect("2.4.0", inspect); got != "2.4.0" {
		t.Fatalf("expected requested version from RepoTags, got %q", got)
	}
	inspect.RepoTags = []string{"2.4.0"}
	if got := SelectContainerTagFromInspect("9.9.9", inspect); got != "2.4.0" {
		t.Fatalf("expected first listed tag when latest absent, got %q", got)
	}
}

func TestIsLatestContainerTag(t *testing.T) {
	cases := map[string]bool{
		"":           true,
		"latest":     true,
		"LATEST":     true,
		" latest ":   true,
		"1.2.3":      false,
		"latest-foo": false,
		"v1.2.3":     false,
	}
	for tag, want := range cases {
		if got := IsLatestContainerTag(tag); got != want {
			t.Fatalf("IsLatestContainerTag(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestSuggestedPinnedContainerTagFromInspect(t *testing.T) {
	inspect := types.SkopeoInspectResult{RepoTags: []string{"latest", "2.4.0", "2.3.1"}}
	cases := []struct {
		name         string
		requestedTag string
		want         string
	}{
		{"explicit latest suggests first pinned tag", "latest", "2.4.0"},
		{"missing requested tag suggests first pinned tag", "9.9.9", "2.4.0"},
		{"requested pinned tag is suggested", "2.3.1", "2.3.1"},
		{"absent tag suggests first pinned tag", "", "2.4.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SuggestedPinnedContainerTagFromInspect(tc.requestedTag, inspect); got != tc.want {
				t.Fatalf("SuggestedPinnedContainerTagFromInspect(%q) = %q, want %q", tc.requestedTag, got, tc.want)
			}
		})
	}
	onlyLatest := types.SkopeoInspectResult{RepoTags: []string{"latest", "", " "}}
	if got := SuggestedPinnedContainerTagFromInspect("latest", onlyLatest); got != "" {
		t.Fatalf("only-latest tags should have no pinned suggestion, got %q", got)
	}
}

func TestValidateContainerTagPolicy(t *testing.T) {
	cases := []struct {
		name      string
		imageRef  string
		tag       string
		digest    string
		suggested string
		allow     bool
		wantErr   string
	}{
		{"explicit latest rejected with suggestion", "docker.io/library/busybox", "latest", "", "1.37.0", false, `for example "1.37.0"`},
		{"explicit latest rejected without suggestion", "docker.io/library/busybox:latest", "latest", "", "", false, "pin a specific version tag or digest"},
		{"implicit latest rejected", "quay.io/example/app", "", "", "2.0.0", false, "has no tag and resolves to 'latest'"},
		{"uppercase latest rejected", "quay.io/example/app", "LATEST", "", "", false, "uses the 'latest' tag"},
		{"pinned tag allowed", "quay.io/example/app", "1.2.3", "", "", false, ""},
		{"digest-pinned without tag allowed", "quay.io/example/app", "", "sha256:" + strings.Repeat("a", 64), "", false, ""},
		{"digest-pinned latest tag allowed", "quay.io/example/app", "latest", "sha256:" + strings.Repeat("a", 64), "", false, ""},
		{"allow latest override permits explicit latest", "quay.io/example/app", "latest", "", "", true, ""},
		{"allow latest override permits implicit latest", "quay.io/example/app", "", "", "", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateContainerTagPolicy(tc.imageRef, tc.tag, tc.digest, tc.suggested, tc.allow)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), "--allow-latest-tag") {
				t.Fatalf("error must mention --allow-latest-tag: %v", err)
			}
		})
	}
}
