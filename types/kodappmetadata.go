/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

// KodAppMetadataPackage records only the package provenance fields that are
// not present in kod-package.yaml or kod-package-local.yaml.
type KodAppMetadataPackage struct {
	Filename      string `yaml:"filename"`
	FormatVersion string `yaml:"formatVersion"`
	SHA256        string `yaml:"sha256"`
}

// KodAppMetadataWrapper records read-only metadata from a .kodoci wrapper
// without rewriting the wrapper manifest or layer bytes.
type KodAppMetadataWrapper struct {
	Filename          string `yaml:"filename"`
	ManifestDigest    string `yaml:"manifestDigest"`
	KodpkgLayerDigest string `yaml:"kodpkgLayerDigest"`
}

// KodAppMetadata is the minimal kod-app.yaml delta for a .kodapp deployment
// record. Package identity and container mappings come from the preserved
// kod-package.yaml and kod-package-local.yaml files.
type KodAppMetadata struct {
	Format             string                 `yaml:"format"`
	FormatVersion      string                 `yaml:"formatVersion"`
	SignatureAlgorithm string                 `yaml:"signatureAlgorithm,omitempty"`
	Arch               string                 `yaml:"arch,omitempty"`
	Created            string                 `yaml:"created"`
	Creator            KodAppCreator          `yaml:"creator"`
	Package            KodAppMetadataPackage  `yaml:"package"`
	Wrapper            *KodAppMetadataWrapper `yaml:"wrapper,omitempty"`
	Registry           KodAppRegistry         `yaml:"registry"`
	Values             KodAppValues           `yaml:"values"`
}
