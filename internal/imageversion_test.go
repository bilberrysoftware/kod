package internal

import (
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
