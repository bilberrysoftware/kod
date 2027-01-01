/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseKodinfoValidChartAndHelmfile(t *testing.T) {
	chartDoc := []byte(`format: kodinfo
formatVersion: "1"
metadata:
  name: demo
  description: Demo recipe
  vendor: Example
  version: 1.0.0
chart:
  name: demo
  version: 1.2.3
  repository: oci://ghcr.io/example/charts/demo
  digest: sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
hints:
  - path: ./kod-hints.yaml
values:
  - path: values.yaml
`)
	doc, err := ParseKodinfo(chartDoc)
	if err != nil {
		t.Fatalf("ParseKodinfo chart failed: %v", err)
	}
	if doc.Chart == nil || doc.Chart.Name != "demo" || doc.Chart.Version != "1.2.3" || doc.Metadata == nil || doc.Metadata.Vendor != "Example" {
		t.Fatalf("unexpected chart document: %#v", doc)
	}
	if len(doc.Hints) != 1 || doc.Hints[0].Path != "./kod-hints.yaml" || len(doc.Values) != 1 {
		t.Fatalf("unexpected file references: %#v %#v", doc.Hints, doc.Values)
	}

	helmfileDoc := []byte(`format: kodinfo
formatVersion: "1"
helmfile:
  path: helmfile.yaml
  chartKodinfos:
    - ./charts/app.kodinfo
    - https://charts.example.org/postgresql.kodinfo
    - github.com/acme/charts@main/kodinfo/redis.kodinfo
values:
  - path: state-values.yaml
`)
	hf, err := ParseKodinfo(helmfileDoc)
	if err != nil {
		t.Fatalf("ParseKodinfo helmfile failed: %v", err)
	}
	if hf.Helmfile == nil || len(hf.Helmfile.ChartKodinfos) != 3 || hf.Chart != nil {
		t.Fatalf("unexpected helmfile document: %#v", hf)
	}
}

func TestParseKodinfoRejectsInvalid(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{name: "wrong format", content: "format: other\nformatVersion: \"1\"\nchart:\n  name: demo\n  path: chart.tgz\n", want: "format must be"},
		{name: "wrong version", content: "format: kodinfo\nformatVersion: \"2\"\nchart:\n  name: demo\n  path: chart.tgz\n", want: "formatVersion must be"},
		{name: "missing chart and helmfile", content: "format: kodinfo\nformatVersion: \"1\"\n", want: "exactly one of chart or helmfile"},
		{name: "both chart and helmfile", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  path: chart.tgz\nhelmfile:\n  path: helmfile.yaml\n", want: "cannot both be set"},
		{name: "unknown top field", content: "format: kodinfo\nformatVersion: \"1\"\nunknown: true\nchart:\n  name: demo\n  path: chart.tgz\n", want: "invalid kodinfo"},
		{name: "unknown chart field", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  path: chart.tgz\n  extra: x\n", want: "invalid kodinfo"},
		{name: "repository without version", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  repository: oci://example/charts\n", want: "chart.version is required"},
		{name: "repository and path", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  version: 1.0.0\n  repository: oci://example/charts\n  path: chart.tgz\n", want: "cannot both be set"},
		{name: "bad digest", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  version: 1.0.0\n  path: chart.tgz\n  digest: md5:abc\n", want: "chart.digest"},
		{name: "bad chart name", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: ../demo\n  path: chart.tgz\n", want: "chart.name"},
		{name: "path traversal", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  path: ../chart.tgz\n", want: "invalid path segment"},
		{name: "values traversal", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  path: chart.tgz\nvalues:\n  - path: ../values.yaml\n", want: "invalid path segment"},
		{name: "helmfile top-level hints", content: "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\nhints:\n  - path: hints.yaml\n", want: "does not support top-level hints"},
		{name: "duplicate chartKodinfos", content: "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\n  chartKodinfos:\n    - a.kodinfo\n    - a.kodinfo\n", want: "duplicates"},
		{name: "http chartKodinfo", content: "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\n  chartKodinfos:\n    - http://example.test/a.kodinfo\n", want: "https://"},
		{name: "non-kodinfo chartKodinfo", content: "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\n  chartKodinfos:\n    - a.yaml\n", want: "must end with .kodinfo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseKodinfo([]byte(tc.content)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ParseKodinfo error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateKodinfoRelativePath(t *testing.T) {
	for _, ok := range []string{"values.yaml", "dir/values.yaml", "./dir/values.yaml"} {
		if err := ValidateKodinfoRelativePath(ok); err != nil {
			t.Fatalf("expected path %q to be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/abs.yaml", "../x.yaml", "a/../b.yaml", "a//b.yaml", "a\\b.yaml", "https://x/y.yaml", "a/./b.yaml", "./"} {
		if err := ValidateKodinfoRelativePath(bad); err == nil {
			t.Fatalf("expected path %q to be rejected", bad)
		}
	}
}

func TestParseGitHubKodinfoReference(t *testing.T) {
	raw, err := ParseGitHubKodinfoReference("github.com/acme/charts@v1.2.3/kodinfo/app.kodinfo")
	if err != nil {
		t.Fatalf("ParseGitHubKodinfoReference failed: %v", err)
	}
	if raw != "https://raw.githubusercontent.com/acme/charts/v1.2.3/kodinfo/app.kodinfo" {
		t.Fatalf("raw URL = %q", raw)
	}
	raw, err = ParseGitHubKodinfoReference("github.com/acme/charts/kodinfo/app.kodinfo")
	if err != nil || raw != "https://raw.githubusercontent.com/acme/charts/main/kodinfo/app.kodinfo" {
		t.Fatalf("default ref raw URL = %q, err=%v", raw, err)
	}
	for _, bad := range []string{
		"github.com/acme",
		"github.com/acme/charts",
		"github.com/acme/charts@main",
		"github.com/acme/charts@main/file.yaml",
		"github.com/acme/charts@main/../app.kodinfo",
		"gitlab.com/acme/charts/main/app.kodinfo",
		"github.com/acme/charts@bad ref/kodinfo/app.kodinfo",
	} {
		if _, err := ParseGitHubKodinfoReference(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestClassifyKodinfoReference(t *testing.T) {
	cases := []struct {
		ref  string
		want KodinfoRefKind
	}{
		{"app.kodinfo", KodinfoRefLocal},
		{"./dir/app.kodinfo", KodinfoRefLocal},
		{"https://example.test/app.kodinfo", KodinfoRefHTTPS},
		{"github.com/acme/charts/kodinfo/app.kodinfo", KodinfoRefGitHub},
	}
	for _, tc := range cases {
		got, err := ClassifyKodinfoReference(tc.ref)
		if err != nil || got != tc.want {
			t.Fatalf("ClassifyKodinfoReference(%q) = %v, %v; want %v", tc.ref, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "http://example.test/app.kodinfo", "https://example.test/app.yaml", "https://user:pass@example.test/app.kodinfo", "https://example.test/app.kodinfo?x=1", "local.yaml"} {
		if _, err := ClassifyKodinfoReference(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadKodinfoLocalChartAndHelmfileComposition(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "chart", "Chart.yaml"), "apiVersion: v2\nname: app\nversion: 1.0.0\n")
	writeTestFile(t, filepath.Join(root, "values.yaml"), "image:\n  tag: 1.0.0\n")
	writeTestFile(t, filepath.Join(root, "kod-hints.yaml"), "images: []\n")
	chartKodinfo := filepath.Join(root, "chart.kodinfo")
	writeTestFile(t, chartKodinfo, `format: kodinfo
formatVersion: "1"
chart:
  name: app
  version: 1.0.0
  path: ./chart
hints:
  - path: kod-hints.yaml
values:
  - path: values.yaml
`)
	loaded, err := LoadKodinfoInput(chartKodinfo)
	if err != nil {
		t.Fatalf("LoadKodinfoInput chart failed: %v", err)
	}
	if loaded.ChartPath != filepath.Join(root, "chart") || len(loaded.HintPaths) != 1 || len(loaded.ValuePaths) != 1 || loaded.HintPaths[0] != filepath.Join(root, "kod-hints.yaml") || loaded.ValuePaths[0] != filepath.Join(root, "values.yaml") {
		t.Fatalf("unexpected loaded chart kodinfo: %#v", loaded)
	}

	writeTestFile(t, filepath.Join(root, "helmfile.yaml"), "releases: []\n")
	writeTestFile(t, filepath.Join(root, "state.yaml"), "foo: bar\n")
	helmfileKodinfo := filepath.Join(root, "helmfile.kodinfo")
	writeTestFile(t, helmfileKodinfo, `format: kodinfo
formatVersion: "1"
helmfile:
  path: helmfile.yaml
  chartKodinfos:
    - ./chart.kodinfo
values:
  - path: state.yaml
`)
	hfLoaded, err := LoadKodinfoInput(helmfileKodinfo)
	if err != nil {
		t.Fatalf("LoadKodinfoInput helmfile failed: %v", err)
	}
	if hfLoaded.HelmfilePath != filepath.Join(root, "helmfile.yaml") || len(hfLoaded.ChartKodinfos) != 1 || len(hfLoaded.ValuePaths) != 1 {
		t.Fatalf("unexpected loaded helmfile kodinfo: %#v", hfLoaded)
	}
	child := hfLoaded.ChartKodinfos[0]
	if child.Doc.Chart == nil || child.Doc.Chart.Name != "app" || len(child.HintPaths) != 1 || len(child.ValuePaths) != 1 {
		t.Fatalf("unexpected child chart kodinfo: %#v", child)
	}
}

func TestLoadKodinfoLocalRejectsMissingTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.yaml")
	writeTestFile(t, outside, "secret: true\n")
	writeTestFile(t, filepath.Join(root, "chart", "Chart.yaml"), "apiVersion: v2\nname: app\nversion: 1.0.0\n")
	writeTestFile(t, filepath.Join(root, "values.yaml"), "a: b\n")
	if err := os.Symlink(outside, filepath.Join(root, "link.yaml")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{name: "missing values", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./chart\nvalues:\n  - path: missing.yaml\n", want: "could not be read"},
		{name: "symlink escape", content: "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./chart\nvalues:\n  - path: link.yaml\n", want: "symbolic link"},
		{name: "non chart kodinfo reference", content: "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: values.yaml\n  chartKodinfos:\n    - other.kodinfo\n", want: "could not be read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, strings.ReplaceAll(tc.name, " ", "-")+".kodinfo")
			writeTestFile(t, path, tc.content)
			if _, err := LoadKodinfoInput(path); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadKodinfoInput error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func httpResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestLoadKodinfoHTTPSAndGitHub(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })

	mux := http.NewServeMux()
	mux.HandleFunc("/meta/app.kodinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `format: kodinfo
formatVersion: "1"
chart:
  name: app
  version: 1.0.0
  repository: oci://ghcr.io/example/charts/app
values:
  - path: values.yaml
hints:
  - path: hints/kod-hints.yaml
`)
	})
	mux.HandleFunc("/meta/values.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "image:\n  tag: 1.0.0\n") })
	mux.HandleFunc("/meta/hints/kod-hints.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "images: []\n") })
	mux.HandleFunc("/meta/helmfile.kodinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `format: kodinfo
formatVersion: "1"
helmfile:
  path: helmfile.yaml
  chartKodinfos:
    - ./charts/app.kodinfo
`)
	})
	mux.HandleFunc("/meta/helmfile.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "releases: []\n") })
	mux.HandleFunc("/meta/charts/app.kodinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `format: kodinfo
formatVersion: "1"
chart:
  name: app
  version: 1.0.0
  path: ./app.tgz
values:
  - path: values.yaml
`)
	})
	mux.HandleFunc("/meta/charts/values.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "child: true\n") })
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	kodinfoHTTPClient = &http.Client{Transport: server.Client().Transport, CheckRedirect: kodinfoCheckRedirect}

	loaded, err := LoadKodinfoInput(server.URL + "/meta/app.kodinfo")
	if err != nil {
		t.Fatalf("LoadKodinfoInput https failed: %v", err)
	}
	defer func() {
		for _, dir := range loaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if len(loaded.TempDirs) != 1 || len(loaded.ValuePaths) != 1 || len(loaded.HintPaths) != 1 {
		t.Fatalf("unexpected https loaded kodinfo: %#v", loaded)
	}
	valuesData, err := os.ReadFile(loaded.ValuePaths[0])
	if err != nil || string(valuesData) != "image:\n  tag: 1.0.0\n" {
		t.Fatalf("downloaded values = %q, %v", valuesData, err)
	}

	hfLoaded, err := LoadKodinfoInput(server.URL + "/meta/helmfile.kodinfo")
	if err != nil {
		t.Fatalf("LoadKodinfoInput https helmfile failed: %v", err)
	}
	defer func() {
		for _, dir := range hfLoaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if len(hfLoaded.ChartKodinfos) != 1 || hfLoaded.ChartKodinfos[0].ValuePaths == nil || len(hfLoaded.ChartKodinfos[0].ValuePaths) != 1 {
		t.Fatalf("unexpected https helmfile composition: %#v", hfLoaded.ChartKodinfos)
	}
	if _, err := os.Stat(hfLoaded.ChartPath); !os.IsNotExist(err) {
		t.Fatalf("remote helmfile chart child unexpectedly has chart path: %q", hfLoaded.ChartPath)
	}

	// GitHub reference is translated to raw.githubusercontent.com HTTPS.
	seen := []string{}
	kodinfoHTTPClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			seen = append(seen, req.URL.String())
			switch req.URL.String() {
			case "https://raw.githubusercontent.com/acme/charts/main/kodinfo/app.kodinfo":
				return httpResponse(200, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  repository: oci://ghcr.io/example/charts/app\nvalues:\n  - path: values.yaml\n"), nil
			case "https://raw.githubusercontent.com/acme/charts/main/kodinfo/values.yaml":
				return httpResponse(200, "image:\n  tag: 2.0.0\n"), nil
			default:
				return httpResponse(404, "not found"), nil
			}
		}),
		CheckRedirect: kodinfoCheckRedirect,
	}
	ghLoaded, err := LoadKodinfoInput("github.com/acme/charts@main/kodinfo/app.kodinfo")
	if err != nil {
		t.Fatalf("LoadKodinfoInput github failed: %v", err)
	}
	defer func() {
		for _, dir := range ghLoaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if len(seen) != 2 || seen[0] != "https://raw.githubusercontent.com/acme/charts/main/kodinfo/app.kodinfo" || seen[1] != "https://raw.githubusercontent.com/acme/charts/main/kodinfo/values.yaml" {
		t.Fatalf("unexpected GitHub fetch URLs: %#v", seen)
	}
	if data, err := os.ReadFile(ghLoaded.ValuePaths[0]); err != nil || string(data) != "image:\n  tag: 2.0.0\n" {
		t.Fatalf("github values = %q, %v", data, err)
	}
}

func TestLoadKodinfoHTTPSRejectsErrorsAndLimits(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })
	kodinfoHTTPClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/notfound.kodinfo":
				return httpResponse(404, "missing"), nil
			case "/oversize.kodinfo":
				return httpResponse(200, strings.Repeat("a", MaxKodinfoSize+1)), nil
			default:
				return httpResponse(404, "missing"), nil
			}
		}),
		CheckRedirect: kodinfoCheckRedirect,
	}
	if _, err := LoadKodinfoInput("https://example.test/notfound.kodinfo"); err == nil || !strings.Contains(err.Error(), "unexpected HTTP status 404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
	if _, err := LoadKodinfoInput("https://example.test/oversize.kodinfo"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestLoadKodinfoLocalRejectsOversizedFile(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "chart", "Chart.yaml"), "apiVersion: v2\nname: app\nversion: 1.0.0\n")
	big := strings.Repeat("a", MaxKodinfoFileSize+1)
	writeTestFile(t, filepath.Join(root, "values.yaml"), big)
	path := filepath.Join(root, "app.kodinfo")
	writeTestFile(t, path, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./chart\nvalues:\n  - path: values.yaml\n")
	if _, err := LoadKodinfoInput(path); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected oversized values error, got %v", err)
	}
}

func TestVerifyKodinfoChartDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chart.tgz")
	content := []byte("chart-archive-bytes")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	good := "sha256:" + hex.EncodeToString(sum[:])
	if err := VerifyKodinfoChartDigest(path, good); err != nil {
		t.Fatalf("expected digest verification to pass: %v", err)
	}
	bad := "sha256:" + strings.Repeat("0", 64)
	if err := VerifyKodinfoChartDigest(path, bad); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected digest mismatch error, got %v", err)
	}
	if err := VerifyKodinfoChartDigest(path, ""); err != nil {
		t.Fatalf("empty digest should be skipped: %v", err)
	}
}

func TestParseKodinfoNormalisesRepositoryScheme(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"OCI://ghcr.io/example/charts/app", "oci://ghcr.io/example/charts/app"},
		{"HTTPS://charts.example.org/app", "https://charts.example.org/app"},
	} {
		doc := "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  repository: " + tc.in + "\n"
		parsed, err := ParseKodinfo([]byte(doc))
		if err != nil {
			t.Fatalf("ParseKodinfo(%q) failed: %v", tc.in, err)
		}
		if parsed.Chart.Repository != tc.want {
			t.Fatalf("repository = %q, want %q", parsed.Chart.Repository, tc.want)
		}
	}
}

func TestLoadKodinfoRemoteRelativeChartKodinfosSeparateBundles(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })
	mux := http.NewServeMux()
	mux.HandleFunc("/meta/helmfile.kodinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `format: kodinfo
formatVersion: "1"
helmfile:
  path: helmfile.yaml
  chartKodinfos:
    - ./charts/a/a.kodinfo
    - ./charts/b/b.kodinfo
`)
	})
	mux.HandleFunc("/meta/helmfile.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "releases: []\n") })
	for _, name := range []string{"a", "b"} {
		n := name
		mux.HandleFunc("/meta/charts/"+n+"/"+n+".kodinfo", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `format: kodinfo
formatVersion: "1"
chart:
  name: `+n+`
  version: 1.0.0
  path: ./`+n+`.tgz
values:
  - path: values.yaml
hints:
  - path: hints.yaml
`)
		})
		mux.HandleFunc("/meta/charts/"+n+"/values.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "chart: "+n+"\n") })
		mux.HandleFunc("/meta/charts/"+n+"/hints.yaml", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hints: "+n+"\n") })
	}
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	kodinfoHTTPClient = &http.Client{Transport: server.Client().Transport, CheckRedirect: kodinfoCheckRedirect}

	loaded, err := LoadKodinfoInput(server.URL + "/meta/helmfile.kodinfo")
	if err != nil {
		t.Fatalf("LoadKodinfoInput failed: %v", err)
	}
	defer func() {
		for _, dir := range loaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if len(loaded.ChartKodinfos) != 2 {
		t.Fatalf("expected two child chart kodinfos, got %d", len(loaded.ChartKodinfos))
	}
	seenValues := map[string]bool{}
	seenHints := map[string]bool{}
	for idx, want := range []string{"a", "b"} {
		child := loaded.ChartKodinfos[idx]
		if len(child.ValuePaths) != 1 || len(child.HintPaths) != 1 {
			t.Fatalf("child %d paths = %#v / %#v", idx, child.ValuePaths, child.HintPaths)
		}
		if seenValues[child.ValuePaths[0]] || seenHints[child.HintPaths[0]] {
			t.Fatalf("child %d reused another child's file path: %q %q", idx, child.ValuePaths[0], child.HintPaths[0])
		}
		seenValues[child.ValuePaths[0]] = true
		seenHints[child.HintPaths[0]] = true
		valuesData, err := os.ReadFile(child.ValuePaths[0])
		if err != nil || string(valuesData) != "chart: "+want+"\n" {
			t.Fatalf("child %d values = %q, %v", idx, valuesData, err)
		}
		hintsData, err := os.ReadFile(child.HintPaths[0])
		if err != nil || string(hintsData) != "hints: "+want+"\n" {
			t.Fatalf("child %d hints = %q, %v", idx, hintsData, err)
		}
	}
}

func TestLoadKodinfoLocalCleansTempDirsOnChildFailure(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })
	tempRoot := t.TempDir()
	t.Setenv("TMPDIR", tempRoot)
	kodinfoHTTPClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/child.kodinfo" {
				return httpResponse(200, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: child\n  version: 1.0.0\n  repository: oci://ghcr.io/example/charts/child\nvalues:\n  - path: missing.yaml\n"), nil
			}
			return httpResponse(404, "missing"), nil
		}),
		CheckRedirect: kodinfoCheckRedirect,
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "helmfile.yaml"), "releases: []\n")
	localKodinfo := filepath.Join(root, "helmfile.kodinfo")
	writeTestFile(t, localKodinfo, "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\n  chartKodinfos:\n    - https://example.test/child.kodinfo\n")
	if _, err := LoadKodinfoInput(localKodinfo); err == nil || !strings.Contains(err.Error(), "unexpected HTTP status 404") {
		t.Fatalf("expected child values fetch failure, got %v", err)
	}
	entries, err := os.ReadDir(tempRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("temporary kodinfo bundle was not cleaned up on error: %v", names)
	}
}
