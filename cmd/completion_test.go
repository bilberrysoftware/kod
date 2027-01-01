/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTestRoot(args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	rootCmd.SetOut(os.Stdout)
	rootCmd.SetErr(os.Stderr)
	rootCmd.SetArgs(nil)
	return stdout.String(), stderr.String(), err
}

func TestCompletionValidShells(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			stdout, stderr, err := runTestRoot("completion", shell)
			if err != nil {
				t.Fatalf("completion %s failed: %v", shell, err)
			}
			if stderr != "" {
				t.Fatalf("completion %s wrote to stderr: %q", shell, stderr)
			}
			if !strings.Contains(stdout, "kod") || len(stdout) < 1000 {
				t.Fatalf("completion %s output does not look like a completion script (len %d)", shell, len(stdout))
			}
			if shell == "bash" {
				script := filepath.Join(t.TempDir(), "kod.bash")
				if err := os.WriteFile(script, []byte(stdout), 0o644); err != nil {
					t.Fatal(err)
				}
				if out, err := exec.Command("bash", "-n", script).CombinedOutput(); err != nil {
					t.Fatalf("bash -n failed: %v %s", err, out)
				}
				load := exec.Command("bash", "-c", "source \"$1\"; complete -p kod", "_", script)
				out, err := load.CombinedOutput()
				if err != nil {
					t.Fatalf("loading bash completion failed: %v %s", err, out)
				}
				if !strings.Contains(string(out), "complete") || !strings.Contains(string(out), "__start_kod") {
					t.Fatalf("unexpected complete registration: %s", out)
				}
			}
		})
	}
}

func TestCompletionNoDescriptions(t *testing.T) {
	stdout, stderr, err := runTestRoot("completion", "bash", "--no-descriptions")
	if err != nil || stderr != "" {
		t.Fatalf("completion bash --no-descriptions failed: %v stderr=%q", err, stderr)
	}
	if !strings.Contains(stdout, "__completeNoDesc") {
		t.Fatal("bash --no-descriptions script does not use __completeNoDesc")
	}
	script := filepath.Join(t.TempDir(), "kod.bash")
	if err := os.WriteFile(script, []byte(stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("bash", "-n", script).CombinedOutput(); err != nil {
		t.Fatalf("bash -n failed: %v %s", err, out)
	}
}

func TestCompletionInvalidShell(t *testing.T) {
	stdout, stderr, err := runTestRoot("completion", "nope")
	if err == nil || !strings.Contains(err.Error(), "unsupported shell") {
		t.Fatalf("expected unsupported shell error, got %v", err)
	}
	_ = stdout
	if !strings.Contains(stderr, "unsupported shell") {
		t.Fatalf("invalid shell did not report clear stderr error: %q", stderr)
	}
	if _, _, err := runTestRoot("completion", "bash", "extra"); err == nil {
		t.Fatal("expected extra shell argument to fail")
	}
}

func TestCompletionDynamicCommandTreeAndFlags(t *testing.T) {
	stdout, _, err := runTestRoot("__complete", "")
	if err != nil {
		t.Fatalf("__complete root failed: %v", err)
	}
	for _, expected := range []string{"completion", "package-tools", "deploy-zot", "unpack-zot"} {
		if !strings.Contains(stdout, expected) {
			t.Fatalf("root completion missing %q: %s", expected, stdout)
		}
	}
	stdout, _, err = runTestRoot("__complete", "package-tools", "--")
	if err != nil {
		t.Fatalf("__complete package-tools flags failed: %v", err)
	}
	for _, expected := range []string{"--local", "--format", "--extras", "--output"} {
		if !strings.Contains(stdout, expected) {
			t.Fatalf("package-tools completion missing %q: %s", expected, stdout)
		}
	}
}

func TestCompletionHelpAndNoArguments(t *testing.T) {
	stdout, _, err := runTestRoot("completion", "--help")
	if err != nil {
		t.Fatalf("completion --help failed: %v", err)
	}
	for _, expected := range []string{"bash", "zsh", "fish", "powershell", "--no-descriptions", "source <(kod completion bash)"} {
		if !strings.Contains(stdout, expected) {
			t.Fatalf("completion help missing %q", expected)
		}
	}
	stdout, _, err = runTestRoot("completion")
	if err != nil {
		t.Fatalf("completion with no arguments failed: %v", err)
	}
	if !strings.Contains(stdout, "Available Commands:") {
		t.Fatalf("completion with no arguments should show help: %s", stdout)
	}
}
