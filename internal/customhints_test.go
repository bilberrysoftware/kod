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

func TestCustomHintsAddImageAndIgnoreExistingImage(t *testing.T) {
	result := processFixtureChart(t, "custom-hints")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{img("quay.io", "example/special-app", "1.2.3")}
	assertImageSetEqual(t, containerList.Containers, expected, "custom hints image with ignored standard image removed")
	if len(result.HintsFile.Images) != 1 {
		t.Fatalf("expected only the custom hint after ignore filtering, got %#v", result.HintsFile.Images)
	}
	hint := result.HintsFile.Images[0]
	if hint.ParentPath != "app.containerRef" || hint.RepositoryPath != "repoName" || hint.PackagedImage.Repository != "example/special-app" {
		t.Fatalf("unexpected custom hint: %#v", hint)
	}
	if len(result.HintsFile.IgnoreImages) != 1 || result.HintsFile.IgnoreImages[0].Repository != "example/ignored-app" {
		t.Fatalf("expected ignoreImages declaration on root hints, got %#v", result.HintsFile.IgnoreImages)
	}
}

func TestCustomHintsFileIsCopiedIntoPackageChartsFolder(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", "custom-hints"))
	if err != nil {
		t.Fatalf("failed to resolve fixture path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	rootPackageFolder, _, err := ProcessChartFolder(nil, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process custom hints fixture: %v", err)
	}
	archived := filepath.Join(rootPackageFolder, "charts", "custom-hints-1.0.0-hints-001.yaml")
	archivedBytes, err := os.ReadFile(archived)
	if err != nil {
		t.Fatalf("expected custom hints copy in package charts folder at %s: %v", archived, err)
	}
	sourceBytes, err := os.ReadFile(filepath.Join(chartFolder, "kod-hints.yaml"))
	if err != nil {
		t.Fatalf("failed to read source custom hints file: %v", err)
	}
	if string(archivedBytes) != string(sourceBytes) {
		t.Fatalf("archived custom hints content did not match source")
	}
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "custom-hints-1.0.0-hints.yaml")); err != nil {
		t.Fatalf("expected generated root hints file alongside custom hints copy: %v", err)
	}
}

func TestParseCustomHintsRejectsIncompleteDeclarations(t *testing.T) {
	chartDef := types.HelmChart{Name: "x", Version: "1.0.0", AppVersion: "1.0.0"}
	if _, err := ParseCustomHints([]byte("images:\n  - parentPath: app\n    repositoryPath: repo\n"), chartDef); err == nil {
		t.Fatalf("expected missing registryPath error")
	}
	if _, err := ParseCustomHints([]byte("ignoreImages:\n  - tag: latest\n"), chartDef); err == nil {
		t.Fatalf("expected ignoreImages registry/repository validation error")
	}
}
