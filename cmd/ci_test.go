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
	"time"

	"kod/internal"
)

func writeFakeCICommand(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRootCIFlagAndPreRun(t *testing.T) {
	t.Cleanup(func() {
		internal.SetCIMode(false)
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(os.Stdout)
		rootCmd.SetErr(os.Stderr)
	})
	if rootCmd.PersistentFlags().Lookup("ci") == nil {
		t.Fatal("expected global --ci persistent flag on root command")
	}
	if !strings.Contains(rootCmd.PersistentFlags().Lookup("ci").Usage, "non-interactively") {
		t.Fatalf("unexpected --ci help: %q", rootCmd.PersistentFlags().Lookup("ci").Usage)
	}
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"--ci", "version"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("--ci version failed: %v", err)
	}
	if !internal.CIMode() {
		t.Fatal("root PersistentPreRun did not enable CI mode")
	}
	ciModeFlag = false
	if flag := rootCmd.PersistentFlags().Lookup("ci"); flag != nil {
		flag.Changed = false
	}
	rootCmd.SetArgs([]string{"version"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("version without --ci failed: %v", err)
	}
	if internal.CIMode() {
		t.Fatal("CI mode remained enabled without --ci")
	}
}

func TestCheckSkopeoLoginCIFailsFastWithBlockingFake(t *testing.T) {
	t.Cleanup(func() { internal.SetCIMode(false) })
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "skopeo.args")
	writeFakeCICommand(t, dir, "skopeo", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \""+argsLog+"\"\nif read line; then echo prompt-succeeded >&2; exit 9; fi\necho prompt-eof >&2\nexit 7\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	internal.SetCIMode(true)
	start := time.Now()
	_, err := checkSkopeoLogin("https://registry.example.test/")
	if err == nil {
		t.Fatal("expected CI login preflight failure")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("CI login preflight did not fail fast")
	}
	if !strings.Contains(err.Error(), "--ci:") || !strings.Contains(err.Error(), "skopeo login") {
		t.Fatalf("missing actionable CI hint: %v", err)
	}
	argsData, readErr := os.ReadFile(argsLog)
	if readErr != nil {
		t.Fatal(readErr)
	}
	for _, forbidden := range []string{"--creds", "--password", "--username"} {
		if strings.Contains(string(argsData), forbidden) {
			t.Fatalf("CI skopeo invocation must not pass credentials on the command line: %s", argsData)
		}
	}
}

func TestRunHelmfileSyncCIFailsFastWithBlockingFake(t *testing.T) {
	t.Cleanup(func() { internal.SetCIMode(false) })
	dir := t.TempDir()
	writeFakeCICommand(t, dir, "helmfile", "#!/bin/sh\nif read line; then echo prompt-succeeded >&2; exit 9; fi\necho prompt-eof >&2\nexit 8\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	internal.SetCIMode(true)
	start := time.Now()
	err := runHelmfileSync(filepath.Join(dir, "deploy-helmfile.yaml"), nil)
	if err == nil {
		t.Fatal("expected CI helmfile sync failure")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("CI helmfile sync did not fail fast")
	}
	if !strings.Contains(err.Error(), "--ci:") || !strings.Contains(err.Error(), "preconfigure") {
		t.Fatalf("missing actionable CI hint: %v", err)
	}
}
