/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigureCommandCIAndDefault(t *testing.T) {
	t.Cleanup(func() { SetCIMode(false) })
	SetCIMode(false)
	defaultCmd := exec.Command("true")
	defaultCmd.Stdin = os.Stdin
	ConfigureCommand(defaultCmd)
	if defaultCmd.Stdin != os.Stdin {
		t.Fatal("default mode must preserve the existing stdin assignment")
	}
	if defaultCmd.Env != nil {
		t.Fatalf("default mode must not add environment entries: %#v", defaultCmd.Env)
	}
	SetCIMode(true)
	ciCmd := exec.Command("true")
	ciCmd.Stdin = os.Stdin
	ConfigureCommand(ciCmd)
	if ciCmd.Stdin != nil {
		t.Fatal("CI mode must set subprocess stdin to nil")
	}
}

func TestConfigureHookCommandCI(t *testing.T) {
	t.Cleanup(func() { SetCIMode(false) })
	SetCIMode(true)
	cmd := exec.Command("true")
	cmd.Stdin = os.Stdin
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	ConfigureHookCommand(cmd)
	if cmd.Stdin != nil {
		t.Fatal("CI hook must set stdin to nil")
	}
	found := false
	for _, entry := range cmd.Env {
		if entry == "KOD_CI=1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("CI hook env missing KOD_CI=1: %#v", cmd.Env)
	}
}

func TestWrapCIErrorOnlyInCIMode(t *testing.T) {
	t.Cleanup(func() { SetCIMode(false) })
	base := errors.New("missing credentials")
	SetCIMode(false)
	if got := WrapCIError(base, "preconfigure credentials"); got != base {
		t.Fatalf("default WrapCIError changed error: %v", got)
	}
	SetCIMode(true)
	got := WrapCIError(base, "preconfigure credentials")
	if got == nil || !strings.Contains(got.Error(), "missing credentials") || !strings.Contains(got.Error(), "--ci:") {
		t.Fatalf("CI WrapCIError missing hint: %v", got)
	}
}

func TestDeployToolsHookReceivesCIEnvironment(t *testing.T) {
	t.Cleanup(func() { SetCIMode(false) })
	marker := filepath.Join(t.TempDir(), "marker")
	script := "#!/bin/sh\nset -eu\nif [ \"${KOD_CI:-}\" = \"1\" ]; then printf ci > '" + marker + "'; else printf default > '" + marker + "'; fi\nif read line; then exit 5; fi\n"
	archivePath := filepath.Join(t.TempDir(), "hooks.tgz")
	entries := []testTarEntry{{name: "install.sh", content: script, mode: 0o755}}
	if err := os.WriteFile(archivePath, makeTestTarGz(t, entries), 0o644); err != nil {
		t.Fatal(err)
	}
	SetCIMode(true)
	if err := DeployTools(context.Background(), archivePath, t.TempDir(), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("CI DeployTools failed: %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "ci" {
		t.Fatalf("hook did not receive CI env: %q %v", data, err)
	}
	SetCIMode(false)
	if err := DeployTools(context.Background(), archivePath, t.TempDir(), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("default DeployTools failed: %v", err)
	}
	data, err = os.ReadFile(marker)
	if err != nil || string(data) != "default" {
		t.Fatalf("default hook environment changed: %q %v", data, err)
	}
}
