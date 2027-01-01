/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"strings"

	"kod/types"
)

// SelectContainerTagFromRepoTags chooses the tag to use from skopeo inspect
// RepoTags output: the requested version if listed, otherwise latest, otherwise
// the first listed (most recent) tag. If RepoTags is empty the requested tag is unchanged.
func SelectContainerTagFromRepoTags(requestedTag string, repoTags []string) string {
	tags := make([]string, 0, len(repoTags))
	for _, tag := range repoTags {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		return requestedTag
	}
	requestedTag = strings.TrimSpace(requestedTag)
	if requestedTag != "" {
		for _, tag := range tags {
			if tag == requestedTag {
				return requestedTag
			}
		}
		variant := "v" + requestedTag
		if strings.HasPrefix(requestedTag, "v") {
			variant = strings.TrimPrefix(requestedTag, "v")
		}
		for _, tag := range tags {
			if tag == variant {
				return variant
			}
		}
	}
	for _, tag := range tags {
		if tag == "latest" {
			return "latest"
		}
	}
	return tags[0]
}

// SelectContainerTagFromInspect applies RepoTags selection to a parsed skopeo inspect result.
func SelectContainerTagFromInspect(requestedTag string, inspect types.SkopeoInspectResult) string {
	return SelectContainerTagFromRepoTags(requestedTag, inspect.RepoTags)
}

// IsLatestContainerTag reports whether a container tag is absent or is the
// explicit "latest" tag (case-insensitive). Absent tags can resolve to latest
// during image inspection and are treated the same way by the default policy.
func IsLatestContainerTag(tag string) bool {
	trimmed := strings.TrimSpace(tag)
	return trimmed == "" || strings.EqualFold(trimmed, "latest")
}

// SuggestedPinnedContainerTag returns a non-latest tag from RepoTags, reusing
// the S03 selection order. It returns an empty string when no pinned tag exists.
func SuggestedPinnedContainerTag(requestedTag string, repoTags []string) string {
	pinned := make([]string, 0, len(repoTags))
	for _, tag := range repoTags {
		trimmed := strings.TrimSpace(tag)
		if trimmed == "" || IsLatestContainerTag(trimmed) {
			continue
		}
		pinned = append(pinned, trimmed)
	}
	if len(pinned) == 0 {
		return ""
	}
	return SelectContainerTagFromRepoTags(requestedTag, pinned)
}

// SuggestedPinnedContainerTagFromInspect selects a non-latest tag suggestion
// from parsed skopeo inspect output.
func SuggestedPinnedContainerTagFromInspect(requestedTag string, inspect types.SkopeoInspectResult) string {
	return SuggestedPinnedContainerTag(requestedTag, inspect.RepoTags)
}

// LatestTagPolicy controls the package latest-tag policy. AllowLatest keeps
// latest and permits digest rendering where supported. ResolveLatest requires a
// verified non-latest alias for every latest image unless AllowLatest is also
// set. The two modes are separate and combinable.
type LatestTagPolicy struct {
	AllowLatest   bool
	ResolveLatest bool
}

// ValidateContainerTagPolicy enforces the default no-latest-tag policy. A
// reference with a non-empty digest is digest-pinned and is not subject to the
// tag ban. allowLatest is the explicit --allow-latest-tag override.
func ValidateContainerTagPolicy(imageRef, tag, digest, suggestedTag string, allowLatest bool) error {
	return ValidateContainerTagPolicyWithOptions(imageRef, tag, digest, suggestedTag, LatestTagPolicy{AllowLatest: allowLatest})
}

// ValidateContainerTagPolicyWithOptions applies the package allow/resolve mode.
// Resolve-only accepts latest provisionally; alias resolution must then succeed
// before the package is accepted. Default (neither mode) still rejects latest.
func ValidateContainerTagPolicyWithOptions(imageRef, tag, digest, suggestedTag string, policy LatestTagPolicy) error {
	if policy.AllowLatest || policy.ResolveLatest {
		return nil
	}
	if strings.TrimSpace(digest) != "" {
		return nil
	}
	if !IsLatestContainerTag(tag) {
		return nil
	}
	image := strings.TrimSpace(imageRef)
	if image == "" {
		image = "container image"
	}
	description := "uses the 'latest' tag"
	if strings.TrimSpace(tag) == "" {
		description = "has no tag and resolves to 'latest'"
	}
	suggestion := strings.TrimSpace(suggestedTag)
	if suggestion != "" {
		return fmt.Errorf("container image %q %s; pin a specific tag (for example %q), pass --resolve-latest-tag to use a verified non-latest alias, or pass --allow-latest-tag to keep latest with its digest; use both when only some images have aliases", image, description, suggestion)
	}
	return fmt.Errorf("container image %q %s; pin a specific version tag or digest, pass --resolve-latest-tag to use a verified non-latest alias, or pass --allow-latest-tag to keep latest with its digest; use both when only some images have aliases", image, description)
}
