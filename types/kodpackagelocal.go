/*
Copyright © 2026 Kod project Contributors
*/
package types

const (
	KodPackageLocalFormat        = "kod-package-local"
	KodPackageLocalFormatVersion = "1"
)

type KodPackageLocalPackage struct {
	Name          string   `yaml:"name"`
	Version       string   `yaml:"version"`
	Type          string   `yaml:"type"`
	Sources       []string `yaml:"sources,omitempty"`
	FormatVersion string   `yaml:"formatVersion"`
	SHA256        string   `yaml:"sha256"`
	Filename      string   `yaml:"filename"`
}

// KodPackageLocalWrapper records read-only metadata from a .kodoci wrapper
// without changing the wrapper manifest or layer bytes.
type KodPackageLocalWrapper struct {
	Filename          string `yaml:"filename"`
	ManifestDigest    string `yaml:"manifestDigest"`
	KodpkgLayerDigest string `yaml:"kodpkgLayerDigest"`
	Architecture      string `yaml:"architecture"`
}

type KodPackageLocalRegistry struct {
	Host    string `yaml:"host"`
	Project string `yaml:"project"`
}

// KodPackageLocalContainer mirrors a kod-package.yaml container entry and adds
// the populated local reference under local{registry,repository,tag,digest}.
type KodPackageLocalContainer struct {
	Registry   string         `yaml:"registry,omitempty"`
	Repository string         `yaml:"repository"`
	Tag        string         `yaml:"tag"`
	Digest     string         `yaml:"digest"`
	Local      ContainerImage `yaml:"local"`
}

// KodPackageLocalManifest describes kod-package-local.yaml, a separate overlay
// that preserves original-to-local container references without altering the
// immutable kod-package.yaml, .kodpkg or .kodoci bytes.
type KodPackageLocalManifest struct {
	Format        string                     `yaml:"format"`
	FormatVersion string                     `yaml:"formatVersion"`
	Created       string                     `yaml:"created"`
	Package       KodPackageLocalPackage     `yaml:"package"`
	Wrapper       *KodPackageLocalWrapper    `yaml:"wrapper,omitempty"`
	Registry      KodPackageLocalRegistry    `yaml:"registry"`
	Containers    []KodPackageLocalContainer `yaml:"containers"`
}
