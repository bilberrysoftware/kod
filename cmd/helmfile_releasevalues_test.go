/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

const fakeS03Skopeo = `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "inspect" ]; then
  printf '%s\n' '{"Name":"istio/proxyv2","Digest":"sha256:1111111111111111111111111111111111111111111111111111111111111111","RepoTags":["1.32.2","v2.36.1"],"Architecture":"amd64","Os":"linux"}'
  exit 0
fi
if [ "$1" = "copy" ]; then
  for arg in "$@"; do
    case "$arg" in
      docker-archive:*) dest="${arg#docker-archive:}" ;;
    esac
  done
  if [ -n "$dest" ]; then
    mkdir -p "$(dirname "$dest")"
    printf 'fake archive\n' > "$dest"
  fi
  exit 0
fi
exit 0
`

func TestPackageHelmfileUsesReleaseValuesForDetection(t *testing.T) {
	binDir := t.TempDir()
	installFakeCommand(t, binDir, "skopeo", fakeS03Skopeo)
	installFakeCommand(t, binDir, "helmfile", fakeHelmfileCLI)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	t.Setenv("HELMFILE_LOG", filepath.Join(t.TempDir(), "helmfile.log"))
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	root := t.TempDir()
	chartDir := filepath.Join(root, "gateway")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: gateway\nversion: 1.32.2\nappVersion: 1.32.2\ntype: application\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("service:\n  type: LoadBalancer\nlabels:\n  app: gateway-default\n  istio: gateway-default\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	valuesFiles := map[string]string{
		"egress.yaml": "global:\n  hub: docker.io/istio\n  tag: 1.32.2\n  proxy:\n    image: proxyv2\nservice:\n  type: ClusterIP\nlabels:\n  app: egress-gateway\n  istio: egressgateway\n",
		"admin.yaml":  "service:\n  type: LoadBalancer\nlabels:\n  app: admin-ingress-gateway\n  istio: admin-ingressgateway\n",
		"app.yaml":    "service:\n  type: LoadBalancer\nlabels:\n  app: app-ingress-gateway\n  istio: app-ingressgateway\n",
	}
	for name, content := range valuesFiles {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	helmfile := `releases:
  - name: egress
    namespace: egress-system
    createNamespace: true
    chart: ./gateway
    version: 1.32.2
    values:
      - ./egress.yaml
  - name: admin
    namespace: admin-system
    createNamespace: true
    chart: ./gateway
    version: 1.32.2
    values:
      - ./admin.yaml
  - name: app
    namespace: app-system
    createNamespace: true
    chart: ./gateway
    version: 1.32.2
    values:
      - ./app.yaml
`
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	if err := os.WriteFile(helmfilePath, []byte(helmfile), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfile failed: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(result.PackagePath) })
	if len(result.Releases) != 3 || len(result.Charts) != 1 {
		t.Fatalf("expected three releases of one shared chart, got releases=%d charts=%d", len(result.Releases), len(result.Charts))
	}
	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatalf("unpack package: %v", err)
	}
	pkgBytes, err := os.ReadFile(filepath.Join(tmpFolder, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pkg := types.Package{}
	if err := yaml.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatal(err)
	}
	foundProxy := false
	for _, container := range pkg.Containers {
		if container.Registry == "docker.io" && container.Repository == "istio/proxyv2" && container.Tag == "1.32.2" && strings.HasPrefix(container.Digest, "sha256:") {
			foundProxy = true
		}
	}
	if !foundProxy {
		t.Fatalf("gateway proxy image from release values was not packaged: %#v", pkg.Containers)
	}
	hintsBytes, err := os.ReadFile(filepath.Join(tmpFolder, "charts", result.Charts[0].Key+"-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hints := types.HintsFile{}
	if err := yaml.Unmarshal(hintsBytes, &hints); err != nil {
		t.Fatal(err)
	}
	if len(hints.Images) != 1 || hints.Images[0].ParentPath != "global.proxy" || hints.Images[0].RepositoryPath != "image" {
		t.Fatalf("unexpected gateway hints from release values: %#v", hints.Images)
	}
}
