/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
	"kod/internal"
	"kod/types"
)

func registryMatchesHideRegexps(registry string, regexps []*regexp.Regexp) bool {
	for _, re := range regexps {
		if re.MatchString(registry) {
			return true
		}
	}
	return false
}

// hideMatchedRegistriesInHints clears only the packaged registry hostname for
// matching hints. Repository, tag and digest values are preserved.
func hideMatchedRegistriesInHints(hints *types.HintsFile, regexps []*regexp.Regexp) {
	for idx, hint := range hints.Images {
		if registryMatchesHideRegexps(hint.PackagedImage.Registry, regexps) {
			hint.PackagedImage.Registry = ""
			hints.Images[idx] = hint
		}
	}
}

// hideMatchedRegistriesInContainers clears only the registry hostname for
// matching containers. Repository, tag and digest values are preserved.
func hideMatchedRegistriesInContainers(containers []types.ContainerImage, regexps []*regexp.Regexp) {
	for idx, ctr := range containers {
		if registryMatchesHideRegexps(ctr.Registry, regexps) {
			ctr.Registry = ""
			containers[idx] = ctr
		}
	}
}

// rewriteHintsFilesForHiddenRegistries rewrites all chart hint files in chartsDir
// (root and subchart hints) so packaged registry references match the package
// container list and hidden archive paths.
func rewriteHintsFilesForHiddenRegistries(chartsDir string, regexps []*regexp.Regexp) error {
	if len(regexps) == 0 {
		return nil
	}
	paths, err := filepath.Glob(filepath.Join(chartsDir, "*-hints.yaml"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hints := types.HintsFile{}
		if err := yaml.Unmarshal(data, &hints); err != nil {
			return err
		}
		internal.NormaliseHintsMetadata(&hints)
		if err := internal.ValidateHintsMetadata(&hints); err != nil {
			return err
		}
		hideMatchedRegistriesInHints(&hints, regexps)
		out, err := yaml.Marshal(hints)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, out, 0644); err != nil {
			return err
		}
	}
	return nil
}
