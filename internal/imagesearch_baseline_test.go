/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

// baselineChartCase records the current, unchanged container detection output for a
// real validated Helm chart fixture. The fixtures under testdata/baseline contain
// the pinned upstream Chart.yaml, values.yaml and bundled subchart values only.
type baselineChartCase struct {
	name           string
	fixtureVersion string
	fullImages     []types.ContainerImage
	hintCount      int
	option1Images  []types.ContainerImage
	option2Images  []types.ContainerImage
	option3Images  []types.ContainerImage
}

func img(registry, repository, tag string) types.ContainerImage {
	return types.ContainerImage{Registry: registry, Repository: repository, Tag: tag, Digest: ""}
}

func sortedUniqueImages(containers []types.ContainerImage) []types.ContainerImage {
	seen := make(map[types.ContainerImage]struct{}, len(containers))
	unique := make([]types.ContainerImage, 0, len(containers))
	for _, ctr := range containers {
		if _, ok := seen[ctr]; ok {
			continue
		}
		seen[ctr] = struct{}{}
		unique = append(unique, ctr)
	}
	sort.Slice(unique, func(i, j int) bool {
		a, b := unique[i], unique[j]
		if a.Registry != b.Registry {
			return a.Registry < b.Registry
		}
		if a.Repository != b.Repository {
			return a.Repository < b.Repository
		}
		if a.Tag != b.Tag {
			return a.Tag < b.Tag
		}
		return a.Digest < b.Digest
	})
	return unique
}

func assertImageSetEqual(t *testing.T, got, want []types.ContainerImage, label string) {
	t.Helper()
	gotSorted := sortedUniqueImages(got)
	wantSorted := sortedUniqueImages(want)
	if !reflect.DeepEqual(gotSorted, wantSorted) {
		t.Fatalf("%s: detected container image set changed\n got (%d): %s\nwant (%d): %s", label, len(gotSorted), formatImages(gotSorted), len(wantSorted), formatImages(wantSorted))
	}
}

func formatImages(images []types.ContainerImage) string {
	out := ""
	for _, ctr := range images {
		out += "\n  " + ctr.Registry + "/" + ctr.Repository + ":" + ctr.Tag
		if ctr.Digest != "" {
			out += "@" + ctr.Digest
		}
	}
	return out
}

func loadBaselineChart(t *testing.T, chartName string) (types.HelmChart, map[string]interface{}) {
	t.Helper()
	chartFolder := filepath.Join("testdata", "baseline", chartName)
	chartYaml, err := os.ReadFile(filepath.Join(chartFolder, "Chart.yaml"))
	if err != nil {
		t.Fatalf("failed to read baseline fixture Chart.yaml for %s: %v", chartName, err)
	}
	chartDef := types.HelmChart{}
	if err := yaml.Unmarshal(chartYaml, &chartDef); err != nil {
		t.Fatalf("failed to parse baseline fixture Chart.yaml for %s: %v", chartName, err)
	}
	valuesYaml, err := os.ReadFile(filepath.Join(chartFolder, "values.yaml"))
	if err != nil {
		t.Fatalf("failed to read baseline fixture values.yaml for %s: %v", chartName, err)
	}
	valuesMap := map[string]interface{}{}
	if err := yaml.Unmarshal(valuesYaml, &valuesMap); err != nil {
		t.Fatalf("failed to parse baseline fixture values.yaml for %s: %v", chartName, err)
	}
	return chartDef, valuesMap
}

func processBaselineChart(t *testing.T, chartName string) types.HelmChartProcessingResult {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "baseline", chartName))
	if err != nil {
		t.Fatalf("failed to resolve baseline fixture path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	_, _, err = ProcessChartFolder(nil, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process baseline fixture chart %s: %v", chartName, err)
	}
	return result
}

var baselineCharts = []baselineChartCase{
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

// TestContainerDetectionBaselineFullPipeline locks the complete detected container image set
// and hints count for every previously validated chart against the unmodified detection code.
func TestContainerDetectionBaselineFullPipeline(t *testing.T) {
	for _, tc := range baselineCharts {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			result := processBaselineChart(t, tc.name)
			containerList := types.ContainerImageList{}
			PopulateContainerList(&containerList, &result)
			assertImageSetEqual(t, containerList.Containers, tc.fullImages, "aggregate containers for "+tc.name)
			if len(result.HintsFile.Images) != tc.hintCount {
				t.Fatalf("hints count for %s changed: got %d, want %d", tc.name, len(result.HintsFile.Images), tc.hintCount)
			}
		})
	}
}

// TestContainerDetectionBaselineMethodMapping records which existing detection method
// (Option 1 top-level image child values, Option 2 .*[iI]mage$ search, Option 3 global
// imageRegistry + component image.name search) finds which root-level chart images.
func TestContainerDetectionBaselineMethodMapping(t *testing.T) {
	for _, tc := range baselineCharts {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			chartDef, valuesMap := loadBaselineChart(t, tc.name)

			option1Containers := []types.ContainerImage{}
			option1Hints := types.HintsFile{}
			if value, ok := valuesMap["image"]; ok {
				if imageValues, ok := value.(map[string]interface{}); ok {
					if err := FindContainerImagesByImageChildValues(chartDef, "image", &imageValues, &option1Containers, &option1Hints); err != nil {
						t.Fatalf("Option 1 detection failed: %v", err)
					}
				}
			}
			assertImageSetEqual(t, option1Containers, tc.option1Images, tc.name+" Option 1 top-level image")

			option2Containers := []types.ContainerImage{}
			option2Hints := types.HintsFile{}
			if err := FindContainerImagesByImageTagSearch(chartDef, "", &valuesMap, &option2Containers, &option2Hints); err != nil {
				t.Fatalf("Option 2 detection failed: %v", err)
			}
			assertImageSetEqual(t, option2Containers, tc.option2Images, tc.name+" Option 2 .*[iI]mage$ search")

			option3Containers := []types.ContainerImage{}
			option3Hints := types.HintsFile{}
			if err := FindContainerImagesByGlobalRegistryAndComponentName(chartDef, "", &valuesMap, &option3Containers, &option3Hints); err != nil {
				t.Fatalf("Option 3 detection failed: %v", err)
			}
			assertImageSetEqual(t, option3Containers, tc.option3Images, tc.name+" Option 3 global registry component name")
		})
	}
}
