//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestZotChartAndKodinfoOCIRoundTrip(t *testing.T) {
	for _, tool := range []string{"zot", "helm", "oras"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available in PATH; skipping Zot integration test", tool)
		}
	}
	address, cleanup := startTestZot(t)
	defer cleanup()

	chartDir := filepath.Join(t.TempDir(), "demo")
	writeTestFile(t, filepath.Join(chartDir, "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\nappVersion: \"1.0.0\"\n")
	writeTestFile(t, filepath.Join(chartDir, "values.yaml"), "replicaCount: 1\n")
	packageDir := t.TempDir()
	cmd := exec.Command("helm", "package", chartDir, "--destination", packageDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helm package failed: %v: %s", err, output)
	}
	archivePath := filepath.Join(packageDir, "demo-1.0.0.tgz")
	pushCmd := exec.Command("helm", "push", archivePath, "oci://"+address+"/kod/charts", "--plain-http")
	if output, err := pushCmd.CombinedOutput(); err != nil {
		t.Fatalf("helm push to Zot failed: %v: %s", err, output)
	}
	fetchCmd := exec.Command("oras", "manifest", "fetch", "--plain-http", address+"/kod/charts/demo:1.0.0")
	fetchOutput, err := fetchCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("oras manifest fetch failed: %v: %s", err, fetchOutput)
	}
	manifest := OCIManifest{}
	if err := json.Unmarshal(fetchOutput, &manifest); err != nil {
		t.Fatalf("invalid Helm chart manifest from Zot: %v", err)
	}
	if manifest.Config.MediaType != "application/vnd.cncf.helm.config.v1+json" {
		t.Fatalf("unexpected Helm chart config media type: %q", manifest.Config.MediaType)
	}
	if len(manifest.Layers) != 1 || manifest.Layers[0].MediaType != "application/vnd.cncf.helm.chart.content.v1.tar+gzip" {
		t.Fatalf("unexpected Helm chart layers: %#v", manifest.Layers)
	}
	pullDir := t.TempDir()
	pullCmd := exec.Command("helm", "pull", "oci://"+address+"/kod/charts/demo", "--version", "1.0.0", "--plain-http", "--destination", pullDir)
	if output, err := pullCmd.CombinedOutput(); err != nil {
		t.Fatalf("helm pull from Zot failed: %v: %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(pullDir, "demo-1.0.0.tgz")); err != nil {
		t.Fatalf("pulled Helm chart archive missing: %v", err)
	}

	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "app.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  repository: oci://example.invalid/charts/app\nvalues:\n  - path: values.yaml\n")
	writeTestFile(t, filepath.Join(root, "values.yaml"), "replicaCount: 2\n")
	ref := address + "/kod/kodinfo/app:1.0.0"
	pushResult, err := PushKodinfoOCI(filepath.Join(root, "app.kodinfo"), ref, OCIRegistryOptions{PlainHTTP: true}, "test")
	if err != nil {
		t.Fatalf("PushKodinfoOCI to Zot failed: %v", err)
	}
	if pushResult.ManifestDigest == "" || pushResult.Root != "app.kodinfo" {
		t.Fatalf("unexpected kodinfo push result: %#v", pushResult)
	}
	pullPath := filepath.Join(t.TempDir(), "pulled.kodinfo.oci")
	if _, err := PullKodinfoOCI(ref, pullPath, OCIRegistryOptions{PlainHTTP: true}); err != nil {
		t.Fatalf("PullKodinfoOCI from Zot failed: %v", err)
	}
	info, err := InspectKodinfoOCI(pullPath)
	if err != nil || !strings.EqualFold(info.Root, "app.kodinfo") {
		t.Fatalf("pulled kodinfo from Zot invalid: %#v, %v", info, err)
	}
}
