/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"strings"
	"testing"

	"kod/types"
)

func TestDetectContainerVersionWarnings(t *testing.T) {
	img := func(registry, repository, tag, digest string) types.ContainerImage {
		return types.ContainerImage{Registry: registry, Repository: repository, Tag: tag, Digest: digest}
	}
	digestA := "sha256:" + strings.Repeat("a", 64)
	digestB := "sha256:" + strings.Repeat("b", 64)

	cases := []struct {
		name       string
		containers []types.ContainerImage
		want       []ContainerVersionWarning
	}{
		{
			name: "repeated identical image does not warn",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.37.0", digestA),
			},
		},
		{
			name: "different tags for same repository warn",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.38.0", digestB),
			},
			want: []ContainerVersionWarning{{
				Repository: "docker.io/library/busybox",
				Versions:   []string{"1.37.0@" + digestA, "1.38.0@" + digestB},
			}},
		},
		{
			name: "same tag with different digests warns",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.37.0", digestB),
			},
			want: []ContainerVersionWarning{{
				Repository: "docker.io/library/busybox",
				Versions:   []string{"1.37.0@" + digestA, "1.37.0@" + digestB},
			}},
		},
		{
			name: "digest-only versions for same repository warn",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "", digestA),
				img("docker.io", "library/busybox", "", digestB),
			},
			want: []ContainerVersionWarning{{
				Repository: "docker.io/library/busybox",
				Versions:   []string{digestA, digestB},
			}},
		},
		{
			name: "different repositories do not warn",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/alpine", "3.20.0", digestB),
			},
		},
		{
			name: "different registries with same repository do not warn",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("quay.io", "library/busybox", "1.38.0", digestB),
			},
		},
		{
			name: "identical duplicate plus another version reports only distinct versions",
			containers: []types.ContainerImage{
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.38.0", digestB),
			},
			want: []ContainerVersionWarning{{
				Repository: "docker.io/library/busybox",
				Versions:   []string{"1.37.0@" + digestA, "1.38.0@" + digestB},
			}},
		},
		{
			name: "multiple repositories with multiple versions are sorted",
			containers: []types.ContainerImage{
				img("quay.io", "prometheus/busybox", "1.0.0", digestA),
				img("quay.io", "prometheus/busybox", "2.0.0", digestB),
				img("docker.io", "library/busybox", "1.37.0", digestA),
				img("docker.io", "library/busybox", "1.38.0", digestB),
			},
			want: []ContainerVersionWarning{
				{Repository: "docker.io/library/busybox", Versions: []string{"1.37.0@" + digestA, "1.38.0@" + digestB}},
				{Repository: "quay.io/prometheus/busybox", Versions: []string{"1.0.0@" + digestA, "2.0.0@" + digestB}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectContainerVersionWarnings(tc.containers)
			if len(got) != len(tc.want) {
				t.Fatalf("warnings = %#v, want %#v", got, tc.want)
			}
			for idx := range tc.want {
				if got[idx].Repository != tc.want[idx].Repository {
					t.Fatalf("warning %d repository = %q, want %q", idx, got[idx].Repository, tc.want[idx].Repository)
				}
				if len(got[idx].Versions) != len(tc.want[idx].Versions) {
					t.Fatalf("warning %d versions = %#v, want %#v", idx, got[idx].Versions, tc.want[idx].Versions)
				}
				for vIdx := range tc.want[idx].Versions {
					if got[idx].Versions[vIdx] != tc.want[idx].Versions[vIdx] {
						t.Fatalf("warning %d version %d = %q, want %q", idx, vIdx, got[idx].Versions[vIdx], tc.want[idx].Versions[vIdx])
					}
				}
			}
		})
	}
}

func TestContainerVersionWarningMessage(t *testing.T) {
	warning := ContainerVersionWarning{
		Repository: "docker.io/example/app",
		Versions:   []string{"1.0.0", "2.0.0"},
	}
	message := warning.Message()
	for _, want := range []string{"WARNING", "docker.io/example/app", "1.0.0", "2.0.0", "multiple versions"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message %q missing %q", message, want)
		}
	}
}
