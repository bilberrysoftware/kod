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

	"kod/internal"
	"kod/types"
)

func TestGenerateNamespacesDefaultSampleBecomesValidWhenEntryUncommented(t *testing.T) {
	content, err := buildGeneratedNamespaces(nil, false)
	if err != nil {
		t.Fatalf("default sample generation failed: %v", err)
	}
	text := string(content)
	for _, want := range []string{"format: kod-namespaces", "formatVersion: \"1\"", "namespaces:", "  # - name: myapp", "istio-injection: enabled", "example.com/owner: platform-team"} {
		if !strings.Contains(text, want) {
			t.Fatalf("default sample missing %q:\n%s", want, text)
		}
	}
	uncommented := strings.ReplaceAll(text, "  # ", "  ")
	doc, err := internal.ValidateNamespacesBytes([]byte(uncommented))
	if err != nil {
		t.Fatalf("uncommented default sample is invalid: %v\n%s", err, uncommented)
	}
	if len(doc.Namespaces) != 1 || doc.Namespaces[0].Name != "myapp" || doc.Namespaces[0].Labels["istio-injection"] != "enabled" || doc.Namespaces[0].Annotations["example.com/owner"] != "platform-team" {
		t.Fatalf("unexpected uncommented sample parse: %#v", doc)
	}
}

func TestGenerateNamespacesPrefillsEntriesInOrder(t *testing.T) {
	content, err := buildGeneratedNamespaces([]string{"myapp", "backend"}, false)
	if err != nil {
		t.Fatalf("prefilled generation failed: %v", err)
	}
	if !strings.Contains(string(content), "labels: {}") || !strings.Contains(string(content), "annotations: {}") {
		t.Fatalf("empty maps were not written as {}:\n%s", content)
	}
	doc, err := internal.ValidateNamespacesBytes(content)
	if err != nil {
		t.Fatalf("prefilled output is invalid: %v\n%s", err, content)
	}
	if len(doc.Namespaces) != 2 || doc.Namespaces[0].Name != "myapp" || doc.Namespaces[1].Name != "backend" {
		t.Fatalf("entries not in argument order: %#v", doc.Namespaces)
	}
	if len(doc.Namespaces[0].Labels) != 0 || len(doc.Namespaces[1].Annotations) != 0 {
		t.Fatalf("unexpected non-empty maps without --istio: %#v", doc.Namespaces)
	}
}

func TestGenerateNamespacesIstioLabel(t *testing.T) {
	content, err := buildGeneratedNamespaces([]string{"myapp", "backend"}, true)
	if err != nil {
		t.Fatalf("istio generation failed: %v", err)
	}
	doc, err := internal.ValidateNamespacesBytes(content)
	if err != nil {
		t.Fatalf("istio output is invalid: %v", err)
	}
	for _, entry := range doc.Namespaces {
		if entry.Labels["istio-injection"] != "enabled" {
			t.Fatalf("missing istio label for %q: %#v", entry.Name, entry)
		}
	}
}

func TestGenerateNamespacesRejectsInvalidArguments(t *testing.T) {
	cases := []struct {
		name  string
		names []string
		istio bool
		want  string
	}{
		{"istio without names", nil, true, "--istio requires at least one"},
		{"empty name", []string{""}, false, "must not be empty"},
		{"invalid name", []string{"Bad_Name"}, false, "not a valid Kubernetes namespace name"},
		{"duplicate", []string{"myapp", "myapp"}, false, "duplicated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := buildGeneratedNamespaces(tc.names, tc.istio); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestWriteGeneratedNamespacesRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, types.KodNamespacesFileName)
	if err := writeGeneratedNamespaces(dir, []string{"myapp"}, true); err != nil {
		t.Fatalf("first write failed: %v", err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeGeneratedNamespaces(dir, []string{"backend"}, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("existing file was changed after refusal")
	}
}

func TestNamespaceCommandFlagsAndHelp(t *testing.T) {
	if generateCmd == nil || generateNamespacesCmd == nil {
		t.Fatal("generate command hierarchy is missing")
	}
	nameFlag := generateNamespacesCmd.Flags().Lookup("namespace")
	if nameFlag == nil || nameFlag.Shorthand != "n" {
		t.Fatalf("generate namespaces -n flag missing: %#v", nameFlag)
	}
	if generateNamespacesCmd.Flags().Lookup("istio") == nil {
		t.Fatal("generate namespaces --istio flag missing")
	}
	nsFlag := packageCmd.Flags().Lookup("namespaces")
	if nsFlag == nil || nsFlag.DefValue != "" {
		t.Fatalf("package --namespaces flag missing: %#v", nsFlag)
	}
	for _, want := range []string{"--namespaces", "kod-namespaces.yaml"} {
		if !strings.Contains(packageCmd.Long, want) {
			t.Fatalf("package help does not mention %q", want)
		}
	}
	if destroyCmd.Flags().Lookup("package") == nil || destroyCmd.Flags().Lookup("deployment") == nil || destroyCmd.Flags().Lookup("namespace") == nil || destroyCmd.Flags().Lookup("values") == nil {
		t.Fatal("destroy command flags are incomplete")
	}
	for _, want := range []string{"helm uninstall", "helmfile destroy", "app.kubernetes.io/managed-by=kod", "kod-namespaces.yaml"} {
		if !strings.Contains(destroyCmd.Long, want) {
			t.Fatalf("destroy help does not mention %q", want)
		}
	}
}

func TestValidateDestroyInputs(t *testing.T) {
	dir := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, dir)
	validValues := filepath.Join(t.TempDir(), "values.yaml")
	if err := os.WriteFile(validValues, []byte("releases: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateDestroyInputs(destroyInputs{PackagePath: pkgPath, DeploymentName: "demo", Namespace: "default"}); err != nil {
		t.Fatalf("valid chart destroy inputs rejected: %v", err)
	}
	cases := []struct {
		name string
		in   destroyInputs
		want string
	}{
		{"missing package", destroyInputs{DeploymentName: "demo", Namespace: "default"}, "-p/--package is required"},
		{"bad extension", destroyInputs{PackagePath: "demo.txt", DeploymentName: "demo", Namespace: "default"}, "must end with"},
		{"invalid namespace", destroyInputs{PackagePath: pkgPath, DeploymentName: "demo", Namespace: "Bad_Name"}, "not a valid Kubernetes namespace name"},
		{"missing deployment for chart", destroyInputs{PackagePath: pkgPath, Namespace: "default"}, "-d/--deployment is required"},
		{"missing values file", destroyInputs{PackagePath: pkgPath, DeploymentName: "demo", Namespace: "default", ValuesFiles: []string{filepath.Join(dir, "missing.yaml")}}, "does not exist"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateDestroyInputs(tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}
