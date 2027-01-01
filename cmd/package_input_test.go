/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveKodpkgInputPassthrough(t *testing.T) {
	resolved, cleanup, err := resolveKodpkgInput("/tmp/example.kodpkg")
	if err != nil || resolved != "/tmp/example.kodpkg" {
		t.Fatalf("unexpected passthrough result: %q %v", resolved, err)
	}
	cleanup()
}

func TestResolveKodpkgInputRejectsBadKodoci(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.kodoci")
	if err := os.WriteFile(bad, []byte("not a tar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveKodpkgInput(bad); err == nil {
		t.Fatal("expected invalid .kodoci rejection")
	}
}
