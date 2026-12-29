/*
Copyright © 2026 Kod project Contributors
*/
package types

// KodPackageLocalContainer mirrors a container entry in kod-package.yaml and
// adds the populated local reference under local{registry,repository,tag,digest}.
type KodPackageLocalContainer struct {
	Registry   string         `yaml:"registry,omitempty"`
	Repository string         `yaml:"repository"`
	Tag        string         `yaml:"tag"`
	Digest     string         `yaml:"digest"`
	Local      ContainerImage `yaml:"local"`
}

// KodPackageLocal mirrors the kernel shape of kod-package.yaml (types.Package)
// with local container references added per container entry. It intentionally
// carries no format metadata, package file digest or wrapper fields; those live
// in kodapp.yaml.
type KodPackageLocal struct {
	Type       string                     `yaml:"type"`
	Name       string                     `yaml:"name"`
	Version    string                     `yaml:"version"`
	Sources    []string                   `yaml:"sources,omitempty"`
	Containers []KodPackageLocalContainer `yaml:"containers,omitempty"`
}
