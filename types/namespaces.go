/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

const (
	NamespaceManagedByLabel           = "app.kubernetes.io/managed-by"
	NamespaceManagedByValue           = "kod"
	NamespaceNameLabel                = "app.kubernetes.io/name"
	NamespaceInstanceLabel            = "app.kubernetes.io/instance"
	NamespaceOwnershipPrefix          = "kod.bilberrysoftware.com/"
	NamespacePackageVersionAnnotation = "kod.bilberrysoftware.com/package-version"
)

// NamespaceConfig describes one namespace and the user-supplied labels and
// annotations to apply when Kod creates it.
type NamespaceConfig struct {
	Name        string            `yaml:"name"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
}

// NamespacesFile is the persisted kod-namespaces.yaml format.
type NamespacesFile struct {
	Format        string            `yaml:"format"`
	FormatVersion string            `yaml:"formatVersion"`
	Namespaces    []NamespaceConfig `yaml:"namespaces"`
}
