package internal

import "kod/types"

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
