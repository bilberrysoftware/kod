/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

func TestInspectSkopeoDigest(t *testing.T) {
	binDir := t.TempDir()
	digest := "sha256:" + strings.Repeat("c", 64)
	installFakeCommand(t, binDir, "skopeo", "#!/bin/sh\nprintf '%s\\n' '"+`{"Digest":"`+digest+`"}`+"'\n")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	got, err := inspectSkopeoDigest("docker://registry.example/kod/containers/docker.io/example/app:1.0.0")
	if err != nil {
		t.Fatalf("inspectSkopeoDigest failed: %v", err)
	}
	if got != digest {
		t.Fatalf("digest = %q, want %q", got, digest)
	}
}

func TestInspectSkopeoDigestRejectsMalformedOutput(t *testing.T) {
	binDir := t.TempDir()
	installFakeCommand(t, binDir, "skopeo", "#!/bin/sh\nprintf '%s\\n' 'not: [valid'\n")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	if _, err := inspectSkopeoDigest("docker://registry.example/kod/containers/docker.io/example/app:1.0.0"); err == nil {
		t.Fatal("expected malformed inspect output to fail")
	}
}

func TestCheckExistingImageDigestConflict(t *testing.T) {
	binDir := t.TempDir()
	sourceDigest := "sha256:" + strings.Repeat("a", 64)
	otherDigest := "sha256:" + strings.Repeat("b", 64)
	logPath := filepath.Join(t.TempDir(), "skopeo.log")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "inspect" ]; then
  if [ "$2" = "--config" ]; then
    case "$3" in
      docker-archive:*) printf '%s' "$SOURCE_CONFIG" ;;
      *) printf '%s' "$DEST_CONFIG" ;;
    esac
    exit 0
  fi
  if [ "$INSPECT_EXIT" = "1" ]; then
    exit 1
  fi
  printf '{"Digest":"%s"}\n' "$INSPECT_DIGEST"
fi
exit 0
`
	installFakeCommand(t, binDir, "skopeo", script)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", logPath)

	const destInspect = "docker://registry.example/kod/containers/docker.io/example/app:1.0.0"
	const srcInspect = "docker-archive:/tmp/example.tar"

	t.Run("different digest and config rejected before copy", func(t *testing.T) {
		t.Setenv("INSPECT_DIGEST", otherDigest)
		t.Setenv("INSPECT_EXIT", "0")
		t.Setenv("SOURCE_CONFIG", `{"architecture":"amd64","rootfs":{"diff_ids":["sha256:1111"]}}`)
		t.Setenv("DEST_CONFIG", `{"architecture":"amd64","rootfs":{"diff_ids":["sha256:2222"]}}`)
		err := checkExistingImageDigestConflict(destInspect, srcInspect, "registry.example/kod/containers/docker.io/example/app:1.0.0", "docker.io/example/app:1.0.0", sourceDigest)
		if err == nil || !strings.Contains(err.Error(), sourceDigest) || !strings.Contains(err.Error(), otherDigest) || !strings.Contains(err.Error(), "refusing to overwrite") {
			t.Fatalf("expected digest conflict error, got %v", err)
		}
		assertNoSkopeoCopy(t, logPath)
	})

	t.Run("different digest with identical config allowed", func(t *testing.T) {
		t.Setenv("INSPECT_DIGEST", otherDigest)
		t.Setenv("INSPECT_EXIT", "0")
		t.Setenv("SOURCE_CONFIG", `{"architecture":"amd64","rootfs":{"diff_ids":["sha256:1111"]}}`)
		t.Setenv("DEST_CONFIG", `{"architecture":"amd64","rootfs":{"diff_ids":["sha256:1111"]}}`)
		if err := checkExistingImageDigestConflict(destInspect, srcInspect, "registry.example/kod/containers/docker.io/example/app:1.0.0", "docker.io/example/app:1.0.0", sourceDigest); err != nil {
			t.Fatalf("identical image config should be allowed: %v", err)
		}
		assertNoSkopeoCopy(t, logPath)
	})

	t.Run("identical digest allowed", func(t *testing.T) {
		t.Setenv("INSPECT_DIGEST", sourceDigest)
		t.Setenv("INSPECT_EXIT", "0")
		if err := checkExistingImageDigestConflict(destInspect, srcInspect, "registry.example/kod/containers/docker.io/example/app:1.0.0", "docker.io/example/app:1.0.0", sourceDigest); err != nil {
			t.Fatalf("identical digest should be allowed: %v", err)
		}
		assertNoSkopeoCopy(t, logPath)
	})

	t.Run("absent destination allowed", func(t *testing.T) {
		t.Setenv("INSPECT_DIGEST", "")
		t.Setenv("INSPECT_EXIT", "1")
		if err := checkExistingImageDigestConflict(destInspect, srcInspect, "registry.example/kod/containers/docker.io/example/app:1.0.0", "docker.io/example/app:1.0.0", sourceDigest); err != nil {
			t.Fatalf("absent destination should be allowed: %v", err)
		}
	})

	t.Run("missing source digest skips inspect", func(t *testing.T) {
		logPath = filepath.Join(t.TempDir(), "empty.log")
		t.Setenv("SKOPEO_LOG", logPath)
		if err := checkExistingImageDigestConflict(destInspect, srcInspect, "registry.example/kod/containers/docker.io/example/app:1.0.0", "docker.io/example/app:1.0.0", ""); err != nil {
			t.Fatalf("missing source digest should be skipped: %v", err)
		}
		if _, err := os.Stat(logPath); err == nil {
			t.Fatal("expected no skopeo inspect when source digest is missing")
		}
	})
}

func assertNoSkopeoCopy(t *testing.T, logPath string) {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	if strings.Contains(string(data), "copy") {
		t.Fatalf("skopeo copy must not be invoked before conflict detection: %s", data)
	}
}

func TestPopulateContainersDigestConflictBeforeCopy(t *testing.T) {
	sourceDigest := "sha256:" + strings.Repeat("a", 64)
	otherDigest := "sha256:" + strings.Repeat("b", 64)
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "inspect" ]; then
  if [ "$2" = "--config" ]; then
    case "$3" in
      docker-archive:*) printf '%s' "source-config" ;;
      *) printf '%s' "destination-config" ;;
    esac
    exit 0
  fi
  printf '{"Digest":"%s"}\n' "$INSPECT_DIGEST"
  exit 0
fi
if [ "$1" = "copy" ]; then
  printf '%s\n' "$@" >> "$COPY_LOG"
  exit 0
fi
exit 0
`
	cases := []struct {
		name     string
		digest   string
		wantErr  string
		wantCopy bool
	}{
		{"different digest stops before copy", otherDigest, "refusing to overwrite", false},
		{"identical digest proceeds to copy", sourceDigest, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			folder := t.TempDir()
			binDir := t.TempDir()
			installFakeCommand(t, binDir, "skopeo", script)
			skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
			copyLog := filepath.Join(t.TempDir(), "copy.log")
			t.Setenv("PATH", binDir+":/usr/bin:/bin")
			t.Setenv("SKOPEO_LOG", skopeoLog)
			t.Setenv("COPY_LOG", copyLog)
			t.Setenv("INSPECT_DIGEST", tc.digest)

			ctr := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0", Digest: sourceDigest}
			containerDir := filepath.Join(folder, "containers", "docker.io", "example", "app")
			if err := os.MkdirAll(containerDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(containerDir, "1.0.0.tar"), []byte("fake archive\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0", Containers: []types.ContainerImage{ctr}}
			hints := types.HintsFile{}
			_, _, err := populateContainersIntoRegistry(folder, pkg, &hints, "https://registry.example", "kod/containers", true)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), sourceDigest) || !strings.Contains(err.Error(), otherDigest) {
				t.Fatalf("error = %v, want conflict naming both digests", err)
			}
			copyBytes, _ := os.ReadFile(copyLog)
			hasCopy := strings.Contains(string(copyBytes), "copy")
			if hasCopy != tc.wantCopy {
				t.Fatalf("skopeo copy invoked = %v, want %v (copy log: %s)", hasCopy, tc.wantCopy, copyBytes)
			}
		})
	}
}

func TestPopulateContainersUpdatesDigestToDestination(t *testing.T) {
	sourceDigest := "sha256:" + strings.Repeat("a", 64)
	destDigest := "sha256:" + strings.Repeat("d", 64)
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "inspect" ]; then
  if [ -f "$SKOPEO_LOG" ] && grep -q '^copy' "$SKOPEO_LOG"; then
    printf '{"Digest":"%s"}\n' "$DEST_DIGEST"
    exit 0
  fi
  exit 1
fi
if [ "$1" = "copy" ]; then
  exit 0
fi
exit 0
`
	folder := t.TempDir()
	binDir := t.TempDir()
	installFakeCommand(t, binDir, "skopeo", script)
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", skopeoLog)
	t.Setenv("DEST_DIGEST", destDigest)

	ctr := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0", Digest: sourceDigest}
	containerDir := filepath.Join(folder, "containers", "docker.io", "example", "app")
	if err := os.MkdirAll(containerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(containerDir, "1.0.0.tar"), []byte("fake archive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0", Containers: []types.ContainerImage{ctr}}
	hints := types.HintsFile{Images: []types.ContainerImageHint{{
		ParentPath:     "image",
		RegistryPath:   "registry",
		RepositoryPath: "repository",
		TagPath:        "tag",
		DigestPath:     "digest",
		PackagedImage:  types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0", Digest: sourceDigest},
	}}}
	if _, _, err := populateContainersIntoRegistry(folder, pkg, &hints, "https://registry.example", "kod/containers", true); err != nil {
		t.Fatalf("populate failed: %v", err)
	}
	if len(hints.Images) != 1 || hints.Images[0].PackagedImage.Digest != destDigest {
		t.Fatalf("hint digest = %#v, want destination digest %s", hints.Images, destDigest)
	}
}
