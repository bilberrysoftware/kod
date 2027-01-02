/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

// Container image archive formats stored inside a .kodpkg. The package format
// itself is independent of the image archive formats it contains.
const (
	ContainerImageFormatDockerArchive = "docker-archive"
	ContainerImageFormatOCIArchive    = "oci-archive"
)

/*
 * Specifies the definition of a container image as processed by kod during packaging.
 * Note that tag and digest are required at this stage, because a container must have a human readable version
 * (even if only 'latest') and the (usually 'sha256:' prefixed) hash must also be known upon packaging.
 * Registry can only be known if it can be extracted from repository if that is the only image name element provided.
 * We could assumed that the first domain name only is the registry, but some may exist under a sub path and not at
 * the root '/' path on the server, thus we do not assume this common, but not universal, fact.
 */
type ContainerImage struct {
	Registry         string                 `yaml:"registry,omitempty"`
	Repository       string                 `yaml:"repository"`
	Tag              string                 `yaml:"tag"`
	Digest           string                 `yaml:"digest"`
	ImageFormat      string                 `yaml:"imageFormat,omitempty"`
	Digests          *ContainerImageDigests `yaml:"digests,omitempty"`
	RequestedTag     string                 `yaml:"requestedTag,omitempty"`
	AliasTag         string                 `yaml:"aliasTag,omitempty"`
	AliasCandidates  []string               `yaml:"aliasCandidates,omitempty"`
	LatestResolution string                 `yaml:"latestResolution,omitempty"`
}

// ContainerImageDigests records the source, packaged archive and populated
// target digest identities for a single-platform container image. Source
// index/list digests are provenance only; deployment uses the target manifest
// digest after populate.
type ContainerImageDigests struct {
	SourceIndexDigest      string   `yaml:"sourceIndexDigest,omitempty"`
	SourceManifestDigest   string   `yaml:"sourceManifestDigest,omitempty"`
	SourceConfigDigest     string   `yaml:"sourceConfigDigest,omitempty"`
	SourceLayerDigests     []string `yaml:"sourceLayerDigests,omitempty"`
	SourceDiffIDs          []string `yaml:"sourceDiffIDs,omitempty"`
	PackagedManifestDigest string   `yaml:"packagedManifestDigest,omitempty"`
	TargetManifestDigest   string   `yaml:"targetManifestDigest,omitempty"`
	TargetConfigDigest     string   `yaml:"targetConfigDigest,omitempty"`
	TargetDiffIDs          []string `yaml:"targetDiffIDs,omitempty"`
}
