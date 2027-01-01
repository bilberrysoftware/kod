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

func TestParseCommentedValuesImageHints(t *testing.T) {
	chartDef := types.HelmChart{Name: "commented", Version: "1.0.0", AppVersion: "3.0.0"}
	contents := []byte(`# Default component image:
# component:
#   image:
#     registry: quay.io
#     repository: example/component
#     tag: "1.2.3"

# Prose comment that is not valid YAML
this is an active value: something

# Another example:
# global:
#   imageRegistry: null
`)
	hints, containers, err := ParseCommentedValuesImageHints(chartDef, contents)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	expected := []types.ContainerImage{img("quay.io", "example/component", "1.2.3")}
	assertImageSetEqual(t, containers, expected, "commented values image hints")
	if len(hints.Images) != 1 || hints.Images[0].ParentPath != "component.image" {
		t.Fatalf("expected one commented image hint at component.image, got %#v", hints.Images)
	}
}

func TestParseCommentedValuesImageHintsWithProsePrefix(t *testing.T) {
	chartDef := types.HelmChart{Name: "commented", Version: "1.0.0", AppVersion: "3.0.0"}
	contents := []byte("# This chart needs a special image:\n# special:\n#   image:\n#     repository: docker.io/example/special\n#     tag: \"7.8.9\"\n")
	hints, containers, err := ParseCommentedValuesImageHints(chartDef, contents)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	expected := []types.ContainerImage{img("docker.io", "example/special", "7.8.9")}
	assertImageSetEqual(t, containers, expected, "commented values image hints with prose prefix")
	if len(hints.Images) != 1 || hints.Images[0].ParentPath != "special.image" {
		t.Fatalf("expected one commented image hint at special.image, got %#v", hints.Images)
	}
}

func TestParseCommentedValuesImageHintsIgnoreNonImageComments(t *testing.T) {
	chartDef := types.HelmChart{Name: "commented", Version: "1.0.0", AppVersion: "3.0.0"}
	hints, containers, err := ParseCommentedValuesImageHints(chartDef, []byte("# Some documentation\n# with a colon: value\n# replicaCount: 2\n"))
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(containers) != 0 || len(hints.Images) != 0 {
		t.Fatalf("expected no image hints from non-image comments, got containers=%#v hints=%#v", containers, hints.Images)
	}
}

func TestCommentedValuesFileWorksThroughPackageValuesFlow(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", "custom-hints"))
	if err != nil {
		t.Fatalf("failed to resolve fixture path: %v", err)
	}
	workDir := t.TempDir()
	previousDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatalf("failed to change to temp working directory: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previousDir); err != nil {
			t.Fatalf("failed to restore working directory: %v", err)
		}
	})
	commentedValues := []byte("# app:\n#   commentedImage:\n#     registry: ghcr.io\n#     repository: example/from-comments\n#     tag: \"4.5.6\"\n")
	if err := os.WriteFile(filepath.Join(workDir, "commented-values.yaml"), commentedValues, 0o644); err != nil {
		t.Fatalf("failed to write commented values file: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	rootPackageFolder, _, err := ProcessChartFolder([]string{"commented-values.yaml"}, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process chart with commented values: %v", err)
	}
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	expected := []types.ContainerImage{
		img("ghcr.io", "example/from-comments", "4.5.6"),
		img("quay.io", "example/special-app", "1.2.3"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "commented values file integration")
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "custom-hints-1.0.0-values-001.yaml")); err != nil {
		t.Fatalf("expected commented values file copy in package charts folder: %v", err)
	}
}
