/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal/archiveutil"
)

func TestUnarchiveTarXzFastUsesPortableTarFlags(t *testing.T) {
	realTar, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("tar not available")
	}
	root := t.TempDir()
	stageParent := filepath.Join(root, "stage")
	rootName := "kod-demo-1.0.0"
	if err := os.MkdirAll(filepath.Join(stageParent, rootName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stageParent, rootName, "file.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "demo.kodpkg")
	if err := archiveutil.Create(context.Background(), archivePath, stageParent, rootName, "tar.xz"); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "tar.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TAR_LOG\"\nexec " + realTar + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "tar"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TAR_LOG", logPath)
	sibling := filepath.Join(root, "sibling.key")
	if err := os.WriteFile(sibling, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "out")
	if err := UnarchiveTarXzFast(archivePath, dest); err != nil {
		t.Fatalf("UnarchiveTarXzFast failed: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, rootName, "file.txt")); err != nil || string(data) != "ok\n" {
		t.Fatalf("extracted file = %q, %v", data, err)
	}
	if info, err := os.Stat(sibling); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sibling file mode changed: %v %v", info.Mode().Perm(), err)
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"--checkpoint", "--transform", "--no-same-owner", "--no-same-permissions", "--wildcards", "--strip"} {
		if strings.Contains(string(logData), forbidden) {
			t.Fatalf("non-portable tar flag %q used: %s", forbidden, logData)
		}
	}
}
