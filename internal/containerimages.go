/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"sort"
	"strings"

	"kod/types"
)

func ContainerVersionExists(containers []types.ContainerImage, query types.ContainerImage) bool {
	for _, ctr := range containers {
		// Note: We're querying 'version' so we don't check digest, and assume Tag is not ""
		if ctr.Registry == query.Registry && ctr.Repository == query.Repository && ctr.Tag == query.Tag {
			return true
		}
	}
	return false
}

func containerImageKey(image types.ContainerImage) string {
	if image.Tag != "" {
		return image.Registry + "\x00" + image.Repository + "\x00" + image.Tag
	}
	return image.Registry + "\x00" + image.Repository + "\x00@" + image.Digest
}

// DeduplicateContainerImages removes repeated images while preserving first-seen
// order and retaining a digest when a later duplicate has one.
func DeduplicateContainerImages(containers []types.ContainerImage) []types.ContainerImage {
	result := make([]types.ContainerImage, 0, len(containers))
	index := make(map[string]int, len(containers))
	for _, ctr := range containers {
		key := containerImageKey(ctr)
		if existingIdx, exists := index[key]; exists {
			if result[existingIdx].Digest == "" && ctr.Digest != "" {
				result[existingIdx] = ctr
			}
			continue
		}
		index[key] = len(result)
		result = append(result, ctr)
	}
	return result
}

// ContainerVersionWarning describes a container image repository with more than
// one distinct tag/digest version in a set of containers.
type ContainerVersionWarning struct {
	Repository string
	Versions   []string
}

// Message returns the CLI warning text for this repository.
func (w ContainerVersionWarning) Message() string {
	return fmt.Sprintf("WARNING: multiple versions of container image repository %q were found: %s; review whether a single version is intended", w.Repository, strings.Join(w.Versions, ", "))
}

func containerVersionDisplay(tag, digest string) string {
	tag = strings.TrimSpace(tag)
	digest = strings.TrimSpace(digest)
	if tag != "" && digest != "" {
		return tag + "@" + digest
	}
	if tag != "" {
		return tag
	}
	if digest != "" {
		return digest
	}
	return "<no tag or digest>"
}

// DetectContainerVersionWarnings groups container images by registry/repository
// identity and reports each repository that uses more than one distinct
// tag/digest version. Repeated identical images and different repositories do
// not produce warnings.
func DetectContainerVersionWarnings(containers []types.ContainerImage) []ContainerVersionWarning {
	repositories := map[string]map[string]string{}
	for _, ctr := range containers {
		registry := strings.TrimSpace(ctr.Registry)
		repository := strings.TrimSpace(ctr.Repository)
		if repository == "" {
			continue
		}
		identity := repository
		if registry != "" {
			identity = registry + "/" + repository
		}
		tag := strings.TrimSpace(ctr.Tag)
		digest := strings.TrimSpace(ctr.Digest)
		versionKey := tag + "\x00" + digest
		if repositories[identity] == nil {
			repositories[identity] = map[string]string{}
		}
		repositories[identity][versionKey] = containerVersionDisplay(tag, digest)
	}
	identities := make([]string, 0, len(repositories))
	for identity, versions := range repositories {
		if len(versions) > 1 {
			identities = append(identities, identity)
		}
	}
	sort.Strings(identities)
	warnings := make([]ContainerVersionWarning, 0, len(identities))
	for _, identity := range identities {
		versions := repositories[identity]
		displays := make([]string, 0, len(versions))
		for _, display := range versions {
			displays = append(displays, display)
		}
		sort.Strings(displays)
		warnings = append(warnings, ContainerVersionWarning{Repository: identity, Versions: displays})
	}
	return warnings
}
