/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installFakeHelmfile(t *testing.T, output string, exitCode int) {
	t.Helper()
	binDir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' %q\nexit %d\n", output, exitCode)
	path := filepath.Join(binDir, "helmfile")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
}

func TestCheckHelmfileVersionMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := CheckHelmfileVersion()
	if err == nil {
		t.Fatal("expected missing helmfile to fail")
	}
	for _, want := range []string{"helmfile CLI", "minimum 1.10.0", "not found on PATH", "helmfile/helmfile/releases"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
}

func TestCheckHelmfileVersionSupported(t *testing.T) {
	for _, output := range []string{
		"helmfile version v1.10.0",
		"helmfile version 1.10.1",
		"helmfile version 2.3.4",
		"  helmfile version v1.12.3+meta",
	} {
		t.Run(output, func(t *testing.T) {
			installFakeHelmfile(t, output, 0)
			if err := CheckHelmfileVersion(); err != nil {
				t.Fatalf("expected supported version %q to pass: %v", output, err)
			}
		})
	}
}

func TestCheckHelmfileVersionUnsupported(t *testing.T) {
	cases := []struct {
		output string
		want   string
	}{
		{"helmfile version 1.0.0", "too old"},
		{"helmfile version 1.9.9", "too old"},
		{"helmfile version 0.171.0", "too old"},
		{"helmfile version v0.9.9", "too old"},
		{"helmfile version 1.0.0-rc.9", "pre-release"},
		{"helmfile version 1.10.0-rc.1", "pre-release"},
	}
	for _, tc := range cases {
		t.Run(tc.output, func(t *testing.T) {
			installFakeHelmfile(t, tc.output, 0)
			err := CheckHelmfileVersion()
			if err == nil {
				t.Fatalf("expected unsupported version %q to fail", tc.output)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), HelmfileMinimumVersion) {
				t.Fatalf("unexpected unsupported version error: %v", err)
			}
		})
	}
}

func TestCheckHelmfileVersionCommandFailure(t *testing.T) {
	installFakeHelmfile(t, "helmfile: failed to start", 1)
	err := CheckHelmfileVersion()
	if err == nil || !strings.Contains(err.Error(), "failed to run helmfile --version") {
		t.Fatalf("expected command failure error, got %v", err)
	}
}

func TestCheckHelmfileVersionMalformed(t *testing.T) {
	installFakeHelmfile(t, "not a helmfile version", 0)
	err := CheckHelmfileVersion()
	if err == nil || !strings.Contains(err.Error(), "could not parse helmfile version output") {
		t.Fatalf("expected malformed output error, got %v", err)
	}
}

func TestParseHelmfileVersion(t *testing.T) {
	major, minor, patch, text, suffix, err := parseHelmfileVersion("helmfile version 1.10.0\n")
	if err != nil || major != 1 || minor != 10 || patch != 0 || text != "1.10.0" || suffix != "" {
		t.Fatalf("unexpected parse result: %d.%d.%d %q %q %v", major, minor, patch, text, suffix, err)
	}
	if _, _, _, _, _, err := parseHelmfileVersion("no version here"); err == nil {
		t.Fatal("expected parse failure")
	}
}
