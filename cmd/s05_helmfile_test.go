/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
)

func TestHelmfileSelectorAndEnvironmentValidation(t *testing.T) {
	if err := validateHelmfileSelectors([]string{"tier=front", "name!=bad", "a=1,b=2"}); err != nil {
		t.Fatalf("valid selectors rejected: %v", err)
	}
	for _, bad := range [][]string{{""}, {" tier=front"}, {"tier=front "}, {"tier=front\t"}} {
		if err := validateHelmfileSelectors(bad); err == nil {
			t.Fatalf("expected invalid selector %#v to fail", bad)
		}
	}
	if err := validateHelmfileEnvironment("default"); err != nil {
		t.Fatalf("valid environment rejected: %v", err)
	}
	for _, bad := range []string{"", "a b", "../x", "env/name", "env\t"} {
		if err := validateHelmfileEnvironment(bad); err == nil {
			t.Fatalf("expected invalid environment %q to fail", bad)
		}
	}
	h1 := helmfileSelectorHash([]string{"tier=front", "name=app"})
	h2 := helmfileSelectorHash([]string{"tier=front", "name=app"})
	h3 := helmfileSelectorHash([]string{"name=app", "tier=front"})
	if len(h1) != 8 || h1 != h2 || h1 == h3 {
		t.Fatalf("unexpected selector hashes: %q %q %q", h1, h2, h3)
	}
}

func TestHelmfileNeedsResolutionDetectsV1Features(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	staticPath := write("static.yaml", "releases:\n  - name: demo\n    chart: ./chart\n")
	if needs, err := helmfileNeedsResolution(staticPath, helmfilePackageOptions{}); err != nil || needs {
		t.Fatalf("static helmfile: needs=%v err=%v", needs, err)
	}
	if needs, err := helmfileNeedsResolution(staticPath, helmfilePackageOptions{Selector: []string{"tier=front"}}); err != nil || !needs {
		t.Fatalf("selector should require resolution: needs=%v err=%v", needs, err)
	}
	for name, content := range map[string]string{
		"bases.yaml":        "bases:\n  - base.yaml\nreleases:\n  - name: demo\n    chart: ./chart\n",
		"environments.yaml": "environments:\n  default: {}\n---\nreleases:\n  - name: demo\n    chart: ./chart\n",
		"templates.yaml":    "templates:\n  t:\n    chart: ./chart\nreleases:\n  - name: demo\n    chart: ./chart\n",
		"sub.yaml":          "helmfiles:\n  - sub/helmfile.yaml\n",
		"inherit.yaml":      "releases:\n  - name: demo\n    inherit:\n      - template: t\n    chart: ./chart\n",
	} {
		path := write(name, content)
		if needs, err := helmfileNeedsResolution(path, helmfilePackageOptions{}); err != nil || !needs {
			t.Fatalf("%s: needs=%v err=%v", name, needs, err)
		}
	}
	gotmplPath := write("state.yaml.gotmpl", "releases:\n  - name: demo-{{ .Environment.Name }}\n    chart: ./chart\n")
	if needs, err := helmfileNeedsResolution(gotmplPath, helmfilePackageOptions{}); err != nil || !needs {
		t.Fatalf("gotmpl should require resolution: needs=%v err=%v", needs, err)
	}
	wrongExt := write("wrong.yaml", "releases:\n  - name: demo-{{ .Environment.Name }}\n    chart: ./chart\n")
	if _, err := helmfileNeedsResolution(wrongExt, helmfilePackageOptions{}); err == nil || !strings.Contains(err.Error(), ".gotmpl") {
		t.Fatalf("expected template-extension error, got %v", err)
	}
	hooks := write("hooks.yaml", "hooks:\n  - events: [prepare]\n    command: echo\nreleases:\n  - name: demo\n    chart: ./chart\n")
	if _, err := helmfileNeedsResolution(hooks, helmfilePackageOptions{}); err == nil || !strings.Contains(err.Error(), "hooks") {
		t.Fatalf("expected hooks rejection, got %v", err)
	}
}

func TestHelmfileSourceSecurityRejections(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// Valid local files.
	chart := filepath.Join(root, "chart")
	if err := os.MkdirAll(chart, 0o755); err != nil {
		t.Fatal(err)
	}
	write("chart/Chart.yaml", "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	valid := write("valid.yaml.gotmpl", "releases:\n  - name: demo-{{ .Environment.Name }}\n    chart: ./chart\n")
	if err := scanHelmfileSource(root, valid, map[string]bool{}, 0); err != nil {
		t.Fatalf("valid gotmpl rejected: %v", err)
	}
	for name, content := range map[string]string{
		"remote-base.yaml":       "bases:\n  - https://example.com/base.yaml\nreleases:\n  - name: demo\n    chart: ./chart\n",
		"remote-sub.yaml":        "helmfiles:\n  - git::https://example.com/repo//helmfile.yaml\n",
		"hooks.yaml":             "hooks:\n  - events: [prepare]\n    command: echo\nreleases:\n  - name: demo\n    chart: ./chart\n",
		"escape-sub.yaml":        "helmfiles:\n  - ../outside.yaml\n",
		"glob-sub.yaml":          "helmfiles:\n  - apps/*/helmfile.yaml\n",
		"sub-selectors.yaml":     "helmfiles:\n  - path: sub/helmfile.yaml\n    selectors:\n      - app=a\n",
		"sub-remote-values.yaml": "helmfiles:\n  - path: sub/helmfile.yaml\n    values:\n      - https://example.com/values.yaml\n",
		"sub-escape-values.yaml": "helmfiles:\n  - path: sub/helmfile.yaml\n    values:\n      - ../values.yaml\n",
	} {
		path := write(name, content)
		if err := scanHelmfileSource(root, path, map[string]bool{}, 0); err == nil {
			t.Fatalf("expected %s to be rejected", name)
		}
	}
	for name, content := range map[string]string{
		"exec.gotmpl":        "releases:\n  - name: demo\n    chart: {{ exec \"echo\" \"./chart\" }}\n",
		"env.gotmpl":         "releases:\n  - name: demo\n    chart: {{ env \"HOME\" }}/chart\n",
		"requiredEnv.gotmpl": "releases:\n  - name: demo\n    chart: ./chart\n    values:\n      - image: {{ requiredEnv \"SECRET\" }}\n",
	} {
		path := write(name, content)
		if err := scanHelmfileSource(root, path, map[string]bool{}, 0); err == nil || !strings.Contains(err.Error(), "forbidden template function") {
			t.Fatalf("%s: expected forbidden template function error, got %v", name, err)
		}
	}
}

func TestParseHelmfileBuildOutputResolvesReleasesAndValues(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "chart"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(filepath.Join(root, "chart", "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	writeFile(filepath.Join(root, "root.yaml"), "releases:\n  - name: root\n    chart: ./chart\n")
	subPath := filepath.Join(root, "sub", "helmfile.yaml")
	writeFile(subPath, "releases:\n  - name: sub\n    chart: ../chart\n")
	output := "---\n#  Source: " + subPath + "\nfilepath: helmfile.yaml\nreleases:\n  - chart: ../chart\n    name: sub\n    namespace: subns\n    needs:\n      - subns/other\n    condition: sub.enabled\n    labels: {tier: back}\n    values:\n      - env: prod\n---\n#  Source: " + filepath.Join(root, "root.yaml") + "\nfilepath: root.yaml\nreleases:\n  - chart: ./chart\n    name: root\n    namespace: rootns\n    installed: true\n    values:\n      - inline: true\n"
	resolved, err := parseHelmfileBuildOutput([]byte(output), root, helmfilePackageOptions{Environment: "prod", EnvironmentSet: true})
	if err != nil {
		t.Fatalf("parseHelmfileBuildOutput failed: %v", err)
	}
	if len(resolved.Input.Releases) != 2 {
		t.Fatalf("expected 2 releases, got %#v", resolved.Input.Releases)
	}
	if resolved.Input.Releases[0].Chart != filepath.Join(root, "chart") || resolved.Input.Releases[1].Chart != filepath.Join(root, "chart") {
		t.Fatalf("chart paths not resolved relative to source dirs: %#v", resolved.Input.Releases)
	}
	if resolved.Environment != "prod" || len(resolved.SourceFiles) != 2 {
		t.Fatalf("unexpected resolved metadata: %#v", resolved)
	}
	if !strings.Contains(string(resolved.FlattenedState), "needs:") || !strings.Contains(string(resolved.FlattenedState), "tier: back") {
		t.Fatalf("flattened state lost release extras:\n%s", resolved.FlattenedState)
	}
	if len(resolved.Input.Releases[0].Values) != 1 {
		t.Fatalf("resolved values missing: %#v", resolved.Input.Releases[0].Values)
	}
}

func TestPackageHelmfileSelectorWithRealHelmfile(t *testing.T) {
	realHelmfile, err := exec.LookPath("helmfile")
	if err != nil {
		t.Skip("real helmfile CLI not available; skipping real Helmfile selector packaging test")
	}
	requireOpenSSL(t)
	binDir := t.TempDir()
	if err := os.Symlink(realHelmfile, filepath.Join(binDir, "helmfile")); err != nil {
		t.Fatal(err)
	}
	if realHelm, helmErr := exec.LookPath("helm"); helmErr == nil {
		if err := os.Symlink(realHelm, filepath.Join(binDir, "helm")); err != nil {
			t.Fatal(err)
		}
	}
	installFakeCommand(t, binDir, "skopeo", fakeHelmfileSkopeo)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	if err := internal.CheckHelmfileVersion(); err != nil {
		t.Skipf("real helmfile version is below S05 minimum: %v", err)
	}
	root := t.TempDir()
	writeHelmfileTestChart(t, root, "chart", "1.0.0")
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	content := `releases:
  - name: front
    namespace: frontns
    chart: ./chart
    labels:
      tier: front
  - name: back
    namespace: backns
    chart: ./chart
    labels:
      tier: back
`
	if err := os.WriteFile(helmfilePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := packageHelmfileWithSigningOptions(helmfilePath, nil, nil, "linux", "amd64", nil, false, "", nil, nil, helmfilePackageOptions{Selector: []string{"tier=front"}})
	if err != nil {
		t.Fatalf("packageHelmfileWithSigningOptions selector failed: %v", err)
	}
	if !strings.Contains(filepath.Base(result.PackagePath), "-sel-"+helmfileSelectorHash([]string{"tier=front"})) {
		t.Fatalf("package filename lacks selector suffix: %s", result.PackagePath)
	}
	if len(result.Releases) != 1 || result.Releases[0].Name != "front" {
		t.Fatalf("selector did not filter releases: %#v", result.Releases)
	}
	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpFolder)
	meta, _, err := loadPackageAndHints(tmpFolder)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Helmfile == nil || len(meta.Helmfile.Selectors) != 1 || meta.Helmfile.Selectors[0] != "tier=front" || len(meta.Deploy.List) != 1 || meta.Deploy.List[0].Name != "front" {
		t.Fatalf("unexpected resolved Helmfile package metadata: %#v", meta)
	}
	resolvedState, err := os.ReadFile(filepath.Join(tmpFolder, meta.Helmfile.File))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resolvedState), "name: front") || strings.Contains(string(resolvedState), "name: back") {
		t.Fatalf("resolved state was not filtered to selected release:\n%s", resolvedState)
	}
	statePath, err := writeOfflineHelmfile(tmpFolder, meta, map[string]string{})
	if err != nil {
		t.Fatalf("writeOfflineHelmfile on resolved package failed: %v", err)
	}
	offlineState, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(offlineState), "name: front") || strings.Contains(string(offlineState), "charts/chart-1.0.0") == false {
		t.Fatalf("unexpected offline state from resolved package:\n%s", offlineState)
	}
}

func TestResolveHelmfileRealFixturesWithRealHelmfile(t *testing.T) {
	realHelmfile, err := exec.LookPath("helmfile")
	if err != nil {
		t.Skip("real helmfile CLI not available; skipping real Helmfile fixture resolution test")
	}
	binDir := t.TempDir()
	if err := os.Symlink(realHelmfile, filepath.Join(binDir, "helmfile")); err != nil {
		t.Fatal(err)
	}
	if realHelm, helmErr := exec.LookPath("helm"); helmErr == nil {
		if err := os.Symlink(realHelm, filepath.Join(binDir, "helm")); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	if err := internal.CheckHelmfileVersion(); err != nil {
		t.Skipf("real helmfile version is below S05 minimum: %v", err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "chart"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("chart/Chart.yaml", "apiVersion: v2\nname: chart\nversion: 1.0.0\n")
	write("chart/values.yaml", "image:\n  repository: example/app\n  tag: 1.0.0\n")
	write("state.yaml.gotmpl", `environments:
  default:
    values:
      - env: default
  prod:
    values:
      - env: prod
---
templates:
  common:
    namespace: templns
    chart: ./chart
releases:
  - name: app-{{ .Environment.Name }}
    inherit:
      - template: common
    values:
      - env: {{ .Values.env }}
`)
	resolved, err := resolveHelmfileForPackaging(filepath.Join(root, "state.yaml.gotmpl"), helmfilePackageOptions{Environment: "prod", EnvironmentSet: true}, nil)
	if err != nil {
		t.Fatalf("resolve gotmpl/env/template failed: %v", err)
	}
	if len(resolved.Input.Releases) != 1 {
		t.Fatalf("unexpected resolved releases: %#v", resolved.Input.Releases)
	}
	rel := resolved.Input.Releases[0]
	if rel.Name != "app-prod" || rel.Namespace != "templns" || rel.Chart != filepath.Join(root, "chart") || len(rel.Values) != 1 {
		t.Fatalf("unexpected gotmpl resolved release: %#v", rel)
	}
	write("root-sub.yaml", "helmfiles:\n  - path: sub/helmfile.yaml\n")
	write("sub/helmfile.yaml", "releases:\n  - name: subapp\n    namespace: subns\n    chart: ../chart\n")
	subResolved, err := resolveHelmfileForPackaging(filepath.Join(root, "root-sub.yaml"), helmfilePackageOptions{}, nil)
	if err != nil {
		t.Fatalf("resolve sub-Helmfile failed: %v", err)
	}
	if len(subResolved.Input.Releases) != 1 {
		t.Fatalf("unexpected sub-Helmfile releases: %#v", subResolved.Input.Releases)
	}
	if subResolved.Input.Releases[0].Chart != filepath.Join(root, "chart") {
		t.Fatalf("sub-Helmfile chart path not resolved relative to its source dir: %#v", subResolved.Input.Releases[0])
	}
	if len(subResolved.SourceFiles) < 2 {
		t.Fatalf("expected source Helmfile files to be preserved: %#v", subResolved.SourceFiles)
	}
}
