/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"testing"

	"kod/types"
)

func TestPodSpecOSConstraint(t *testing.T) {
	selectorWindows := map[string]interface{}{
		"nodeSelector": map[string]interface{}{"kubernetes.io/os": "windows"},
	}
	if constrained, detail := podSpecOSConstraint(selectorWindows, "linux"); !constrained || detail == "" {
		t.Fatalf("expected windows nodeSelector to constrain linux, got constrained=%v detail=%q", constrained, detail)
	}
	selectorLinux := map[string]interface{}{
		"nodeSelector": map[string]interface{}{"kubernetes.io/os": "linux"},
	}
	if constrained, _ := podSpecOSConstraint(selectorLinux, "linux"); constrained {
		t.Fatal("expected linux nodeSelector not to constrain linux")
	}
	affinityWindows := map[string]interface{}{
		"affinity": map[string]interface{}{
			"nodeAffinity": map[string]interface{}{
				"requiredDuringSchedulingIgnoredDuringExecution": map[string]interface{}{
					"nodeSelectorTerms": []interface{}{
						map[string]interface{}{
							"matchExpressions": []interface{}{
								map[string]interface{}{"key": "kubernetes.io/os", "operator": "In", "values": []interface{}{"windows"}},
							},
						},
					},
				},
			},
		},
	}
	if constrained, detail := podSpecOSConstraint(affinityWindows, "linux"); !constrained || detail == "" {
		t.Fatalf("expected windows nodeAffinity to constrain linux, got constrained=%v detail=%q", constrained, detail)
	}
	affinityLinuxOrWindows := map[string]interface{}{
		"affinity": map[string]interface{}{
			"nodeAffinity": map[string]interface{}{
				"requiredDuringSchedulingIgnoredDuringExecution": map[string]interface{}{
					"nodeSelectorTerms": []interface{}{
						map[string]interface{}{
							"matchExpressions": []interface{}{
								map[string]interface{}{"key": "kubernetes.io/os", "operator": "In", "values": []interface{}{"linux", "windows"}},
							},
						},
					},
				},
			},
		},
	}
	if constrained, _ := podSpecOSConstraint(affinityLinuxOrWindows, "linux"); constrained {
		t.Fatal("expected affinity allowing linux not to constrain linux")
	}
	if constrained, _ := podSpecOSConstraint(map[string]interface{}{}, "linux"); constrained {
		t.Fatal("expected unconstrained pod spec not to constrain linux")
	}
}

func TestRenderedImageMatchesContainerUsesImageReferenceNotKeywords(t *testing.T) {
	windows := types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"}
	if !renderedImageMatchesContainer("ghcr.io/prometheus-community/windows-exporter:0.31.6", windows) {
		t.Fatal("expected matching image reference to match")
	}
	if renderedImageMatchesContainer("ghcr.io/prometheus-community/windows-exporter:0.31.6", types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/other", Tag: "0.31.6"}) {
		t.Fatal("expected different repository not to match")
	}
	if renderedImageMatchesContainer("ghcr.io/prometheus-community/windows-exporter:0.31.6", types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.32.0"}) {
		t.Fatal("expected different tag not to match")
	}
}

func TestInspectChartWorkloadSchedulingAndAllReferencesConstrained(t *testing.T) {
	chartsDir := t.TempDir()
	chartDir := filepath.Join(chartsDir, "demo-1.0.0")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	rendered := `apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: windows-exporter
spec:
  template:
    spec:
      nodeSelector:
        kubernetes.io/os: windows
      containers:
        - name: exporter
          image: ghcr.io/prometheus-community/windows-exporter:0.31.6
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: linux-app
spec:
  template:
    spec:
      containers:
        - name: app
          image: docker.io/example/linux-app:1.0.0
`
	helmScript := "#!/bin/sh\ncat <<'EOF'\n" + rendered + "EOF\n"
	if err := os.WriteFile(filepath.Join(binDir, "helm"), []byte(helmScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	references, err := InspectChartWorkloadScheduling(chartsDir, "", nil, "linux")
	if err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
	if len(references) != 2 {
		t.Fatalf("expected two workload references, got %#v", references)
	}
	windows := types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"}
	if all, detail := AllWorkloadReferencesConstrainedToOtherOS(references, windows, "linux"); !all || detail == "" {
		t.Fatalf("expected windows image to be constrained to another OS, all=%v detail=%q", all, detail)
	}
	linux := types.ContainerImage{Registry: "docker.io", Repository: "example/linux-app", Tag: "1.0.0"}
	if all, _ := AllWorkloadReferencesConstrainedToOtherOS(references, linux, "linux"); all {
		t.Fatal("expected unconstrained linux workload not to be treated as constrained to another OS")
	}
	windowsReferences, err := InspectChartWorkloadScheduling(chartsDir, "", nil, "windows")
	if err != nil {
		t.Fatalf("inspect for windows target failed: %v", err)
	}
	if all, _ := AllWorkloadReferencesConstrainedToOtherOS(windowsReferences, windows, "windows"); all {
		t.Fatal("expected windows workload not to be constrained to another OS when targeting windows")
	}
}
