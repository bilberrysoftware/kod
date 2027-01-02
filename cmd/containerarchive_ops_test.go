/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"
)

func TestAppendContainerArchiveCopyCommandByFormat(t *testing.T) {
	var out bytes.Buffer
	plan := &internal.CommandPlan{}
	container := types.ContainerImage{
		Registry:    "docker.io",
		Repository:  "example/app",
		Tag:         "1.0.0",
		ImageFormat: types.ContainerImageFormatOCIArchive,
	}
	if err := appendContainerArchiveCopyCommand(plan, container, "/tmp/app.tar", "registry.example/kod/containers/docker.io/example/app:1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteLines(&out); err != nil {
		t.Fatal(err)
	}
	want := "oras cp --from-oci-layout /tmp/app.tar:" + internal.OCIArchiveLayoutTag + " registry.example/kod/containers/docker.io/example/app:1.0.0"
	if strings.TrimSpace(out.String()) != want {
		t.Fatalf("emitted OCI command = %q, want %q", strings.TrimSpace(out.String()), want)
	}

	out.Reset()
	plan = &internal.CommandPlan{}
	container.ImageFormat = types.ContainerImageFormatDockerArchive
	if err := appendContainerArchiveCopyCommand(plan, container, "/tmp/app.tar", "registry.example/kod/containers/docker.io/example/app:1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteLines(&out); err != nil {
		t.Fatal(err)
	}
	wantDocker := "skopeo copy docker-archive:/tmp/app.tar docker://registry.example/kod/containers/docker.io/example/app:1.0.0 --retry-times 5"
	if strings.TrimSpace(out.String()) != wantDocker {
		t.Fatalf("emitted Docker command = %q, want %q", strings.TrimSpace(out.String()), wantDocker)
	}
}

func TestPushContainerArchiveToRegistryUsesORASForOCIArchive(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "oras.log")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$ORAS_LOG"
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "oras"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("ORAS_LOG", logPath)
	if _, err := pushContainerArchiveToRegistry("/tmp/app.tar", "registry.example/kod/containers/docker.io/example/app:1.0.0", types.ContainerImageFormatOCIArchive); err != nil {
		t.Fatalf("pushContainerArchiveToRegistry failed: %v", err)
	}
	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cp", "--from-oci-layout", "/tmp/app.tar:" + internal.OCIArchiveLayoutTag, "registry.example/kod/containers/docker.io/example/app:1.0.0"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("unexpected ORAS arguments %q, missing %q", args, want)
		}
	}
}
