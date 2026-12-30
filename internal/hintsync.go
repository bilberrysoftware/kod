/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"

	"kod/types"

	"gopkg.in/yaml.v3"
)

// SynchroniseHintsWithContainers updates packaged hint files with the final
// container tags and digests after registry copies and tag corrections.
func SynchroniseHintsWithContainers(chartsDir string, containers []types.ContainerImage) error {
	byRepo := map[string][]types.ContainerImage{}
	for _, ctr := range containers {
		key := ctr.Registry + "\x00" + ctr.Repository
		byRepo[key] = append(byRepo[key], ctr)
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
		formatMissing := hints.Format == "" || hints.FormatVersion == ""
		NormaliseHintsMetadata(&hints)
		if err := ValidateHintsMetadata(&hints); err != nil {
			return err
		}
		changed := formatMissing
		for idx := range hints.Images {
			hint := &hints.Images[idx]
			repoKey := hint.PackagedImage.Registry + "\x00" + hint.PackagedImage.Repository
			candidates := byRepo[repoKey]
			matched := false
			for _, ctr := range candidates {
				if ctr.Tag == hint.PackagedImage.Tag {
					if ctr.Digest != "" && hint.PackagedImage.Digest != ctr.Digest {
						hint.PackagedImage.Digest = ctr.Digest
						changed = true
					}
					matched = true
					break
				}
			}
			if !matched && len(candidates) == 1 {
				if hint.PackagedImage.Tag != candidates[0].Tag || (candidates[0].Digest != "" && hint.PackagedImage.Digest != candidates[0].Digest) {
					hint.PackagedImage.Tag = candidates[0].Tag
					if candidates[0].Digest != "" {
						hint.PackagedImage.Digest = candidates[0].Digest
					}
					changed = true
				}
			}
		}
		if !changed {
			continue
		}
		out, err := yaml.Marshal(hints)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return err
		}
	}
	return nil
}
