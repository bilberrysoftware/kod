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
)

func writeValidationTestFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidatePackageInputs(t *testing.T) {
	dir := t.TempDir()
	chartDir := filepath.Join(dir, "charts", "demo")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tgz := writeValidationTestFile(t, dir, "demo-1.0.0.tgz")
	values := writeValidationTestFile(t, dir, "values.yaml")
	nonChart := writeValidationTestFile(t, dir, "plain.txt")

	base := func() packageInputs {
		return packageInputs{ChartPath: chartDir}
	}
	cases := []struct {
		name    string
		mutate  func(*packageInputs)
		wantErr string
	}{
		{"valid local folder", func(in *packageInputs) {}, ""},
		{"valid local tgz", func(in *packageInputs) { in.ChartPath = tgz }, ""},
		{"valid remote https", func(in *packageInputs) {
			in.ChartRegistry = "https://charts.example.com/repo"
			in.ChartPath = "demo"
		}, ""},
		{"valid remote oci", func(in *packageInputs) {
			in.ChartRegistry = "oci://registry.example.com/charts/demo"
			in.ChartPath = "."
		}, ""},
		{"valid chart version", func(in *packageInputs) {
			in.ChartVersion = "1.2.3"
			in.ChartVersionSet = true
		}, ""},
		{"valid values file", func(in *packageInputs) { in.ValuesFiles = []string{values} }, ""},
		{"valid hide registries", func(in *packageInputs) { in.HideRegistries = []string{`internal\.local`, ".*"} }, ""},
		{"valid oci flag", func(in *packageInputs) { in.PackageOCI = true }, ""},
		{"missing chart", func(in *packageInputs) { in.ChartPath = "" }, "chart is required"},
		{"missing local chart path", func(in *packageInputs) { in.ChartPath = filepath.Join(dir, "missing") }, "does not exist"},
		{"non-chart local file", func(in *packageInputs) { in.ChartPath = nonChart }, "must be a chart folder"},
		{"chart registry missing scheme", func(in *packageInputs) { in.ChartRegistry = "charts.example.com/repo" }, "must start with https://"},
		{"chart registry unsupported scheme", func(in *packageInputs) { in.ChartRegistry = "ftp://charts.example.com/repo" }, "must start with https://"},
		{"chart registry credentials", func(in *packageInputs) { in.ChartRegistry = "https://user:pass@charts.example.com/repo" }, "must not contain credentials"},
		{"chart registry whitespace", func(in *packageInputs) { in.ChartRegistry = "https://charts.example.com/repo " }, "must not start or end with whitespace"},
		{"https registry without chart name", func(in *packageInputs) {
			in.ChartRegistry = "https://charts.example.com/repo"
			in.ChartPath = "."
		}, "must name the chart"},
		{"oci registry without chart path", func(in *packageInputs) { in.ChartRegistry = "oci://registry.example.com" }, "must include the chart path"},
		{"remote chart traversal", func(in *packageInputs) {
			in.ChartRegistry = "https://charts.example.com/repo"
			in.ChartPath = "../demo"
		}, "invalid path segment"},
		{"empty chart version flag", func(in *packageInputs) {
			in.ChartVersion = ""
			in.ChartVersionSet = true
		}, "must not be empty"},
		{"invalid chart version whitespace", func(in *packageInputs) { in.ChartVersion = "1.2.3 4" }, "must not contain whitespace"},
		{"invalid chart version slash", func(in *packageInputs) { in.ChartVersion = "1.2.3/4" }, "not a valid Helm chart version"},
		{"missing values file", func(in *packageInputs) { in.ValuesFiles = []string{filepath.Join(dir, "missing-values.yaml")} }, "does not exist"},
		{"values path is directory", func(in *packageInputs) { in.ValuesFiles = []string{chartDir} }, "is a directory"},
		{"invalid hide regex", func(in *packageInputs) { in.HideRegistries = []string{"["} }, "Error compiling hide-registries regexp"},
		{"hide registry with scheme", func(in *packageInputs) { in.HideRegistries = []string{"https://internal.local"} }, "must not start with"},
		{"empty hide registry", func(in *packageInputs) { in.HideRegistries = []string{" "} }, "must not be empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			err := validatePackageInputs(in)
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

func TestValidatePopulateInputs(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo.kodpkg")
	oci := writeValidationTestFile(t, dir, "demo.kodoci")
	app := writeValidationTestFile(t, dir, "demo.kodapp")
	txt := writeValidationTestFile(t, dir, "demo.txt")
	outDir := filepath.Join(dir, "existing-output.kodapp")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := func() populateInputs {
		return populateInputs{PackagePath: pkg, RegistryURL: "https://registry.example:5000", ProjectFolder: "kod/containers"}
	}
	cases := []struct {
		name    string
		mutate  func(*populateInputs)
		wantErr string
	}{
		{"valid kodpkg", func(in *populateInputs) {}, ""},
		{"valid kodoci", func(in *populateInputs) { in.PackagePath = oci }, ""},
		{"valid explicit output", func(in *populateInputs) { in.OutputPath = filepath.Join(dir, "out.kodapp") }, ""},
		{"valid default project", func(in *populateInputs) { in.ProjectFolder = "" }, ""},
		{"valid bare registry host", func(in *populateInputs) { in.RegistryURL = "registry.example:5000" }, ""},
		{"missing package", func(in *populateInputs) { in.PackagePath = "" }, "package is required"},
		{"kodapp input", func(in *populateInputs) { in.PackagePath = app }, "kod populate expects a .kodpkg or .kodoci input"},
		{"missing package file", func(in *populateInputs) { in.PackagePath = filepath.Join(dir, "nope.kodpkg") }, "does not exist"},
		{"wrong extension", func(in *populateInputs) { in.PackagePath = txt }, "must be a .kodpkg or .kodoci file"},
		{"package is directory", func(in *populateInputs) { in.PackagePath = dir }, "is a directory"},
		{"missing registry", func(in *populateInputs) { in.RegistryURL = "" }, "registry is required"},
		{"registry credentials", func(in *populateInputs) { in.RegistryURL = "https://user:pass@registry.example" }, "without credentials"},
		{"registry with path", func(in *populateInputs) { in.RegistryURL = "https://registry.example/base" }, "without a path"},
		{"registry invalid scheme", func(in *populateInputs) { in.RegistryURL = "ftp://registry.example" }, "unsupported URL scheme"},
		{"registry invalid port", func(in *populateInputs) { in.RegistryURL = "https://registry.example:99999" }, "invalid port"},
		{"project traversal", func(in *populateInputs) { in.ProjectFolder = "kod/../containers" }, "invalid path segment"},
		{"project whitespace", func(in *populateInputs) { in.ProjectFolder = "kod containers" }, "whitespace"},
		{"bad output extension", func(in *populateInputs) { in.OutputPath = filepath.Join(dir, "out.zip") }, "must end with .kodapp"},
		{"output is directory", func(in *populateInputs) { in.OutputPath = outDir }, "is a directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			err := validatePopulateInputs(in)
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

func TestValidateDeployInputs(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo.kodpkg")
	app := writeValidationTestFile(t, dir, "demo.kodapp")
	txt := writeValidationTestFile(t, dir, "demo.txt")
	values := writeValidationTestFile(t, dir, "values.yaml")
	base := func() deployInputs {
		return deployInputs{
			PackagePath:    pkg,
			DeploymentName: "demo-release",
			Namespace:      "default",
			RegistryURL:    "https://registry.example:5000",
			ProjectFolder:  "kod/containers",
		}
	}
	cases := []struct {
		name    string
		mutate  func(*deployInputs)
		wantErr string
	}{
		{"valid kodpkg", func(in *deployInputs) {}, ""},
		{"valid kodapp without registry", func(in *deployInputs) {
			in.PackagePath = app
			in.RegistryURL = ""
		}, ""},
		{"valid values and secret", func(in *deployInputs) {
			in.ValuesFiles = []string{values}
			in.AdditionalImagePullSecrets = []string{"pull-secret"}
		}, ""},
		{"valid default project", func(in *deployInputs) { in.ProjectFolder = "" }, ""},
		{"missing package", func(in *deployInputs) { in.PackagePath = "" }, "package is required"},
		{"wrong extension", func(in *deployInputs) { in.PackagePath = txt }, "must end with .kodpkg, .kodoci or .kodapp"},
		{"missing package file", func(in *deployInputs) { in.PackagePath = filepath.Join(dir, "nope.kodpkg") }, "does not exist"},
		{"missing deployment name", func(in *deployInputs) { in.DeploymentName = "" }, "deployment is required"},
		{"invalid release name uppercase", func(in *deployInputs) { in.DeploymentName = "Demo" }, "not a valid Helm release name"},
		{"invalid release name too long", func(in *deployInputs) { in.DeploymentName = strings.Repeat("a", 54) }, "not a valid Helm release name"},
		{"missing namespace", func(in *deployInputs) { in.Namespace = "" }, "namespace must not be empty"},
		{"invalid namespace", func(in *deployInputs) { in.Namespace = "Bad_NS" }, "not a valid Kubernetes namespace name"},
		{"missing registry for kodpkg", func(in *deployInputs) { in.RegistryURL = "" }, "registry is required when deploying a .kodpkg"},
		{"invalid registry", func(in *deployInputs) { in.RegistryURL = "https://user:pass@registry.example" }, "without credentials"},
		{"invalid project", func(in *deployInputs) { in.ProjectFolder = "kod//containers" }, "invalid path segment"},
		{"missing values file", func(in *deployInputs) { in.ValuesFiles = []string{filepath.Join(dir, "missing.yaml")} }, "does not exist"},
		{"invalid pull secret", func(in *deployInputs) { in.AdditionalImagePullSecrets = []string{"Bad_Secret"} }, "not a valid Kubernetes secret name"},
		{"empty pull secret", func(in *deployInputs) { in.AdditionalImagePullSecrets = []string{""} }, "is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			err := validateDeployInputs(in)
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

func TestValidateUnpackInputs(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo.kodpkg")
	oci := writeValidationTestFile(t, dir, "demo.kodoci")
	app := writeValidationTestFile(t, dir, "demo.kodapp")
	cases := []struct {
		name    string
		input   string
		wantErr string
	}{
		{"valid kodpkg", pkg, ""},
		{"valid kodoci", oci, ""},
		{"missing package", "", "package is required"},
		{"kodapp rejected", app, ".kodapp is a deployment record"},
		{"missing file", filepath.Join(dir, "missing.kodpkg"), "does not exist"},
		{"directory", dir, "is a directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUnpackInputs(tc.input)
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

func TestValidateOCIInputs(t *testing.T) {
	dir := t.TempDir()
	pkg := writeValidationTestFile(t, dir, "demo.kodpkg")
	oci := writeValidationTestFile(t, dir, "demo.kodoci")
	txt := writeValidationTestFile(t, dir, "demo.txt")
	config := writeValidationTestFile(t, dir, "config.json")
	outDir := filepath.Join(dir, "existing.kodoci")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("pack", func(t *testing.T) {
		cases := []struct {
			name    string
			in      ociPackInputs
			wantErr string
		}{
			{"valid", ociPackInputs{PackagePath: pkg}, ""},
			{"valid output and arch", ociPackInputs{PackagePath: pkg, OutputPath: filepath.Join(dir, "out.kodoci"), Arch: "amd64", ArchSet: true}, ""},
			{"missing package", ociPackInputs{}, "package is required"},
			{"wrong extension", ociPackInputs{PackagePath: txt}, "must be a .kodpkg file"},
			{"missing file", ociPackInputs{PackagePath: filepath.Join(dir, "missing.kodpkg")}, "does not exist"},
			{"wrong output extension", ociPackInputs{PackagePath: pkg, OutputPath: filepath.Join(dir, "out.zip")}, "must end with .kodoci"},
			{"output is directory", ociPackInputs{PackagePath: pkg, OutputPath: outDir}, "is a directory"},
			{"empty arch flag", ociPackInputs{PackagePath: pkg, Arch: "", ArchSet: true}, "--arch must not be empty"},
			{"invalid arch", ociPackInputs{PackagePath: pkg, Arch: "pdp11", ArchSet: true}, "unsupported architecture"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertValidationError(t, validateOCIPackInputs(tc.in), tc.wantErr)
			})
		}
	})

	t.Run("unpack", func(t *testing.T) {
		cases := []struct {
			name    string
			in      ociUnpackInputs
			wantErr string
		}{
			{"valid", ociUnpackInputs{PackagePath: oci}, ""},
			{"valid output dir", ociUnpackInputs{PackagePath: oci, OutputDir: dir}, ""},
			{"missing package", ociUnpackInputs{}, "package is required"},
			{"wrong extension", ociUnpackInputs{PackagePath: txt}, "must be a .kodoci file"},
			{"missing file", ociUnpackInputs{PackagePath: filepath.Join(dir, "missing.kodoci")}, "does not exist"},
			{"output is file", ociUnpackInputs{PackagePath: oci, OutputDir: pkg}, "is not a directory"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertValidationError(t, validateOCIUnpackInputs(tc.in), tc.wantErr)
			})
		}
	})

	t.Run("push", func(t *testing.T) {
		cases := []struct {
			name    string
			in      ociPushInputs
			wantErr string
		}{
			{"valid", ociPushInputs{PackagePath: oci, DestinationRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1}, ""},
			{"valid registry config", ociPushInputs{PackagePath: oci, DestinationRef: "127.0.0.1:5000/kod/demo:1.0.0", ArgCount: 1, RegistryConfig: config}, ""},
			{"missing package", ociPushInputs{DestinationRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1}, "package is required"},
			{"wrong extension", ociPushInputs{PackagePath: txt, DestinationRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1}, "must be a .kodoci file"},
			{"missing destination", ociPushInputs{PackagePath: oci, ArgCount: 0}, "exactly one destination reference"},
			{"too many destinations", ociPushInputs{PackagePath: oci, DestinationRef: "a/b:1", ArgCount: 2}, "exactly one destination reference"},
			{"destination missing tag", ociPushInputs{PackagePath: oci, DestinationRef: "registry.example.com/kod/demo", ArgCount: 1}, "must include a tag"},
			{"destination digest", ociPushInputs{PackagePath: oci, DestinationRef: "registry.example.com/kod/demo@sha256:" + strings.Repeat("a", 64), ArgCount: 1}, "must use a tag, not a digest"},
			{"destination credentials", ociPushInputs{PackagePath: oci, DestinationRef: "user:pass@registry.example.com/kod/demo:1.0.0", ArgCount: 1}, "credentials or userinfo"},
			{"missing registry config", ociPushInputs{PackagePath: oci, DestinationRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, RegistryConfig: filepath.Join(dir, "missing.json")}, "cannot be read"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertValidationError(t, validateOCIPushInputs(tc.in), tc.wantErr)
			})
		}
	})

	t.Run("pull", func(t *testing.T) {
		cases := []struct {
			name    string
			in      ociPullInputs
			wantErr string
		}{
			{"valid tag", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1}, ""},
			{"valid digest", ociPullInputs{SourceRef: "registry.example.com/kod/demo@sha256:" + strings.Repeat("a", 64), ArgCount: 1}, ""},
			{"valid output and config", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, OutputPath: filepath.Join(dir, "pulled.kodoci"), RegistryConfig: config}, ""},
			{"missing source", ociPullInputs{ArgCount: 0}, "exactly one source reference"},
			{"too many sources", ociPullInputs{SourceRef: "a/b:1", ArgCount: 2}, "exactly one source reference"},
			{"source missing tag", ociPullInputs{SourceRef: "registry.example.com/kod/demo", ArgCount: 1}, "must include a tag or digest"},
			{"source credentials", ociPullInputs{SourceRef: "user:pass@registry.example.com/kod/demo:1.0.0", ArgCount: 1}, "credentials or userinfo"},
			{"bad output extension", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, OutputPath: filepath.Join(dir, "out.zip")}, "must end with .kodoci"},
			{"output exists", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, OutputPath: oci}, "already exists"},
			{"output is directory", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, OutputPath: outDir}, "is a directory"},
			{"missing registry config", ociPullInputs{SourceRef: "registry.example.com/kod/demo:1.0.0", ArgCount: 1, RegistryConfig: filepath.Join(dir, "missing.json")}, "cannot be read"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertValidationError(t, validateOCIPullInputs(tc.in), tc.wantErr)
			})
		}
	})

	t.Run("inspect", func(t *testing.T) {
		cases := []struct {
			name    string
			in      ociInspectInputs
			wantErr string
		}{
			{"valid", ociInspectInputs{PackagePath: oci}, ""},
			{"missing package", ociInspectInputs{}, "package is required"},
			{"wrong extension", ociInspectInputs{PackagePath: txt}, "must be a .kodoci file"},
			{"missing file", ociInspectInputs{PackagePath: filepath.Join(dir, "missing.kodoci")}, "does not exist"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertValidationError(t, validateOCIInspectInputs(tc.in), tc.wantErr)
			})
		}
	})
}

func assertValidationError(t *testing.T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("error = %v, want substring %q", err, wantErr)
	}
}
