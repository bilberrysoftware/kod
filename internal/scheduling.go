/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kod/types"

	"gopkg.in/yaml.v3"
)

// WorkloadSchedulingReference records a rendered workload container image and
// whether the workload's pod scheduling constraints require a different OS.
type WorkloadSchedulingReference struct {
	ChartDir             string
	Kind                 string
	Name                 string
	Image                string
	ConstrainedToOtherOS bool
	Constraint           string
}

func asStringMap(value interface{}) map[string]interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return typed
	case map[interface{}]interface{}:
		out := map[string]interface{}{}
		for key, child := range typed {
			out[fmt.Sprint(key)] = child
		}
		return out
	default:
		return nil
	}
}

func asInterfaceSlice(value interface{}) []interface{} {
	if typed, ok := value.([]interface{}); ok {
		return typed
	}
	return nil
}

func asStringSlice(value interface{}) []string {
	switch typed := value.(type) {
	case []interface{}:
		out := make([]string, 0, len(typed))
		for _, child := range typed {
			out = append(out, fmt.Sprint(child))
		}
		return out
	case []string:
		return typed
	default:
		return nil
	}
}

func containsFold(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(wanted)) {
			return true
		}
	}
	return false
}

func podSpecOSConstraint(podSpec map[string]interface{}, targetOS string) (bool, string) {
	targetOS = strings.ToLower(strings.TrimSpace(targetOS))
	if podSpec == nil {
		return false, ""
	}
	if selector := asStringMap(podSpec["nodeSelector"]); selector != nil {
		for _, key := range []string{"kubernetes.io/os", "beta.kubernetes.io/os"} {
			if value, exists := selector[key]; exists {
				selectedOS := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
				if selectedOS != "" && selectedOS != targetOS {
					return true, fmt.Sprintf("nodeSelector %s=%s", key, selectedOS)
				}
				return false, ""
			}
		}
	}
	affinity := asStringMap(podSpec["affinity"])
	if affinity == nil {
		return false, ""
	}
	nodeAffinity := asStringMap(affinity["nodeAffinity"])
	if nodeAffinity == nil {
		return false, ""
	}
	required := asStringMap(nodeAffinity["requiredDuringSchedulingIgnoredDuringExecution"])
	if required == nil {
		return false, ""
	}
	terms := asInterfaceSlice(required["nodeSelectorTerms"])
	if len(terms) == 0 {
		return false, ""
	}
	allTermsConstrainOther := true
	anyOSTerm := false
	for _, rawTerm := range terms {
		term := asStringMap(rawTerm)
		if term == nil {
			allTermsConstrainOther = false
			continue
		}
		expressions := asInterfaceSlice(term["matchExpressions"])
		termConstrainsOther := false
		termAllowsTarget := false
		termHasOS := false
		for _, rawExpression := range expressions {
			expression := asStringMap(rawExpression)
			if expression == nil {
				continue
			}
			key, _ := expression["key"].(string)
			if key != "kubernetes.io/os" && key != "beta.kubernetes.io/os" {
				continue
			}
			termHasOS = true
			operator, _ := expression["operator"].(string)
			values := asStringSlice(expression["values"])
			switch strings.ToLower(strings.TrimSpace(operator)) {
			case "in":
				if containsFold(values, targetOS) {
					termAllowsTarget = true
				} else {
					termConstrainsOther = true
				}
			case "notin":
				if containsFold(values, targetOS) {
					termConstrainsOther = true
				} else {
					termAllowsTarget = true
				}
			case "exists", "doesnotexist":
				termAllowsTarget = true
			default:
				termAllowsTarget = true
			}
		}
		if termHasOS && termConstrainsOther && !termAllowsTarget {
			anyOSTerm = true
			continue
		}
		allTermsConstrainOther = false
	}
	if allTermsConstrainOther && anyOSTerm {
		return true, "nodeAffinity requires a non-target OS"
	}
	return false, ""
}

func normaliseImageRepository(repo string) string {
	repo = strings.ToLower(strings.TrimSpace(repo))
	repo = strings.TrimPrefix(repo, "docker.io/library/")
	repo = strings.TrimPrefix(repo, "docker.io/")
	repo = strings.TrimPrefix(repo, "library/")
	return repo
}

func splitRenderedImage(image string) (repo, tag, digest string) {
	image = strings.TrimSpace(image)
	if at := strings.Index(image, "@"); at >= 0 {
		digest = strings.TrimSpace(image[at+1:])
		image = image[:at]
	}
	lastSlash := strings.LastIndex(image, "/")
	lastColon := strings.LastIndex(image, ":")
	if lastColon > lastSlash {
		tag = strings.TrimSpace(image[lastColon+1:])
		image = image[:lastColon]
	}
	repo = normaliseImageRepository(image)
	return repo, tag, digest
}

func renderedImageMatchesContainer(image string, ctr types.ContainerImage) bool {
	repo, tag, digest := splitRenderedImage(image)
	expectedRegistry := strings.TrimSpace(ctr.Registry)
	expectedRepository := strings.TrimSpace(ctr.Repository)
	expectedRepo := normaliseImageRepository(expectedRegistry + "/" + expectedRepository)
	if repo == "" || repo != expectedRepo {
		return false
	}
	if strings.TrimSpace(ctr.Tag) != "" && tag != "" && !strings.EqualFold(strings.TrimSpace(tag), strings.TrimSpace(ctr.Tag)) {
		return false
	}
	if strings.TrimSpace(ctr.Tag) != "" && tag == "" && digest == "" {
		return false
	}
	if strings.TrimSpace(ctr.Digest) != "" && digest != "" && !strings.EqualFold(strings.TrimSpace(digest), strings.TrimSpace(ctr.Digest)) {
		return false
	}
	return true
}

func podSpecFromRenderedDocument(document map[string]interface{}) (map[string]interface{}, bool) {
	kind, _ := document["kind"].(string)
	spec := asStringMap(document["spec"])
	if spec == nil {
		return nil, false
	}
	switch kind {
	case "Pod":
		return spec, true
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "ReplicationController", "Job":
		template := asStringMap(spec["template"])
		if template == nil {
			return nil, false
		}
		podSpec := asStringMap(template["spec"])
		return podSpec, podSpec != nil
	case "CronJob":
		jobTemplate := asStringMap(spec["jobTemplate"])
		jobSpec := asStringMap(jobTemplate["spec"])
		template := asStringMap(jobSpec["template"])
		podSpec := asStringMap(template["spec"])
		return podSpec, podSpec != nil
	default:
		template := asStringMap(spec["template"])
		if template != nil {
			podSpec := asStringMap(template["spec"])
			if podSpec != nil {
				return podSpec, true
			}
		}
		return nil, false
	}
}

func renderedWorkloadImages(podSpec map[string]interface{}) []string {
	images := []string{}
	for _, field := range []string{"containers", "initContainers"} {
		for _, rawContainer := range asInterfaceSlice(podSpec[field]) {
			container := asStringMap(rawContainer)
			if container == nil {
				continue
			}
			if image, ok := container["image"].(string); ok && strings.TrimSpace(image) != "" {
				images = append(images, strings.TrimSpace(image))
			}
		}
	}
	return images
}

func renderChartWorkloadReferences(chartDir string, valuesFiles []string, targetOS string) ([]WorkloadSchedulingReference, error) {
	args := []string{"template", "kod-inspect", chartDir, "--namespace", "default"}
	for _, valuesFile := range valuesFiles {
		absPath, err := filepath.Abs(valuesFile)
		if err != nil {
			continue
		}
		if _, err := os.Stat(absPath); err != nil {
			continue
		}
		args = append(args, "--values", absPath)
	}
	cmd := exec.Command(HelmBinary(), args...)
	ConfigureCommand(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("helm template failed for %s: %v: %s", chartDir, err, strings.TrimSpace(stderr.String()))
	}
	references := []WorkloadSchedulingReference{}
	decoder := yaml.NewDecoder(bytes.NewReader(stdout.Bytes()))
	for {
		document := map[string]interface{}{}
		err := decoder.Decode(&document)
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		if len(document) == 0 {
			continue
		}
		podSpec, ok := podSpecFromRenderedDocument(document)
		if !ok {
			continue
		}
		kind, _ := document["kind"].(string)
		metadata := asStringMap(document["metadata"])
		name := ""
		if metadata != nil {
			name, _ = metadata["name"].(string)
		}
		constrained, constraint := podSpecOSConstraint(podSpec, targetOS)
		for _, image := range renderedWorkloadImages(podSpec) {
			references = append(references, WorkloadSchedulingReference{
				ChartDir:             chartDir,
				Kind:                 kind,
				Name:                 name,
				Image:                image,
				ConstrainedToOtherOS: constrained,
				Constraint:           constraint,
			})
		}
	}
	return references, nil
}

// InspectChartWorkloadScheduling renders each packaged chart (root chart with
// its values, and each subchart with its defaults) and records the scheduling
// constraints of workloads that reference container images.
func InspectChartWorkloadScheduling(chartsDir, rootChartDir string, valuesFiles []string, targetOS string) ([]WorkloadSchedulingReference, error) {
	entries, err := os.ReadDir(chartsDir)
	if err != nil {
		return nil, err
	}
	references := []WorkloadSchedulingReference{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		chartDir := filepath.Join(chartsDir, entry.Name())
		if _, err := os.Stat(filepath.Join(chartDir, "Chart.yaml")); err != nil {
			continue
		}
		var chartValues []string
		if rootChartDir != "" && filepath.Clean(chartDir) == filepath.Clean(rootChartDir) {
			chartValues = valuesFiles
		}
		chartRefs, renderErr := renderChartWorkloadReferences(chartDir, chartValues, targetOS)
		if renderErr != nil {
			fmt.Println("WARNING: could not inspect workload scheduling constraints for", chartDir, ":", renderErr)
			continue
		}
		references = append(references, chartRefs...)
	}
	return references, nil
}

// AllWorkloadReferencesConstrainedToOtherOS reports whether the image is
// referenced by at least one rendered workload and every such workload is
// constrained to an OS other than targetOS.
func AllWorkloadReferencesConstrainedToOtherOS(references []WorkloadSchedulingReference, ctr types.ContainerImage, targetOS string) (bool, string) {
	matching := []WorkloadSchedulingReference{}
	for _, reference := range references {
		if renderedImageMatchesContainer(reference.Image, ctr) {
			matching = append(matching, reference)
		}
	}
	if len(matching) == 0 {
		return false, ""
	}
	descriptions := []string{}
	seen := map[string]bool{}
	for _, reference := range matching {
		if !reference.ConstrainedToOtherOS {
			return false, ""
		}
		if reference.Constraint != "" && !seen[reference.Constraint] {
			seen[reference.Constraint] = true
			descriptions = append(descriptions, reference.Constraint)
		}
	}
	detail := strings.Join(descriptions, "; ")
	if detail == "" {
		detail = "workload scheduling constraints require a different OS than " + targetOS
	}
	return true, detail
}
