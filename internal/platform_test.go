/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"runtime"
	"strings"
	"testing"
)

func TestResolveTargetPlatform(t *testing.T) {
	cases := []struct {
		name         string
		osValue      string
		archValue    string
		osProvided   bool
		archProvided bool
		wantOS       string
		wantArch     string
		wantErr      string
	}{
		{"defaults to local platform", "", "", false, false, runtime.GOOS, runtime.GOARCH, ""},
		{"explicit linux arm64", "linux", "arm64", true, true, "linux", "arm64", ""},
		{"explicit alias x86_64", "linux", "x86_64", true, true, "linux", "amd64", ""},
		{"explicit uppercase OS", "Linux", "ARM64", true, true, "linux", "arm64", ""},
		{"empty OS provided", "", "amd64", true, true, "", "", "--os must not be empty"},
		{"empty arch provided", "linux", "", true, true, "", "", "--arch must not be empty"},
		{"invalid OS", "pdp11", "amd64", true, true, "", "", "unsupported target OS"},
		{"OS all rejected", "all", "amd64", true, true, "", "", "--os=all is not supported"},
		{"arch all rejected", "linux", "all", true, true, "", "", "unsupported architecture"},
		{"arch multi rejected", "linux", "multi", true, true, "", "", "--arch=multi is not supported"},
		{"OS whitespace rejected", " linux ", "amd64", true, true, "", "", "must not start or end with whitespace"},
		{"arch whitespace rejected", "linux", " arm64 ", true, true, "", "", "must not start or end with whitespace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotOS, gotArch, err := ResolveTargetPlatform(tc.osValue, tc.archValue, tc.osProvided, tc.archProvided)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotOS != tc.wantOS || gotArch != tc.wantArch {
				t.Fatalf("got %s/%s, want %s/%s", gotOS, gotArch, tc.wantOS, tc.wantArch)
			}
		})
	}
}

func TestParsePlatformSuffix(t *testing.T) {
	cases := []struct {
		filename string
		wantOS   string
		wantArch string
		wantOK   bool
	}{
		{"kod-demo-1.0.0-linux-amd64.kodpkg", "linux", "amd64", true},
		{"kod-demo-1.0.0-linux-arm64.kodoci", "linux", "arm64", true},
		{"demo-windows-386.kodapp", "windows", "386", true},
		{"kod-demo-1.0.0-linux-x86_64.kodpkg", "linux", "amd64", true},
		{"kod-demo-1.0.0.kodpkg", "", "", false},
		{"kod-demo-1.0.0-nodigests.kodapp", "", "", false},
		{"demo.kodapp", "", "", false},
		{"demo-linux-pdp11.kodpkg", "", "", false},
		{"demo-pdp11-amd64.kodpkg", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.filename, func(t *testing.T) {
			osName, arch, ok := ParsePlatformSuffix(tc.filename)
			if ok != tc.wantOK || osName != tc.wantOS || arch != tc.wantArch {
				t.Fatalf("ParsePlatformSuffix(%q) = %q, %q, %v; want %q, %q, %v", tc.filename, osName, arch, ok, tc.wantOS, tc.wantArch, tc.wantOK)
			}
		})
	}
}

func TestArchiveFilenameForPlatform(t *testing.T) {
	cases := []struct {
		path     string
		osName   string
		arch     string
		expected string
	}{
		{"/tmp/demo.kodpkg", "linux", "amd64", "/tmp/demo-linux-amd64.kodpkg"},
		{"/tmp/kod-demo-1.0.0.kodapp", "linux", "arm64", "/tmp/kod-demo-1.0.0-linux-arm64.kodapp"},
		{"/tmp/kod-demo-1.0.0-linux-amd64.kodpkg", "linux", "amd64", "/tmp/kod-demo-1.0.0-linux-amd64.kodpkg"},
		{"/tmp/kod-demo-1.0.0-linux-amd64.kodoci", "linux", "arm64", "/tmp/kod-demo-1.0.0-linux-arm64.kodoci"},
		{"/tmp/kod-demo-1.0.0-windows-amd64.kodapp", "linux", "amd64", "/tmp/kod-demo-1.0.0-linux-amd64.kodapp"},
	}
	for _, tc := range cases {
		if got := ArchiveFilenameForPlatform(tc.path, tc.osName, tc.arch); got != tc.expected {
			t.Fatalf("ArchiveFilenameForPlatform(%q, %q, %q) = %q, want %q", tc.path, tc.osName, tc.arch, got, tc.expected)
		}
	}
	if got := PlatformOSFromFilenameOrDefault("demo-windows-amd64.kodpkg"); got != "windows" {
		t.Fatalf("PlatformOSFromFilenameOrDefault filename suffix = %q, want windows", got)
	}
	if got := PlatformOSFromFilenameOrDefault("demo.kodpkg"); got != runtime.GOOS {
		t.Fatalf("PlatformOSFromFilenameOrDefault default = %q, want %q", got, runtime.GOOS)
	}
}

func TestValidateTargetImageArchitecture(t *testing.T) {
	cases := []struct {
		name      string
		foundOS   string
		foundArch string
		wantErr   string
	}{
		{"matching platform", "linux", "arm64", ""},
		{"matching alias architecture", "linux", "x86_64", ""},
		{"architecture mismatch", "linux", "amd64", "linux/arm64"},
		{"os mismatch", "windows", "arm64", "linux/arm64"},
		{"empty inspect fields allowed", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			targetArch := "amd64"
			if tc.wantErr == "linux/arm64" {
				targetArch = "arm64"
			}
			if tc.name == "matching platform" {
				targetArch = "arm64"
			}
			err := ValidateTargetImageArchitecture("docker.io/example/app:1.0.0", tc.foundOS, tc.foundArch, "linux", targetArch)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestIsWrongArchitectureMessage(t *testing.T) {
	cases := map[string]bool{
		"no image found in manifest list for architecture arm64, OS linux":  true,
		"no matching manifest for linux/arm64 in the manifest list entries": true,
		"manifest does not match the specified platform":                    true,
		"authentication required":                                           false,
		"connection refused":                                                false,
	}
	for message, want := range cases {
		if got := IsWrongArchitectureMessage(message); got != want {
			t.Fatalf("IsWrongArchitectureMessage(%q) = %v, want %v", message, got, want)
		}
	}
}

func TestValidateDeployPlatform(t *testing.T) {
	cases := []struct {
		name        string
		packageArch string
		filename    string
		targetOS    string
		targetArch  string
		wantErr     string
	}{
		{"matching arch and filename platform", "amd64", "kod-demo-1.0.0-linux-amd64.kodpkg", "linux", "amd64", ""},
		{"matching arch legacy filename", "amd64", "kod-demo-1.0.0.kodpkg", "linux", "amd64", ""},
		{"arch mismatch", "arm64", "kod-demo-1.0.0-linux-arm64.kodpkg", "linux", "amd64", "does not match deploy target architecture"},
		{"filename arch disagrees with metadata", "amd64", "kod-demo-1.0.0-linux-arm64.kodpkg", "linux", "amd64", "records architecture"},
		{"filename OS mismatch", "amd64", "kod-demo-1.0.0-windows-amd64.kodpkg", "linux", "amd64", "records platform"},
		{"legacy missing arch defaults local", "", "kod-demo-1.0.0-linux-" + runtime.GOARCH + ".kodpkg", "linux", runtime.GOARCH, ""},
		{"invalid package arch", "pdp11", "demo.kodpkg", "linux", "amd64", "invalid architecture"},
		{"invalid target arch", "amd64", "demo.kodpkg", "linux", "all", "invalid deploy target architecture"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDeployPlatform(tc.packageArch, tc.filename, tc.targetOS, tc.targetArch)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}
