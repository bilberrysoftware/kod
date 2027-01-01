/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

// HelmfilePackage records the ordered release topology for a single packaged
// Helmfile. The original Helmfile is preserved under File; Charts describes the
// unique packaged charts and Releases records the ordered installable entries.
type HelmfilePackage struct {
	File        string            `yaml:"file"`
	Environment string            `yaml:"environment,omitempty"`
	Selectors   []string          `yaml:"selectors,omitempty"`
	Charts      []HelmfileChart   `yaml:"charts"`
	Releases    []HelmfileRelease `yaml:"releases"`
}

type HelmfileChart struct {
	Key     string `yaml:"key"`
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type HelmfileRelease struct {
	Name            string   `yaml:"name"`
	Namespace       string   `yaml:"namespace,omitempty"`
	CreateNamespace bool     `yaml:"createNamespace,omitempty"`
	ChartKey        string   `yaml:"chartKey"`
	ChartRef        string   `yaml:"chartRef,omitempty"`
	ChartVersion    string   `yaml:"chartVersion,omitempty"`
	Values          []string `yaml:"values,omitempty"`
}

// DeploySpec records the explicit ordered installable entries for a package.
// For Helmfile packages this is the planning deploy:list contract; it is
// optional and normally omitted for single-chart packages.
type DeploySpec struct {
	List []DeployListEntry `yaml:"list"`
}

type DeployListEntry struct {
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
	Chart     string `yaml:"chart"`
	Version   string `yaml:"version"`
}
