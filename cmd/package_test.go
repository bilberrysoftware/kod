/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"reflect"
	"testing"
)

func TestHideRegistriesFlagRegistration(t *testing.T) {
	flag := packageCmd.Flags().Lookup("hide-registries")
	if flag == nil {
		t.Fatal("expected --hide-registries flag to be registered on the package command")
	}
	if flag.Shorthand != "H" {
		t.Fatalf("expected --hide-registries shorthand %q, got %q", "H", flag.Shorthand)
	}
	if got := packageCmd.Flags().ShorthandLookup("H"); got == nil || got.Name != "hide-registries" {
		t.Fatal("expected -H shorthand to resolve to the hide-registries flag")
	}
}

func TestCompileHideRegistryRegexps(t *testing.T) {
	regexps, errs := compileHideRegistryRegexps([]string{"myinternalregistry.local"})
	if len(errs) != 0 {
		t.Fatalf("expected no errors for a valid registry pattern, got %v", errs)
	}
	if len(regexps) != 1 || !regexps[0].MatchString("myinternalregistry.local") {
		t.Fatal("expected compiled regexp to match the registry")
	}

	_, errs = compileHideRegistryRegexps([]string{"["})
	if len(errs) != 1 {
		t.Fatalf("expected one error for an invalid regexp, got %v", errs)
	}

	_, errs = compileHideRegistryRegexps([]string{"https://myinternalregistry.local"})
	if len(errs) != 1 {
		t.Fatalf("expected one error for a URL scheme prefix, got %v", errs)
	}
}

func TestOCIFlagRegistered(t *testing.T) {
	flag := packageCmd.Flags().Lookup("oci")
	if flag == nil {
		t.Fatal("expected --oci flag to be registered on the package command")
	}
	if flag.DefValue != "true" {
		t.Fatalf("expected --oci default true, got %q", flag.DefValue)
	}
}

func TestImageFormatFlagRegistered(t *testing.T) {
	flag := packageCmd.Flags().Lookup("image-format")
	if flag == nil {
		t.Fatal("expected --image-format flag to be registered on the package command")
	}
	if flag.DefValue != "docker-archive" {
		t.Fatalf("expected --image-format default docker-archive, got %q", flag.DefValue)
	}
	original := packageImageFormat
	defer func() { packageImageFormat = original }()
	originalChanged := flag.Changed
	defer func() { flag.Changed = originalChanged }()
	packageImageFormat = "docker-archive"
	flag.Changed = false
	if err := packageCmd.Flags().Parse([]string{"--image-format", "oci-archive"}); err != nil {
		t.Fatalf("--image-format oci-archive failed to parse: %v", err)
	}
	if packageImageFormat != "oci-archive" {
		t.Fatalf("packageImageFormat = %q, want oci-archive", packageImageFormat)
	}
}

func TestHideRegistriesRepeatableFlagParsing(t *testing.T) {
	flag := packageCmd.Flags().Lookup("hide-registries")
	if flag == nil {
		t.Fatal("expected --hide-registries flag")
	}
	originalValues := append([]string(nil), hideRegistries...)
	originalChanged := flag.Changed
	defer func() {
		hideRegistries = originalValues
		flag.Changed = originalChanged
	}()
	hideRegistries = nil
	flag.Changed = false
	if err := packageCmd.Flags().Parse([]string{"-H", `internal\.local`, "--hide-registries", ".*"}); err != nil {
		t.Fatalf("repeated hide-registries flags failed to parse: %v", err)
	}
	want := []string{`internal\.local`, ".*"}
	if !reflect.DeepEqual(hideRegistries, want) {
		t.Fatalf("repeated hide-registries values = %#v, want %#v", hideRegistries, want)
	}
	regexps, errs := compileHideRegistryRegexps(hideRegistries)
	if len(errs) != 0 || len(regexps) != 2 {
		t.Fatalf("expected both patterns to compile, got regexps=%d errs=%v", len(regexps), errs)
	}
}
