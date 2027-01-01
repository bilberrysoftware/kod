//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kod/types"

	"gopkg.in/yaml.v3"
)

var realBaselineCharts = []baselineChartCase{
	{
		name:           "kube-prometheus-stack",
		fixtureVersion: "84.4.0",
		fullImages: []types.ContainerImage{
			img("docker.io", "bats/bats", "1.13.0"),
			img("docker.io", "curlimages/curl", "8.20.0"),
			img("docker.io", "grafana/grafana", "13.0.1"),
			img("docker.io", "grafana/grafana-image-renderer", "latest"),
			img("docker.io", "library/busybox", "1.37.0"),
			img("ghcr.io", "jkroepke/kube-webhook-certgen", "1.8.2"),
			img("ghcr.io", "prometheus-community/windows-exporter", "0.31.6"),
			img("quay.io", "brancz/kube-rbac-proxy", "v0.21.2"),
			img("quay.io", "brancz/kube-rbac-proxy", "v0.22.0"),
			img("quay.io", "kiwigrid/k8s-sidecar", "2.7.1"),
			img("quay.io", "prometheus-operator/admission-webhook", "v0.90.1"),
			img("quay.io", "prometheus-operator/prometheus-config-reloader", "v0.90.1"),
			img("quay.io", "prometheus-operator/prometheus-operator", "v0.90.1"),
			img("quay.io", "prometheus/alertmanager", "v0.32.0"),
			img("quay.io", "prometheus/busybox", "latest"),
			img("quay.io", "prometheus/node-exporter", "1.11.1"),
			img("quay.io", "prometheus/prometheus", "v3.11.3"),
			img("quay.io", "thanos/thanos", "v0.41.0"),
			img("registry.k8s.io", "kube-state-metrics/kube-state-metrics", "2.18.0"),
		},
		hintCount:     20,
		option1Images: nil,
		option2Images: []types.ContainerImage{
			img("ghcr.io", "jkroepke/kube-webhook-certgen", "1.8.2"),
			img("quay.io", "prometheus-operator/admission-webhook", "v0.90.1"),
			img("quay.io", "prometheus-operator/prometheus-config-reloader", "v0.90.1"),
			img("quay.io", "prometheus-operator/prometheus-operator", "v0.90.1"),
			img("quay.io", "prometheus/alertmanager", "v0.32.0"),
			img("quay.io", "prometheus/prometheus", "v3.11.3"),
			img("quay.io", "thanos/thanos", "v0.41.0"),
		},
		option3Images: nil,
	},
	{
		name:           "argo-cd",
		fixtureVersion: "9.5.2",
		fullImages: []types.ContainerImage{
			img("docker.io", "koalaman/shellcheck", "v0.10.0"),
			img("ecr-public.aws.com", "docker/library/haproxy", "v3.3.7"),
			img("ecr-public.aws.com", "docker/library/redis", "8.2.3-alpine"),
			img("ghcr.io", "dexidp/dex", "v2.45.1"),
			img("ghcr.io", "oliver006/redis_exporter", "v1.82.0"),
			img("public.ecr.aws", "docker/library/haproxy", "3.0.8-alpine"),
			img("public.ecr.aws", "docker/library/redis", "8.2.1-alpine"),
			img("public.ecr.aws/docker/library", "busybox", "1.34.1"),
			img("quay.io", "argoproj/argocd", "v3.3.7"),
			img("quay.io", "argoprojlabs/argocd-extension-installer", "v1.0.0"),
		},
		hintCount:     11,
		option1Images: nil,
		option2Images: []types.ContainerImage{
			img("ecr-public.aws.com", "docker/library/haproxy", "v3.3.7"),
			img("ecr-public.aws.com", "docker/library/redis", "8.2.3-alpine"),
			img("ghcr.io", "dexidp/dex", "v2.45.1"),
			img("ghcr.io", "oliver006/redis_exporter", "v1.82.0"),
			img("quay.io", "argoproj/argocd", "v3.3.7"),
			img("quay.io", "argoprojlabs/argocd-extension-installer", "v1.0.0"),
		},
		option3Images: nil,
	},
	{
		name:           "cert-manager",
		fixtureVersion: "v1.22.0",
		fullImages: []types.ContainerImage{
			img("quay.io", "jetstack/cert-manager-acmesolver", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-cainjector", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-controller", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-startupapicheck", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-webhook", "v1.22.0"),
			img("quay.io", "jetstack/vault-issuer", "v0.2.1"),
		},
		hintCount:     6,
		option1Images: nil,
		option2Images: nil,
		option3Images: []types.ContainerImage{
			img("quay.io", "jetstack/cert-manager-acmesolver", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-cainjector", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-controller", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-startupapicheck", "v1.22.0"),
			img("quay.io", "jetstack/cert-manager-webhook", "v1.22.0"),
		},
	},
	{
		name:           "prometheus",
		fixtureVersion: "29.4.0",
		fullImages: []types.ContainerImage{
			img("quay.io", "brancz/kube-rbac-proxy", "v0.22.0"),
			img("quay.io", "prometheus-operator/prometheus-config-reloader", "v0.90.1"),
			img("quay.io", "prometheus/alertmanager", "v0.32.1"),
			img("quay.io", "prometheus/busybox", "latest"),
			img("quay.io", "prometheus/node-exporter", "1.11.1"),
			img("quay.io", "prometheus/prometheus", "v3.11.3"),
			img("quay.io", "prometheus/pushgateway", "v1.11.2"),
			img("registry.k8s.io", "kube-state-metrics/kube-state-metrics", "2.18.0"),
		},
		hintCount:     10,
		option1Images: nil,
		option2Images: []types.ContainerImage{
			img("quay.io", "prometheus-operator/prometheus-config-reloader", "v0.90.1"),
			img("quay.io", "prometheus/prometheus", "v3.11.3"),
		},
		option3Images: nil,
	},
	{
		name:           "cloudnative-pg",
		fixtureVersion: "0.28.0",
		fullImages: []types.ContainerImage{
			img("ghcr.io", "cloudnative-pg/cloudnative-pg", "1.29.0"),
		},
		hintCount: 1,
		option1Images: []types.ContainerImage{
			img("ghcr.io", "cloudnative-pg/cloudnative-pg", "1.29.0"),
		},
		option2Images: []types.ContainerImage{
			img("ghcr.io", "cloudnative-pg/cloudnative-pg", "1.29.0"),
		},
		option3Images: nil,
	},
	{
		name:           "eck-operator",
		fixtureVersion: "3.6.0",
		fullImages: []types.ContainerImage{
			img("docker.elastic.co", "eck/eck-operator", "3.6.0"),
		},
		hintCount: 1,
		option1Images: []types.ContainerImage{
			img("docker.elastic.co", "eck/eck-operator", "3.6.0"),
		},
		option2Images: []types.ContainerImage{
			img("docker.elastic.co", "eck/eck-operator", "3.6.0"),
		},
		option3Images: nil,
	},
	{
		name:           "loki",
		fixtureVersion: "7.8.0",
		fullImages: []types.ContainerImage{
			img("docker.io", "grafana/agent-operator", "v0.44.2"),
			img("docker.io", "grafana/enterprise-logs", "3.6.21"),
			img("docker.io", "grafana/loki", "3.6.11"),
			img("docker.io", "grafana/loki-canary", "3.6.21"),
			img("docker.io", "grafana/loki-helm-test", "latest"),
			img("docker.io", "grafana/rollout-operator", "v0.40.0"),
			img("docker.io", "kiwigrid/k8s-sidecar", "2.5.0"),
			img("docker.io", "library/busybox", "latest"),
			img("docker.io", "memcached", "1.6.39-alpine"),
			img("docker.io", "nginxinc/nginx-unprivileged", "1.29-alpine"),
			img("docker.io", "pgsty/mc", "RELEASE.2026-09-13T00-00-00Z"),
			img("docker.io", "pgsty/silo", "RELEASE.2026-09-03T13-18-01Z"),
			img("docker.io", "prom/memcached-exporter", "v0.15.4"),
			img("quay.io", "minio/mc", "RELEASE.2024-11-21T17-21-54Z"),
			img("quay.io", "minio/minio", "RELEASE.2024-12-18T13-15-44Z"),
			img("us-docker.pkg.dev", "grafanalabs-global/docker-enterprise-provisioner-prod/enterprise-provisioner", "latest"),
		},
		hintCount:     16,
		option1Images: nil,
		option2Images: []types.ContainerImage{
			img("docker.io", "grafana/enterprise-logs", "3.6.21"),
			img("docker.io", "grafana/loki", "3.6.11"),
			img("docker.io", "grafana/loki-canary", "3.6.21"),
			img("docker.io", "grafana/loki-helm-test", "latest"),
			img("docker.io", "kiwigrid/k8s-sidecar", "2.5.0"),
			img("docker.io", "memcached", "1.6.39-alpine"),
			img("docker.io", "nginxinc/nginx-unprivileged", "1.29-alpine"),
			img("docker.io", "pgsty/mc", "RELEASE.2026-09-13T00-00-00Z"),
			img("docker.io", "pgsty/silo", "RELEASE.2026-09-03T13-18-01Z"),
			img("docker.io", "prom/memcached-exporter", "v0.15.4"),
			img("us-docker.pkg.dev", "grafanalabs-global/docker-enterprise-provisioner-prod/enterprise-provisioner", "latest"),
		},
		option3Images: nil,
	},
	{
		name:           "postgres",
		fixtureVersion: "0.1.1",
		fullImages: []types.ContainerImage{
			img("docker.io", "postgres", "13.12"),
		},
		hintCount: 1,
		option1Images: []types.ContainerImage{
			img("docker.io", "postgres", "13.12"),
		},
		option2Images: []types.ContainerImage{
			img("docker.io", "postgres", "13.12"),
		},
		option3Images: nil,
	},
	{
		name:           "nifikop",
		fixtureVersion: "1.18.0",
		fullImages: []types.ContainerImage{
			img("ghcr.io", "konpyutaika/docker-images/nifikop", "v1.18.0-release"),
		},
		hintCount: 1,
		option1Images: []types.ContainerImage{
			img("ghcr.io", "konpyutaika/docker-images/nifikop", "v1.18.0-release"),
		},
		option2Images: []types.ContainerImage{
			img("ghcr.io", "konpyutaika/docker-images/nifikop", "v1.18.0-release"),
		},
		option3Images: nil,
	},
}

type realChartSource struct {
	kind     string // oci, repo or http
	chart    string
	location string
	version  string
	filename string
	sha256   string
}

// realChartSources pins upstream chart archive locations and SHA-256 checksums.
// Archives are downloaded into temporary directories only and are never committed.
var realChartSources = map[string]realChartSource{
	"kube-prometheus-stack": {
		kind:     "oci",
		location: "oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack",
		version:  "84.4.0",
		filename: "kube-prometheus-stack-84.4.0.tgz",
		sha256:   "87bac65f32a358eeb52bda426cff20dd2fe3f1b61babe0b35866392bdd2721dd",
	},
	"argo-cd": {
		kind:     "oci",
		location: "oci://ghcr.io/argoproj/argo-helm/argo-cd",
		version:  "9.5.2",
		filename: "argo-cd-9.5.2.tgz",
		sha256:   "6348e1ed5e7e83877a3034e9fecf5ae77570cb8913cd31ebb9f307fa87fac1cd",
	},
	"cert-manager": {
		kind:     "repo",
		chart:    "cert-manager",
		location: "https://charts.jetstack.io",
		version:  "v1.22.0",
		filename: "cert-manager-v1.22.0.tgz",
		sha256:   "32282a777ad6a5719960dc9792877520bfa209dd5344e27f642860f28bd19301",
	},
	"prometheus": {
		kind:     "oci",
		location: "oci://ghcr.io/prometheus-community/charts/prometheus",
		version:  "29.4.0",
		filename: "prometheus-29.4.0.tgz",
		sha256:   "eb7101fec532b32488fc3779f7c2ff6ea7b8982a32c95996c801bcbfd6f71317",
	},
	"cloudnative-pg": {
		kind:     "http",
		location: "https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz",
		version:  "0.28.0",
		filename: "cloudnative-pg-0.28.0.tgz",
		sha256:   "81d37894f3606df9bd91c5519053f41a79e833d28aca252ffb39294cb9cb19ae",
	},
	"eck-operator": {
		kind:     "repo",
		chart:    "eck-operator",
		location: "https://helm.elastic.co",
		version:  "3.6.0",
		filename: "eck-operator-3.6.0.tgz",
		sha256:   "2497cb4a1bea637b86a50f3e2b5812766f4b84191ba04b5c2641397f7335ce04",
	},
	"loki": {
		kind:     "repo",
		chart:    "loki",
		location: "https://grafana.github.io/helm-charts",
		version:  "7.8.0",
		filename: "loki-7.8.0.tgz",
		sha256:   "0bab0107864bf03dd4718674cf3bfb2de5875027e39427c249599e8c75a5f4c3",
	},
	"postgres": {
		kind:     "http",
		location: "https://raw.githubusercontent.com/hansehe/postgres-helm/b2bd1c2d4e2446ce6195f9ce85f7065d9cb9f575/helm/charts/postgres/postgres-0.1.1.tgz",
		version:  "0.1.1",
		filename: "postgres-0.1.1.tgz",
		sha256:   "039ff534e51c9cfa6a34a3c8ce44c064350d842cf13612bf2ad129d15b1e4293",
	},
	"nifikop": {
		kind:     "oci",
		location: "oci://ghcr.io/konpyutaika/helm-charts/nifikop",
		version:  "1.18.0",
		filename: "nifikop-1.18.0.tgz",
		sha256:   "9f37033a6c988fed526be5c9c47d493870278199360aff9a9ad306ec4ca1c6dc",
	},
}

func downloadRealChart(t *testing.T, source realChartSource, destDir string) (string, bool) {
	t.Helper()
	archivePath := filepath.Join(destDir, source.filename)
	switch source.kind {
	case "http":
		client := &http.Client{Timeout: 90 * time.Second}
		response, err := client.Get(source.location)
		if err != nil {
			t.Logf("network unavailable for %s: %v", source.location, err)
			return "", false
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Logf("archive download unavailable for %s: HTTP %d", source.location, response.StatusCode)
			return "", false
		}
		file, err := os.Create(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		_, copyErr := io.Copy(file, response.Body)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil {
			t.Fatalf("failed writing downloaded archive %s: %v %v", source.filename, copyErr, closeErr)
		}
	case "oci", "repo":
		helmPath, err := exec.LookPath("helm")
		if err != nil {
			t.Skip("helm CLI not available in PATH; skipping real-chart integration baseline")
		}
		args := []string{"pull"}
		if source.kind == "oci" {
			args = append(args, source.location, "--version", source.version, "--destination", destDir)
		} else {
			args = append(args, source.chart, "--repo", source.location, "--version", source.version, "--destination", destDir)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, helmPath, args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Logf("helm pull unavailable for %s: %v: %s", source.location, err, strings.TrimSpace(string(output)))
			return "", false
		}
	default:
		t.Fatalf("unknown real chart source kind %q", source.kind)
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("failed reading downloaded archive %s: %v", archivePath, err)
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != source.sha256 {
		t.Fatalf("archive checksum mismatch for %s: got %s want %s", source.filename, got, source.sha256)
	}
	return archivePath, true
}

func extractRealChartArchive(t *testing.T, archivePath, destDir string) string {
	t.Helper()
	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("failed opening gzip %s: %v", archivePath, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("failed reading archive %s: %v", archivePath, err)
		}
		name := filepath.Clean(header.Name)
		if name == "." || name == "" || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			t.Fatalf("unsafe archive path %q in %s", header.Name, archivePath)
		}
		target := filepath.Join(destDir, name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				t.Fatalf("failed extracting %s: %v", header.Name, err)
			}
			if err := out.Close(); err != nil {
				t.Fatal(err)
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(target)
			if err := os.Symlink(header.Linkname, target); err != nil {
				t.Fatalf("failed creating symlink %s: %v", header.Name, err)
			}
		}
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if _, err := os.Stat(filepath.Join(destDir, entry.Name(), "Chart.yaml")); err == nil {
				return filepath.Join(destDir, entry.Name())
			}
		}
	}
	t.Fatalf("no chart directory with Chart.yaml found in %s", archivePath)
	return ""
}

func loadRealChartData(t *testing.T, chartFolder string) (types.HelmChart, map[string]interface{}) {
	t.Helper()
	chartYaml, err := os.ReadFile(filepath.Join(chartFolder, "Chart.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	chartDef := types.HelmChart{}
	if err := yaml.Unmarshal(chartYaml, &chartDef); err != nil {
		t.Fatal(err)
	}
	valuesYaml, err := os.ReadFile(filepath.Join(chartFolder, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	valuesMap := map[string]interface{}{}
	if err := yaml.Unmarshal(valuesYaml, &valuesMap); err != nil {
		t.Fatal(err)
	}
	return chartDef, valuesMap
}

func TestRealChartContainerDetectionBaselineIntegration(t *testing.T) {
	for _, tc := range realBaselineCharts {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			source, ok := realChartSources[tc.name]
			if !ok {
				t.Fatalf("missing real chart source for %s", tc.name)
			}
			downloadDir := t.TempDir()
			archivePath, ok := downloadRealChart(t, source, downloadDir)
			if !ok {
				t.Skipf("skipping real chart %s because the archive is unavailable", tc.name)
			}
			extractDir := t.TempDir()
			chartFolder := extractRealChartArchive(t, archivePath, extractDir)
			t.Setenv("TMPDIR", t.TempDir())

			result := types.HelmChartProcessingResult{}
			if _, _, err := ProcessChartFolder(nil, "", true, chartFolder, true, &result); err != nil {
				t.Fatalf("failed to process real chart %s: %v", tc.name, err)
			}
			containerList := types.ContainerImageList{}
			PopulateContainerList(&containerList, &result)
			assertImageSetEqual(t, containerList.Containers, tc.fullImages, "real chart aggregate containers for "+tc.name)
			if len(result.HintsFile.Images) != tc.hintCount {
				t.Fatalf("real chart hints count for %s changed: got %d, want %d", tc.name, len(result.HintsFile.Images), tc.hintCount)
			}

			chartDef, valuesMap := loadRealChartData(t, chartFolder)
			option1Containers := []types.ContainerImage{}
			option1Hints := types.HintsFile{}
			if value, ok := valuesMap["image"]; ok {
				if imageValues, ok := value.(map[string]interface{}); ok {
					if err := FindContainerImagesByImageChildValues(chartDef, "image", &imageValues, &option1Containers, &option1Hints); err != nil {
						t.Fatalf("real chart Option 1 detection failed: %v", err)
					}
				}
			}
			assertImageSetEqual(t, option1Containers, tc.option1Images, tc.name+" real chart Option 1 top-level image")

			option2Containers := []types.ContainerImage{}
			option2Hints := types.HintsFile{}
			if err := FindContainerImagesByImageTagSearch(chartDef, "", &valuesMap, &option2Containers, &option2Hints); err != nil {
				t.Fatalf("real chart Option 2 detection failed: %v", err)
			}
			assertImageSetEqual(t, option2Containers, tc.option2Images, tc.name+" real chart Option 2 .*[iI]mage$ search")

			option3Containers := []types.ContainerImage{}
			option3Hints := types.HintsFile{}
			if err := FindContainerImagesByGlobalRegistryAndComponentName(chartDef, "", &valuesMap, &option3Containers, &option3Hints); err != nil {
				t.Fatalf("real chart Option 3 detection failed: %v", err)
			}
			assertImageSetEqual(t, option3Containers, tc.option3Images, tc.name+" real chart Option 3 global registry component name")
		})
	}
}
