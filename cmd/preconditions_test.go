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

func TestCheckSkopeoLogin(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "skopeo.log")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$LOGIN_EXIT" = "1" ]; then
  printf '%s\n' "$LOGIN_ERROR" >&2
  exit 1
fi
printf '%s\n' "$LOGIN_USER"
exit 0
`
	installFakeCommand(t, binDir, "skopeo", script)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", logPath)

	t.Run("logged in", func(t *testing.T) {
		t.Setenv("LOGIN_EXIT", "0")
		t.Setenv("LOGIN_USER", "fake-user")
		user, err := checkSkopeoLogin("https://registry.example/")
		if err != nil {
			t.Fatalf("unexpected login error: %v", err)
		}
		if user != "fake-user" {
			t.Fatalf("user = %q, want fake-user", user)
		}
		data, _ := os.ReadFile(logPath)
		if !strings.Contains(string(data), "login") || !strings.Contains(string(data), "--get-login") || !strings.Contains(string(data), "https://registry.example") {
			t.Fatalf("unexpected skopeo login command: %s", data)
		}
		if strings.Contains(string(data), "copy") {
			t.Fatalf("login check must not copy images: %s", data)
		}
	})

	t.Run("not logged in", func(t *testing.T) {
		logPath = filepath.Join(t.TempDir(), "skopeo-fail.log")
		t.Setenv("SKOPEO_LOG", logPath)
		t.Setenv("LOGIN_EXIT", "1")
		t.Setenv("LOGIN_ERROR", "not logged into registry.example")
		_, err := checkSkopeoLogin("https://registry.example")
		if err == nil {
			t.Fatal("expected not-logged-in error")
		}
		for _, want := range []string{"not logged in", "registry.example", "skopeo login"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q missing %q", err, want)
			}
		}
		data, _ := os.ReadFile(logPath)
		if strings.Contains(string(data), "copy") {
			t.Fatalf("login failure must not copy images: %s", data)
		}
	})
}

func TestValidateRequiredContainerArchives(t *testing.T) {
	folder := t.TempDir()
	ctr := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"}
	archiveDir := filepath.Join(folder, "containers", "docker.io", "example", "app")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateRequiredContainerArchives(folder, []types.ContainerImage{ctr}); err == nil {
		t.Fatal("expected missing container archive rejection")
	} else if !strings.Contains(err.Error(), "docker.io/example/app:1.0.0") || !strings.Contains(err.Error(), "missing from the package") {
		t.Fatalf("unexpected missing archive error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(archiveDir, "1.0.0.tar"), []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateRequiredContainerArchives(folder, []types.ContainerImage{ctr}); err != nil {
		t.Fatalf("present archive should pass: %v", err)
	}
	if err := os.Remove(filepath.Join(archiveDir, "1.0.0.tar")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(archiveDir, "1.0.0.tar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateRequiredContainerArchives(folder, []types.ContainerImage{ctr}); err == nil {
		t.Fatal("directory at archive path should be rejected")
	}
}

func TestMissingRegistryFailsInputValidation(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo-linux-amd64.kodpkg")
	if err := validatePopulateInputs(populateInputs{PackagePath: pkg}); err == nil || !strings.Contains(err.Error(), "registry is required") {
		t.Fatalf("expected populate missing registry error, got %v", err)
	}
	if err := validateDeployInputs(deployInputs{PackagePath: pkg, DeploymentName: "demo", Namespace: "default"}); err == nil || !strings.Contains(err.Error(), "registry is required") {
		t.Fatalf("expected deploy missing registry error, got %v", err)
	}
}
