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

func TestArchitecturePlatformFlagsRegistered(t *testing.T) {
	for _, flag := range []string{"arch", "os", "wrong-arch-warn-only"} {
		if packageCmd.Flags().Lookup(flag) == nil {
			t.Fatalf("package command missing --%s flag", flag)
		}
	}
	for _, flag := range []string{"arch", "os"} {
		if deployCmd.Flags().Lookup(flag) == nil {
			t.Fatalf("deploy command missing --%s flag", flag)
		}
	}
	if packageCmd.Flags().Lookup("wrong-arch-warn-only").DefValue != "false" {
		t.Fatal("expected --wrong-arch-warn-only default false")
	}
	if !strings.Contains(packageCmd.UsageString(), "--arch") || !strings.Contains(packageCmd.UsageString(), "--os") || !strings.Contains(packageCmd.UsageString(), "--wrong-arch-warn-only") {
		t.Fatal("package help must document architecture/platform flags")
	}
	if !strings.Contains(deployCmd.UsageString(), "--arch") || !strings.Contains(deployCmd.UsageString(), "--os") {
		t.Fatal("deploy help must document target platform flags")
	}
}

func TestValidatePackagePlatformInputs(t *testing.T) {
	dir := t.TempDir()
	base := func() packageInputs {
		return packageInputs{ChartPath: dir, TargetOS: runtime.GOOS, TargetArch: runtime.GOARCH}
	}
	cases := []struct {
		name    string
		mutate  func(*packageInputs)
		wantErr string
	}{
		{"default native platform valid", func(in *packageInputs) {}, ""},
		{"explicit linux arm64 valid", func(in *packageInputs) {
			in.TargetOS = "linux"
			in.TargetArch = "arm64"
			in.TargetOSSet = true
			in.TargetArchSet = true
		}, ""},
		{"arch alias valid", func(in *packageInputs) {
			in.TargetArch = "x86_64"
			in.TargetArchSet = true
		}, ""},
		{"arch all rejected", func(in *packageInputs) {
			in.TargetArch = "all"
			in.TargetArchSet = true
		}, "unsupported architecture"},
		{"arch multi rejected", func(in *packageInputs) {
			in.TargetArch = "multi"
			in.TargetArchSet = true
		}, "--arch=multi is not supported"},
		{"empty arch flag rejected", func(in *packageInputs) {
			in.TargetArch = ""
			in.TargetArchSet = true
		}, "--arch must not be empty"},
		{"invalid OS rejected", func(in *packageInputs) {
			in.TargetOS = "pdp11"
			in.TargetOSSet = true
		}, "unsupported target OS"},
		{"empty OS flag rejected", func(in *packageInputs) {
			in.TargetOS = ""
			in.TargetOSSet = true
		}, "--os must not be empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			assertValidationError(t, validatePackageInputs(in), tc.wantErr)
		})
	}
}

func TestValidateDeployPlatformInputs(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo-linux-amd64.kodpkg")
	base := func() deployInputs {
		return deployInputs{
			PackagePath:    pkg,
			DeploymentName: "demo-release",
			Namespace:      "default",
			RegistryURL:    "https://registry.example:5000",
			ProjectFolder:  "kod/containers",
			TargetOS:       "linux",
			TargetArch:     "amd64",
		}
	}
	cases := []struct {
		name    string
		mutate  func(*deployInputs)
		wantErr string
	}{
		{"matching explicit target valid", func(in *deployInputs) {}, ""},
		{"other target arch valid at flag validation", func(in *deployInputs) { in.TargetArch = "arm64" }, ""},
		{"invalid target arch", func(in *deployInputs) { in.TargetArch = "all"; in.TargetArchSet = true }, "unsupported architecture"},
		{"invalid target OS", func(in *deployInputs) { in.TargetOS = "pdp11"; in.TargetOSSet = true }, "unsupported target OS"},
		{"empty target arch", func(in *deployInputs) { in.TargetArch = ""; in.TargetArchSet = true }, "--arch must not be empty"},
		{"empty target OS", func(in *deployInputs) { in.TargetOS = ""; in.TargetOSSet = true }, "--os must not be empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			assertValidationError(t, validateDeployInputs(in), tc.wantErr)
		})
	}
}
