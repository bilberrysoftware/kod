/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

// KodPackageLocalContainer mirrors a container entry in kod-package.yaml and
// adds the populated local reference under local{registry,repository,tag,digest}.
type KodPackageLocalContainer struct {
	Registry         string         `yaml:"registry,omitempty"`
	Repository       string         `yaml:"repository"`
	Tag              string         `yaml:"tag"`
	Digest           string         `yaml:"digest"`
	ImageFormat      string         `yaml:"imageFormat,omitempty"`
	RequestedTag     string         `yaml:"requestedTag,omitempty"`
	AliasTag         string         `yaml:"aliasTag,omitempty"`
	AliasCandidates  []string       `yaml:"aliasCandidates,omitempty"`
	LatestResolution string         `yaml:"latestResolution,omitempty"`
	Local            ContainerImage `yaml:"local"`
}

// KodPackageLocal mirrors the kernel shape of kod-package.yaml (types.Package)
// plus format/formatVersion and local container references per container entry.
// Package file digest and wrapper metadata belong in kod-app.yaml.
type KodPackageLocal struct {
	Format        string                     `yaml:"format,omitempty"`
	FormatVersion string                     `yaml:"formatVersion,omitempty"`
	Arch          string                     `yaml:"arch,omitempty"`
	Type          string                     `yaml:"type"`
	Name          string                     `yaml:"name"`
	Version       string                     `yaml:"version"`
	Sources       []string                   `yaml:"sources,omitempty"`
	Containers    []KodPackageLocalContainer `yaml:"containers,omitempty"`
}
