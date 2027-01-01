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

func writeChartDefinition(t *testing.T, dir, name, version string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create chart dir %s: %v", dir, err)
	}
	contents := "apiVersion: v2\nname: " + name + "\nversion: " + version + "\n"
	if err := os.WriteFile(filepath.Join(dir, "Chart.yaml"), []byte(contents), 0o644); err != nil {
		t.Fatalf("failed to write Chart.yaml: %v", err)
	}
}

func TestResolveSubchartDependencyAliasFolderAndWildcardVersion(t *testing.T) {
	parent := t.TempDir()
	writeChartDefinition(t, filepath.Join(parent, "charts", "monitoring"), "cluster", "1.2.3")
	resolved, err := ResolveSubchartDependency(parent, types.HelmChartDependency{Name: "cluster", Alias: "monitoring", Version: "1.2.*"})
	if err != nil {
		t.Fatalf("unexpected resolve error: %v", err)
	}
	if resolved.SourceDirName != "monitoring" || resolved.PackageKey != "monitoring" || resolved.ExactVersion != "1.2.3" || resolved.PackageFolderName != "cluster-1.2.3" {
		t.Fatalf("unexpected resolved dependency: %#v", resolved)
	}
}

func TestResolveSubchartDependencyNameFolderAliasValuesKey(t *testing.T) {
	parent := t.TempDir()
	writeChartDefinition(t, filepath.Join(parent, "charts", "cluster"), "cluster", "0.0.5")
	resolved, err := ResolveSubchartDependency(parent, types.HelmChartDependency{Name: "cluster", Alias: "monitoring", Version: "0.0"})
	if err != nil {
		t.Fatalf("unexpected resolve error: %v", err)
	}
	if resolved.SourceDirName != "cluster" || resolved.PackageKey != "monitoring" || resolved.ExactVersion != "0.0.5" || resolved.PackageFolderName != "cluster-0.0.5" {
		t.Fatalf("unexpected resolved dependency: %#v", resolved)
	}
}
