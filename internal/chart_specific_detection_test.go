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

func TestGatekeeperPrimaryImageUsesReleaseTagPath(t *testing.T) {
	result := processFixtureChart(t, "opa-gatekeeper")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	expected := []types.ContainerImage{
		img("docker.io", "openpolicyagent/gatekeeper", "v3.22.2"),
		img("docker.io", "openpolicyagent/gatekeeper-crds", "v3.22.2"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "gatekeeper images")
	if len(result.HintsFile.Images) != 2 {
		t.Fatalf("expected two gatekeeper hints, got %#v", result.HintsFile.Images)
	}
	primary := hintsForParent(t, result.HintsFile.Images, "image")
	if len(primary) != 2 {
		t.Fatalf("expected primary and CRD hints under image, got %#v", primary)
	}
	var crdHint *types.ContainerImageHint
	for idx := range result.HintsFile.Images {
		hint := &result.HintsFile.Images[idx]
		if hint.PackagedImage.Repository == "openpolicyagent/gatekeeper" {
			if hint.ParentPath != "image" || hint.TagPath != "release" || hint.PackagedImage.Tag != "v3.22.2" {
				t.Fatalf("unexpected gatekeeper primary image hint: %#v", hint)
			}
		}
		if hint.PackagedImage.Repository == "openpolicyagent/gatekeeper-crds" {
			crdHint = hint
		}
	}
	if crdHint == nil || crdHint.ParentPath != "image" || crdHint.RegistryPath != "crdRepository./" || crdHint.RepositoryPath != "crdRepository" || crdHint.TagPath != "release" {
		t.Fatalf("unexpected gatekeeper CRD image hint: %#v", crdHint)
	}
}

func TestECKOperatorPlusInstalledElasticsearchImageViaCommentedValues(t *testing.T) {
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", "eck-operator"))
	if err != nil {
		t.Fatalf("failed to resolve ECK fixture: %v", err)
	}
	chartfilePath, err := filepath.Abs(filepath.Join("..", "chartfiles", "eck-operator", "values.yaml"))
	if err != nil {
		t.Fatalf("failed to resolve ECK chartfile path: %v", err)
	}
	commentedValues, err := os.ReadFile(chartfilePath)
	if err != nil {
		t.Fatalf("failed to read ECK chartfile values: %v", err)
	}
	workDir := t.TempDir()
	previousDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatalf("failed to change to temp working directory: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(previousDir) })
	if err := os.WriteFile(filepath.Join(workDir, "eck-values.yaml"), commentedValues, 0o644); err != nil {
		t.Fatalf("failed to write temp ECK values: %v", err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	result := types.HelmChartProcessingResult{}
	if _, _, err := ProcessChartFolder([]string{"eck-values.yaml"}, "", true, chartFolder, true, &result); err != nil {
		t.Fatalf("failed to process ECK fixture with commented values: %v", err)
	}
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	expected := []types.ContainerImage{
		img("docker.elastic.co", "eck/eck-operator", "3.6.0"),
		img("docker.elastic.co", "elasticsearch/elasticsearch", "9.6.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "ECK operator plus Elasticsearch images")
	if len(result.HintsFile.Images) != 2 {
		t.Fatalf("expected operator and Elasticsearch hints, got %#v", result.HintsFile.Images)
	}
}
