/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package types

const (
	KodToolsFormat        = "kod-tools"
	KodToolsFormatVersion = "1"
)

type ToolsPlatform struct {
	OS   string `yaml:"os"`
	Arch string `yaml:"arch"`
}

type ToolsManifestTool struct {
	Name             string   `yaml:"name"`
	Required         bool     `yaml:"required"`
	Version          string   `yaml:"version"`
	Source           string   `yaml:"source"`
	SourceURL        string   `yaml:"sourceUrl,omitempty"`
	SourceChecksum   string   `yaml:"sourceChecksum,omitempty"`
	ChecksumVerified bool     `yaml:"checksumVerified"`
	Path             string   `yaml:"path"`
	SHA256           string   `yaml:"sha256"`
	Licence          string   `yaml:"licence"`
	LicenceFiles     []string `yaml:"licenceFiles,omitempty"`
	Warnings         []string `yaml:"warnings,omitempty"`
	SignatureURLs    []string `yaml:"signatureUrls,omitempty"`
}

type ToolsLicences struct {
	Detected []string `yaml:"detected,omitempty"`
	Warnings []string `yaml:"warnings,omitempty"`
}

type ToolsManifest struct {
	Format             string              `yaml:"format"`
	FormatVersion      string              `yaml:"formatVersion"`
	SignatureAlgorithm string              `yaml:"signatureAlgorithm,omitempty"`
	Platform           ToolsPlatform       `yaml:"platform"`
	Tools              []ToolsManifestTool `yaml:"tools"`
	Licences           ToolsLicences       `yaml:"licences"`
}
