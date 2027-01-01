/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"strings"
	"testing"
)

func TestPackageZotFlags(t *testing.T) {
	for _, name := range []string{"local", "zot", "zli", "format", "output"} {
		if packageZotCmd.Flags().Lookup(name) == nil {
			t.Fatalf("expected --%s flag on package-zot", name)
		}
	}
	if got := packageZotCmd.Flags().Lookup("format").DefValue; got != "tar.xz" {
		t.Fatalf("--format default = %q, want tar.xz", got)
	}
	if packageZotCmd.Flags().Lookup("version") != nil {
		t.Fatal("package-zot must not expose a --version override in S03")
	}
	usage := packageZotCmd.Long + packageZotCmd.UsageString()
	for _, expected := range []string{"v2.1.24", "linux-amd64", "--local", "--zot", "--zli"} {
		if !strings.Contains(usage, expected) {
			t.Fatalf("package-zot help should mention %q", expected)
		}
	}
}

func TestUnpackAndDeployZotFlags(t *testing.T) {
	if unpackZotCmd.Flags().Lookup("package") == nil || unpackZotCmd.Flags().ShorthandLookup("p") == nil {
		t.Fatal("expected -p/--package on unpack-zot")
	}
	if unpackZotCmd.Flags().Lookup("output") == nil || unpackZotCmd.Flags().ShorthandLookup("o") == nil {
		t.Fatal("expected -o/--output on unpack-zot")
	}
	for _, name := range []string{"package", "prefix", "listen", "port", "config-dir", "data-dir", "tls-dir", "san", "cert", "key", "htpasswd", "validity-days", "regenerate-cert", "upgrade"} {
		if deployZotCmd.Flags().Lookup(name) == nil {
			t.Fatalf("expected --%s flag on deploy-zot", name)
		}
	}
	for _, name := range []string{"uninstall", "purge"} {
		if deployZotCmd.Flags().Lookup(name) != nil {
			t.Fatalf("deploy-zot should not expose --%s; uninstall/purge are install.sh operations", name)
		}
	}
	if got := deployZotCmd.Flags().Lookup("listen").DefValue; got != "127.0.0.1" {
		t.Fatalf("--listen default = %q, want 127.0.0.1", got)
	}
	if got := deployZotCmd.Flags().Lookup("port").DefValue; got != "5000" {
		t.Fatalf("--port default = %q, want 5000", got)
	}
	if got := deployZotCmd.Flags().Lookup("validity-days").DefValue; got != "825" {
		t.Fatalf("--validity-days default = %q, want 825", got)
	}
}
