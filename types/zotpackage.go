/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package types

const (
	KodZotFormat        = "kod-zot"
	KodZotFormatVersion = "1"
)

type ZotPlatform struct {
	OS   string `yaml:"os"`
	Arch string `yaml:"arch"`
}

type ZotBinary struct {
	Path             string `yaml:"path"`
	Source           string `yaml:"source"`
	SourceURL        string `yaml:"sourceUrl,omitempty"`
	SourceChecksum   string `yaml:"sourceChecksum,omitempty"`
	ChecksumVerified bool   `yaml:"checksumVerified"`
	SHA256           string `yaml:"sha256"`
	Licence          string `yaml:"licence"`
}

type ZotVersion struct {
	Version string    `yaml:"version"`
	Server  ZotBinary `yaml:"server"`
	CLI     ZotBinary `yaml:"cli"`
}

type ZotConfigDefaults struct {
	ListenAddress string `yaml:"listenAddress"`
	Port          int    `yaml:"port"`
	StorageRoot   string `yaml:"storageRoot"`
	TLSCert       string `yaml:"tlsCert"`
	TLSKey        string `yaml:"tlsKey"`
}

type ZotConfig struct {
	Template string            `yaml:"template"`
	Defaults ZotConfigDefaults `yaml:"defaults"`
}

type ZotLicences struct {
	Detected []string `yaml:"detected,omitempty"`
	Files    []string `yaml:"files,omitempty"`
	Warnings []string `yaml:"warnings,omitempty"`
}

type ZotManifest struct {
	Format             string      `yaml:"format"`
	FormatVersion      string      `yaml:"formatVersion"`
	SignatureAlgorithm string      `yaml:"signatureAlgorithm,omitempty"`
	Platform           ZotPlatform `yaml:"platform"`
	Zot                ZotVersion  `yaml:"zot"`
	Config             ZotConfig   `yaml:"config"`
	Licences           ZotLicences `yaml:"licences"`
}
