/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

const (
	KodAppFormat        = "kod-app"
	KodAppFormatVersion = "1"
)

type KodAppCreator struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type KodAppPackage struct {
	Name          string   `yaml:"name"`
	Version       string   `yaml:"version"`
	Type          string   `yaml:"type"`
	Sources       []string `yaml:"sources,omitempty"`
	FormatVersion string   `yaml:"formatVersion"`
	SHA256        string   `yaml:"sha256"`
	Filename      string   `yaml:"filename,omitempty"`
}

type KodAppRegistry struct {
	Host    string `yaml:"host"`
	Project string `yaml:"project"`
}

type KodAppValues struct {
	File      string `yaml:"file"`
	NoDigests bool   `yaml:"noDigests"`
}

type KodAppContainerMapping struct {
	Original  ContainerImage `yaml:"original"`
	Populated ContainerImage `yaml:"populated"`
}

// KodAppManifest is the authoritative metadata file inside a .kodapp archive.
type KodAppManifest struct {
	Format             string                   `yaml:"format"`
	FormatVersion      string                   `yaml:"formatVersion"`
	SignatureAlgorithm string                   `yaml:"signatureAlgorithm,omitempty"`
	Created            string                   `yaml:"created"`
	Creator            KodAppCreator            `yaml:"creator"`
	Package            KodAppPackage            `yaml:"package"`
	Registry           KodAppRegistry           `yaml:"registry"`
	Values             KodAppValues             `yaml:"values"`
	Containers         []KodAppContainerMapping `yaml:"containers"`
}
