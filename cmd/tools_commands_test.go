/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"runtime"
	"strings"
	"testing"
)

func TestPackageToolsFlags(t *testing.T) {
	for _, name := range []string{"os", "arch", "local", "extras", "format", "output"} {
		if packageToolsCmd.Flags().Lookup(name) == nil {
			t.Fatalf("expected --%s flag on package-tools", name)
		}
	}
	if got := packageToolsCmd.Flags().Lookup("os").DefValue; got != runtime.GOOS {
		t.Fatalf("--os default = %q, want %s", got, runtime.GOOS)
	}
	if got := packageToolsCmd.Flags().Lookup("arch").DefValue; got != runtime.GOARCH {
		t.Fatalf("--arch default = %q, want %s", got, runtime.GOARCH)
	}
	if got := packageToolsCmd.Flags().Lookup("format").DefValue; got != "tar.xz" {
		t.Fatalf("--format default = %q, want tar.xz", got)
	}
	if packageToolsCmd.Flags().ShorthandLookup("o") == nil {
		t.Fatal("expected -o shorthand for --output")
	}
	usage := packageToolsCmd.Long + packageToolsCmd.UsageString()
	for _, expected := range []string{"linux-amd64", "linux-arm64", "darwin-arm64", "--local", "--extras"} {
		if !strings.Contains(usage, expected) {
			t.Fatalf("package-tools help should mention %q", expected)
		}
	}

	originalExtras := packageToolsExtras
	flag := packageToolsCmd.Flags().Lookup("extras")
	originalChanged := flag.Changed
	defer func() {
		packageToolsExtras = originalExtras
		flag.Changed = originalChanged
	}()
	packageToolsExtras = nil
	flag.Changed = false
	if err := packageToolsCmd.Flags().Parse([]string{"--extras", "jq", "--extras", "./tool"}); err != nil {
		t.Fatalf("--extras repeatable parse failed: %v", err)
	}
	if len(packageToolsExtras) != 2 || packageToolsExtras[0] != "jq" || packageToolsExtras[1] != "./tool" {
		t.Fatalf("unexpected extras parse result: %#v", packageToolsExtras)
	}
}

func TestUnpackAndDeployToolsFlags(t *testing.T) {
	if unpackToolsCmd.Flags().Lookup("package") == nil || unpackToolsCmd.Flags().ShorthandLookup("p") == nil {
		t.Fatal("expected -p/--package on unpack-tools")
	}
	if unpackToolsCmd.Flags().Lookup("output") == nil || unpackToolsCmd.Flags().ShorthandLookup("o") == nil {
		t.Fatal("expected -o/--output on unpack-tools")
	}
	if deployToolsCmd.Flags().Lookup("package") == nil || deployToolsCmd.Flags().ShorthandLookup("p") == nil {
		t.Fatal("expected -p/--package on deploy-tools")
	}
	if deployToolsCmd.Flags().Lookup("prefix") == nil {
		t.Fatal("expected --prefix on deploy-tools")
	}
	for _, command := range []string{packageToolsCmd.Use, unpackToolsCmd.Use, deployToolsCmd.Use} {
		if command == "" {
			t.Fatal("expected non-empty command use string")
		}
	}
}
