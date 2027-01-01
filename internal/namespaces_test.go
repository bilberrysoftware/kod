/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

func TestValidateNamespacesBytesValidAndPreservesInput(t *testing.T) {
	data := []byte(`# user comment
format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: myapp
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: platform-team
`)
	doc, err := ValidateNamespacesBytes(data)
	if err != nil {
		t.Fatalf("valid namespaces file rejected: %v", err)
	}
	if len(doc.Namespaces) != 1 || doc.Namespaces[0].Name != "myapp" || doc.Namespaces[0].Labels["istio-injection"] != "enabled" || doc.Namespaces[0].Annotations["example.com/owner"] != "platform-team" {
		t.Fatalf("unexpected parsed namespaces: %#v", doc)
	}
	original := string(data)
	if string(data) != original || !bytes.Contains(data, []byte("# user comment")) {
		t.Fatalf("validation changed supplied bytes: %q", data)
	}
	path := filepath.Join(t.TempDir(), types.KodNamespacesFileName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, loaded, err := LoadNamespacesFile(path)
	if err != nil {
		t.Fatalf("LoadNamespacesFile failed: %v", err)
	}
	if !bytes.Equal(loaded, data) {
		t.Fatalf("LoadNamespacesFile changed original bytes")
	}
}

func TestValidateNamespacesBytesRejectsInvalidConfigurations(t *testing.T) {
	header := "format: kod-namespaces\nformatVersion: \"1\"\n"
	cases := []struct {
		name string
		data string
		want string
	}{
		{"empty", "", "empty"},
		{"missing format", "formatVersion: \"1\"\nnamespaces:\n  - name: myapp\n", "unsupported kod-namespaces format"},
		{"wrong format", "format: other\nformatVersion: \"1\"\nnamespaces:\n  - name: myapp\n", "unsupported kod-namespaces format"},
		{"wrong format version", "format: kod-namespaces\nformatVersion: \"2\"\nnamespaces:\n  - name: myapp\n", "unsupported kod-namespaces formatVersion"},
		{"numeric format version", "format: kod-namespaces\nformatVersion: 1\nnamespaces:\n  - name: myapp\n", "formatVersion must be a string"},
		{"numeric namespace name", header + "namespaces:\n  - name: 123\n", "name must be a string"},
		{"missing namespaces", header + "namespaces: []\n", "non-empty namespaces list"},
		{"invalid name", header + "namespaces:\n  - name: UpperCase\n", "not a valid Kubernetes namespace name"},
		{"duplicate name", header + "namespaces:\n  - name: myapp\n  - name: myapp\n", "duplicated"},
		{"unknown top field", header + "namespaces:\n  - name: myapp\nunknown: true\n", "unknown"},
		{"unknown namespace field", header + "namespaces:\n  - name: myapp\n    color: blue\n", "color"},
		{"non-string label", header + "namespaces:\n  - name: myapp\n    labels:\n      count: 3\n", "must be a string"},
		{"non-string annotation", header + "namespaces:\n  - name: myapp\n    annotations:\n      enabled: true\n", "must be a string"},
		{"labels not mapping", header + "namespaces:\n  - name: myapp\n    labels: []\n", "must be a mapping"},
		{"non-string label key", header + "namespaces:\n  - name: myapp\n    labels:\n      1: three\n", "must be a string"},
		{"invalid label key", header + "namespaces:\n  - name: myapp\n    labels:\n      Bad/Key: value\n", "invalid"},
		{"invalid label value", header + "namespaces:\n  - name: myapp\n    labels:\n      example.com/owner: bad value\n", "label value"},
		{"reserved managed-by", header + "namespaces:\n  - name: myapp\n    labels:\n      app.kubernetes.io/managed-by: code\n", "reserved"},
		{"reserved name", header + "namespaces:\n  - name: myapp\n    labels:\n      app.kubernetes.io/name: other\n", "reserved"},
		{"reserved instance", header + "namespaces:\n  - name: myapp\n    labels:\n      app.kubernetes.io/instance: other\n", "reserved"},
		{"reserved annotation", header + "namespaces:\n  - name: myapp\n    annotations:\n      kod.bilberrysoftware.com/package-version: v2\n", "reserved"},
		{"malformed YAML", "format: [", "invalid YAML"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateNamespacesBytes([]byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidateNamespacesBytes(%s) error = %v, want containing %q", tc.name, err, tc.want)
			}
		})
	}
}

func installFakeKubectlForNamespaces(t *testing.T, script string) (string, string) {
	t.Helper()
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "kubectl.log")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("KUBECTL_LOG", logPath)
	return binDir, logPath
}

const fakeNamespaceKubectl = `#!/bin/sh
printf 'kubectl' >> "$KUBECTL_LOG"
for arg in "$@"; do printf ' %s' "$arg" >> "$KUBECTL_LOG"; done
printf '\n' >> "$KUBECTL_LOG"
if [ "$1" = "get" ] && [ "$2" = "namespace" ]; then
  name="$3"
  case ":${EXISTING_NAMESPACES:-}:" in
    *":$name:"*) echo "namespace/$name" ;;
  esac
  exit 0
fi
if [ "$1" = "get" ] && [ "$2" = "namespaces" ]; then
  for name in ${OWNED_NAMESPACES:-}; do echo "namespace/$name"; done
  exit 0
fi
if [ "$1" = "delete" ] && [ "${FAIL_DELETE_NAMESPACE:-}" = "$3" ]; then
  echo "simulated delete failure" >&2
  exit 1
fi
exit 0
`

func TestApplyNamespaceConfigurationCreatesLabelsAndSkipsExisting(t *testing.T) {
	_, logPath := installFakeKubectlForNamespaces(t, fakeNamespaceKubectl)
	t.Setenv("EXISTING_NAMESPACES", "existing-ns")
	entries := []types.NamespaceConfig{
		{Name: "myapp", Labels: map[string]string{"z-key": "z", "istio-injection": "enabled"}, Annotations: map[string]string{"z.example/key": "z", "example.com/owner": "platform-team"}},
		{Name: "existing-ns", Labels: map[string]string{"istio-injection": "enabled"}},
		{Name: "backend", Labels: map[string]string{}, Annotations: map[string]string{}},
	}
	err := ApplyNamespaceConfiguration(entries, NamespaceOwnership{PackageName: "demo", PackageVersion: "1.2.3", DeploymentIdentity: "instance"})
	if err != nil {
		t.Fatalf("ApplyNamespaceConfiguration failed: %v", err)
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	want := []string{
		"kubectl get namespace myapp --ignore-not-found -o name",
		"kubectl create namespace myapp",
		"kubectl label namespace myapp istio-injection=enabled z-key=z --overwrite",
		"kubectl annotate namespace myapp example.com/owner=platform-team z.example/key=z --overwrite",
		"kubectl label namespace myapp app.kubernetes.io/managed-by=kod app.kubernetes.io/name=demo app.kubernetes.io/instance=instance --overwrite",
		"kubectl annotate namespace myapp kod.bilberrysoftware.com/package-version=1.2.3 --overwrite",
		"kubectl get namespace existing-ns --ignore-not-found -o name",
		"kubectl get namespace backend --ignore-not-found -o name",
		"kubectl create namespace backend",
		"kubectl label namespace backend app.kubernetes.io/managed-by=kod app.kubernetes.io/name=demo app.kubernetes.io/instance=instance --overwrite",
		"kubectl annotate namespace backend kod.bilberrysoftware.com/package-version=1.2.3 --overwrite",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected kubectl command sequence:\n got:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestDeleteOwnedNamespacesUsesFullSelectorAndOnlyListedNamespaces(t *testing.T) {
	_, logPath := installFakeKubectlForNamespaces(t, fakeNamespaceKubectl)
	t.Setenv("OWNED_NAMESPACES", "myapp backend")
	err := DeleteOwnedNamespaces(NamespaceOwnership{PackageName: "demo", PackageVersion: "1.2.3", DeploymentIdentity: "instance"})
	if err != nil {
		t.Fatalf("DeleteOwnedNamespaces failed: %v", err)
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logBytes)
	if !strings.Contains(text, "kubectl get namespaces -l app.kubernetes.io/managed-by=kod,app.kubernetes.io/name=demo,app.kubernetes.io/instance=instance -o name") {
		t.Fatalf("full ownership selector not used: %s", text)
	}
	if !strings.Contains(text, "kubectl delete namespace myapp --wait=true") || !strings.Contains(text, "kubectl delete namespace backend --wait=true") {
		t.Fatalf("owned namespaces were not deleted: %s", text)
	}
	if strings.Contains(text, "delete namespace pre-existing") {
		t.Fatalf("unexpected deletion of pre-existing namespace: %s", text)
	}
}

func TestDeleteOwnedNamespacesFailsWhenDeletionFails(t *testing.T) {
	installFakeKubectlForNamespaces(t, fakeNamespaceKubectl)
	t.Setenv("OWNED_NAMESPACES", "myapp")
	t.Setenv("FAIL_DELETE_NAMESPACE", "myapp")
	err := DeleteOwnedNamespaces(NamespaceOwnership{PackageName: "demo", PackageVersion: "1.2.3", DeploymentIdentity: "instance"})
	if err == nil || !strings.Contains(err.Error(), "failed deleting namespace") {
		t.Fatalf("expected deletion failure, got %v", err)
	}
}
