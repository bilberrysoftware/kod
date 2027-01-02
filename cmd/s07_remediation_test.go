/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestOCIChartReferenceWithPath(t *testing.T) {
	cases := []struct {
		registry string
		path     string
		want     string
		changed  bool
	}{
		{"oci://ghcr.io/kyverno/charts/kyverno", "kyverno", "oci://ghcr.io/kyverno/charts/kyverno", false},
		{"oci://ghcr.io/konpyutaika/helm-charts", "nifikop", "oci://ghcr.io/konpyutaika/helm-charts/nifikop", true},
		{"oci://ghcr.io/kyverno/charts/kyverno/", "kyverno", "oci://ghcr.io/kyverno/charts/kyverno/", false},
		{"oci://ghcr.io/kyverno/charts/kyverno", ".", "oci://ghcr.io/kyverno/charts/kyverno", false},
		{"oci://ghcr.io/kyverno/charts/kyverno", "", "oci://ghcr.io/kyverno/charts/kyverno", false},
	}
	for _, tc := range cases {
		got, changed := ociChartReferenceWithPath(tc.registry, tc.path)
		if got != tc.want || changed != tc.changed {
			t.Fatalf("ociChartReferenceWithPath(%q, %q) = (%q, %v), want (%q, %v)", tc.registry, tc.path, got, changed, tc.want, tc.changed)
		}
	}
}

func TestIsRemoteChartArchiveURL(t *testing.T) {
	good := []string{
		"https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz",
		"https://example.test/charts/demo.tar.gz",
	}
	for _, value := range good {
		if !isRemoteChartArchiveURL(value) {
			t.Fatalf("expected remote chart URL to be accepted: %s", value)
		}
	}
	bad := []string{
		"http://example.test/charts/demo.tgz",
		"https://user:pass@example.test/charts/demo.tgz",
		"https://example.test/charts/demo.zip",
		"https://example.test/charts/demo.tgz#fragment",
		"https://example.test/charts/demo.tgz with-space",
		"./charts/demo.tgz",
	}
	for _, value := range bad {
		if isRemoteChartArchiveURL(value) {
			t.Fatalf("expected remote chart URL to be rejected: %s", value)
		}
	}
}

func TestDownloadRemoteChartArchiveWithClient(t *testing.T) {
	payload := []byte("chart-archive-bytes")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/charts/demo-1.0.0.tgz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	path, err := downloadRemoteChartArchiveWithClient(context.Background(), server.URL+"/charts/demo-1.0.0.tgz", server.Client())
	if err != nil {
		t.Fatalf("downloadRemoteChartArchiveWithClient: %v", err)
	}
	defer os.Remove(path)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded archive mismatch: %v %q", err, string(got))
	}
	if _, err := downloadRemoteChartArchiveWithClient(context.Background(), "http://example.test/charts/demo.tgz", server.Client()); err == nil {
		t.Fatal("plain HTTP chart URL must be rejected")
	}
}

func TestValidatePackageInputsAcceptsHTTPSChartArchiveURL(t *testing.T) {
	in := packageInputs{ChartPath: "https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz"}
	if err := validatePackageInputs(in); err != nil {
		t.Fatalf("valid HTTPS chart archive URL rejected: %v", err)
	}
	in.ChartRegistry = "https://charts.example.test/repo"
	if err := validatePackageInputs(in); err == nil || !strings.Contains(err.Error(), "-r/--registry cannot be combined") {
		t.Fatalf("expected registry combination rejection, got %v", err)
	}
}

func TestPackageInspectFailureIsFatal(t *testing.T) {
	if !packageInspectFailureIsFatal(`time="x" level=fatal msg="Error parsing image name: manifest unknown"`) {
		t.Fatal("generic inspection failure must be fatal")
	}
	if packageInspectFailureIsFatal(`no image found in image index for architecture "amd64", OS "linux"`) {
		t.Fatal("wrong-architecture inspection failure remains a platform skip")
	}
}
