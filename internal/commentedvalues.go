/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"regexp"
	"strings"

	"kod/types"

	"gopkg.in/yaml.v3"
)

var topLevelYAMLKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+:`)

func extractCommentBlocks(contents []byte) []string {
	text := strings.ReplaceAll(string(contents), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	blocks := []string{}
	current := []string{}
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "#") {
			content := strings.TrimPrefix(trimmed, "#")
			content = strings.TrimPrefix(content, " ")
			current = append(current, content)
		} else {
			flush()
		}
	}
	flush()
	return blocks
}

func parseYAMLMap(block string) (map[string]interface{}, bool) {
	if strings.TrimSpace(block) == "" {
		return nil, false
	}
	parsed := map[string]interface{}{}
	if err := yaml.Unmarshal([]byte(block), &parsed); err != nil {
		return nil, false
	}
	if len(parsed) == 0 {
		return nil, false
	}
	return parsed, true
}

func commentedValuesBlocks(contents []byte) []map[string]interface{} {
	maps := []map[string]interface{}{}
	for _, block := range extractCommentBlocks(contents) {
		if parsed, ok := parseYAMLMap(block); ok {
			maps = append(maps, parsed)
			continue
		}
		// Prose lines before a commented YAML example can prevent a whole-block
		// parse; try suffix parses starting at each top-level key line.
		lines := strings.Split(block, "\n")
		for start := range lines {
			if start == 0 || !topLevelYAMLKeyPattern.MatchString(lines[start]) {
				continue
			}
			if parsed, ok := parseYAMLMap(strings.Join(lines[start:], "\n")); ok {
				maps = append(maps, parsed)
				break
			}
		}
	}
	return maps
}

func detectImagesInValuesMap(chartDef types.HelmChart, valuesMap map[string]interface{}) (types.HintsFile, []types.ContainerImage, error) {
	hints := types.HintsFile{Format: types.KodHintsFormat, FormatVersion: types.KodHintsFormatVersion, ChartRef: types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version}}
	containers := []types.ContainerImage{}
	// Option 1.
	if imageValue, ok := valuesMap["image"]; ok && imageValue != nil {
		if imageMap, ok := imageValue.(map[string]interface{}); ok {
			if err := FindContainerImagesByImageChildValues(chartDef, "image", &imageMap, &containers, &hints); err != nil {
				return hints, containers, err
			}
		}
	}
	// Option 2.
	if err := FindContainerImagesByImageTagSearch(chartDef, "", &valuesMap, &containers, &hints); err != nil {
		return hints, containers, err
	}
	// Option 3.
	if err := FindContainerImagesByGlobalRegistryAndComponentName(chartDef, "", &valuesMap, &containers, &hints); err != nil {
		return hints, containers, err
	}
	return hints, containers, nil
}

// ParseCommentedValuesImageHints extracts commented-out YAML image declarations from
// an extra values file supplied with package -f, reusing the normal detection helpers.
func ParseCommentedValuesImageHints(chartDef types.HelmChart, contents []byte) (types.HintsFile, []types.ContainerImage, error) {
	mergedHints := types.HintsFile{Format: types.KodHintsFormat, FormatVersion: types.KodHintsFormatVersion, ChartRef: types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version}}
	mergedContainers := []types.ContainerImage{}
	for _, valuesMap := range commentedValuesBlocks(contents) {
		hints, containers, err := detectImagesInValuesMap(chartDef, valuesMap)
		if err != nil {
			return mergedHints, mergedContainers, err
		}
		if len(containers) == 0 {
			continue
		}
		mergedHints.Images = append(mergedHints.Images, hints.Images...)
		mergedHints.ImagePullSecrets = append(mergedHints.ImagePullSecrets, hints.ImagePullSecrets...)
		mergedContainers = append(mergedContainers, containers...)
	}
	return mergedHints, mergedContainers, nil
}
