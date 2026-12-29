package internal

import (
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
