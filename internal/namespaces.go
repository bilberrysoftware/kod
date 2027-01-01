/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"kod/types"

	"gopkg.in/yaml.v3"
)

var (
	namespaceNamePattern       = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	namespaceLabelNamePattern  = regexp.MustCompile(`^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$`)
	namespaceLabelValuePattern = regexp.MustCompile(`^([A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?)?$`)
	namespacePrefixPattern     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

// NamespaceOwnership records the package and deployment identity used for
// Kod-created namespace labels and the package-version annotation.
type NamespaceOwnership struct {
	PackageName        string
	PackageVersion     string
	DeploymentIdentity string
}

// ValidateNamespaceName validates a Kubernetes namespace name.
func ValidateNamespaceName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("namespace name must not be empty")
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("namespace name %q must not start or end with whitespace", name)
	}
	if len(name) > 63 || !namespaceNamePattern.MatchString(name) {
		return fmt.Errorf("namespace name %q is not a valid Kubernetes namespace name (lowercase DNS-1123 label, maximum 63 characters)", name)
	}
	return nil
}

func validateKubernetesQualifiedName(key string) error {
	if key == "" {
		return errors.New("name must not be empty")
	}
	parts := strings.Split(key, "/")
	if len(parts) > 2 {
		return errors.New("must contain at most one slash")
	}
	name := parts[0]
	if len(parts) == 2 {
		prefix := parts[0]
		name = parts[1]
		if prefix == "" || len(prefix) > 253 || !namespacePrefixPattern.MatchString(prefix) {
			return fmt.Errorf("DNS prefix %q is invalid", prefix)
		}
	}
	if name == "" || len(name) > 63 || !namespaceLabelNamePattern.MatchString(name) {
		return fmt.Errorf("name segment %q is invalid", name)
	}
	return nil
}

func validateNamespaceLabelValue(value string) error {
	if len(value) > 63 || !namespaceLabelValuePattern.MatchString(value) {
		return fmt.Errorf("label value %q is invalid", value)
	}
	return nil
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func findMappingValueNode(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for idx := 0; idx+1 < len(node.Content); idx += 2 {
		if node.Content[idx].Value == key {
			return node.Content[idx+1]
		}
	}
	return nil
}

func validateNamespaceNodeTypes(data []byte) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	if len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}
	for _, field := range []string{"format", "formatVersion"} {
		if fieldNode := findMappingValueNode(doc, field); fieldNode != nil && (fieldNode.Kind != yaml.ScalarNode || fieldNode.Tag != "!!str") {
			return fmt.Errorf("%s must be a string", field)
		}
	}
	namespacesNode := findMappingValueNode(doc, "namespaces")
	if namespacesNode == nil {
		return nil
	}
	if namespacesNode.Kind != yaml.SequenceNode {
		return errors.New("namespaces must be a list")
	}
	for idx, entry := range namespacesNode.Content {
		if entry.Kind != yaml.MappingNode {
			return fmt.Errorf("namespace entry %d must be a mapping", idx+1)
		}
		namespaceName := ""
		if nameNode := findMappingValueNode(entry, "name"); nameNode != nil {
			if nameNode.Kind != yaml.ScalarNode || nameNode.Tag != "!!str" {
				return fmt.Errorf("namespace entry %d name must be a string", idx+1)
			}
			namespaceName = nameNode.Value
		}
		label := fmt.Sprintf("entry %d", idx+1)
		if namespaceName != "" {
			label = fmt.Sprintf("%q", namespaceName)
		}
		for _, field := range []string{"labels", "annotations"} {
			fieldNode := findMappingValueNode(entry, field)
			if fieldNode == nil {
				continue
			}
			if fieldNode.Kind != yaml.MappingNode {
				return fmt.Errorf("namespace %s %s must be a mapping of strings to strings", label, field)
			}
			for item := 0; item+1 < len(fieldNode.Content); item += 2 {
				keyNode := fieldNode.Content[item]
				valueNode := fieldNode.Content[item+1]
				if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
					return fmt.Errorf("namespace %s %s key must be a string", label, field)
				}
				if valueNode.Kind != yaml.ScalarNode || valueNode.Tag != "!!str" {
					return fmt.Errorf("namespace %s %s %q value must be a string", label, field, keyNode.Value)
				}
			}
		}
	}
	return nil
}

// ValidateNamespacesBytes parses and validates kod-namespaces.yaml without
// rewriting the supplied bytes.
func ValidateNamespacesBytes(data []byte) (types.NamespacesFile, error) {
	doc := types.NamespacesFile{}
	if err := validateNamespaceNodeTypes(data); err != nil {
		return doc, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return doc, errors.New("kod-namespaces file is empty")
		}
		return doc, fmt.Errorf("invalid kod-namespaces YAML: %w", err)
	}
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return doc, errors.New("kod-namespaces file must contain a single YAML document")
		}
		return doc, fmt.Errorf("invalid kod-namespaces YAML: %w", err)
	}
	if doc.Format != types.KodNamespacesFormat {
		return doc, fmt.Errorf("unsupported kod-namespaces format %q (want %q)", doc.Format, types.KodNamespacesFormat)
	}
	if doc.FormatVersion != types.KodNamespacesFormatVersion {
		return doc, fmt.Errorf("unsupported kod-namespaces formatVersion %q (want %q)", doc.FormatVersion, types.KodNamespacesFormatVersion)
	}
	if len(doc.Namespaces) == 0 {
		return doc, errors.New("kod-namespaces file must contain a non-empty namespaces list")
	}
	seen := map[string]struct{}{}
	for idx := range doc.Namespaces {
		entry := &doc.Namespaces[idx]
		if err := ValidateNamespaceName(entry.Name); err != nil {
			return doc, fmt.Errorf("namespace entry %d: %w", idx+1, err)
		}
		if _, exists := seen[entry.Name]; exists {
			return doc, fmt.Errorf("namespace %q is duplicated", entry.Name)
		}
		seen[entry.Name] = struct{}{}
		for _, key := range []string{types.NamespaceManagedByLabel, types.NamespaceNameLabel, types.NamespaceInstanceLabel} {
			if _, exists := entry.Labels[key]; exists {
				return doc, fmt.Errorf("namespace %q label %q is reserved for Kod ownership", entry.Name, key)
			}
		}
		for _, key := range sortedMapKeys(entry.Labels) {
			if err := validateKubernetesQualifiedName(key); err != nil {
				return doc, fmt.Errorf("namespace %q label key %q is invalid: %w", entry.Name, key, err)
			}
			if err := validateNamespaceLabelValue(entry.Labels[key]); err != nil {
				return doc, fmt.Errorf("namespace %q label %q: %w", entry.Name, key, err)
			}
		}
		for _, key := range sortedMapKeys(entry.Annotations) {
			if strings.HasPrefix(key, types.NamespaceOwnershipPrefix) {
				return doc, fmt.Errorf("namespace %q annotation %q is reserved for Kod ownership", entry.Name, key)
			}
			if err := validateKubernetesQualifiedName(key); err != nil {
				return doc, fmt.Errorf("namespace %q annotation key %q is invalid: %w", entry.Name, key, err)
			}
		}
	}
	return doc, nil
}

// LoadNamespacesFile reads and validates a kod-namespaces.yaml file and returns
// the original bytes unchanged.
func LoadNamespacesFile(path string) (types.NamespacesFile, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return types.NamespacesFile{}, nil, fmt.Errorf("failed reading namespaces file %q: %w", path, err)
	}
	doc, err := ValidateNamespacesBytes(data)
	if err != nil {
		return types.NamespacesFile{}, data, fmt.Errorf("invalid namespaces file %q: %w", path, err)
	}
	return doc, data, nil
}

// LoadNamespacesFromPackageDir returns the validated namespace configuration
// from a package or .kodapp root folder, or nil when the optional file is absent.
func LoadNamespacesFromPackageDir(packageDir string) (*types.NamespacesFile, error) {
	path := filepath.Join(packageDir, types.KodNamespacesFileName)
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed checking namespaces file %q: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("namespaces file %q is a directory", path)
	}
	doc, _, err := LoadNamespacesFile(path)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func runKubectl(args []string) error {
	cmd := exec.Command("kubectl", args...)
	fmt.Println("Executing", cmd.String())
	var output SaveOutput
	output.NoEchoToStdOut = true
	cmd.Stdout = &output
	cmd.Stderr = &output
	ConfigureCommand(cmd)
	if err := cmd.Run(); err != nil {
		return WrapCIError(fmt.Errorf("kubectl %s failed: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(output.String())), "provide KUBECONFIG and non-interactive cluster credentials before running with --ci")
	}
	return nil
}

func namespaceExistsForSetup(name string) (bool, error) {
	cmd := exec.Command("kubectl", "get", "namespace", name, "--ignore-not-found", "-o", "name")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	ConfigureCommand(cmd)
	if err := cmd.Run(); err != nil {
		return false, WrapCIError(fmt.Errorf("kubectl get namespace %q failed: %v: %s", name, err, strings.TrimSpace(stderr.String())), "provide KUBECONFIG and non-interactive cluster credentials before running with --ci")
	}
	return strings.TrimSpace(stdout.String()) != "", nil
}

// ApplyNamespaceConfiguration creates missing namespaces in file order and
// applies user labels/annotations plus Kod ownership metadata. Existing
// namespaces are left completely unchanged.
func ApplyNamespaceConfiguration(entries []types.NamespaceConfig, ownership NamespaceOwnership) error {
	for _, entry := range entries {
		exists, err := namespaceExistsForSetup(entry.Name)
		if err != nil {
			return err
		}
		if exists {
			fmt.Println("Namespace", entry.Name, "already exists; leaving it unchanged")
			continue
		}
		if err := runKubectl([]string{"create", "namespace", entry.Name}); err != nil {
			return fmt.Errorf("failed creating namespace %q: %w", entry.Name, err)
		}
		if len(entry.Labels) > 0 {
			args := []string{"label", "namespace", entry.Name}
			for _, key := range sortedMapKeys(entry.Labels) {
				args = append(args, key+"="+entry.Labels[key])
			}
			args = append(args, "--overwrite")
			if err := runKubectl(args); err != nil {
				return fmt.Errorf("failed labelling namespace %q: %w", entry.Name, err)
			}
		}
		if len(entry.Annotations) > 0 {
			args := []string{"annotate", "namespace", entry.Name}
			for _, key := range sortedMapKeys(entry.Annotations) {
				args = append(args, key+"="+entry.Annotations[key])
			}
			args = append(args, "--overwrite")
			if err := runKubectl(args); err != nil {
				return fmt.Errorf("failed annotating namespace %q: %w", entry.Name, err)
			}
		}
		ownershipLabels := []string{
			"label", "namespace", entry.Name,
			types.NamespaceManagedByLabel + "=" + types.NamespaceManagedByValue,
			types.NamespaceNameLabel + "=" + ownership.PackageName,
			types.NamespaceInstanceLabel + "=" + ownership.DeploymentIdentity,
			"--overwrite",
		}
		if err := runKubectl(ownershipLabels); err != nil {
			return fmt.Errorf("failed applying Kod ownership labels to namespace %q: %w", entry.Name, err)
		}
		if err := runKubectl([]string{
			"annotate", "namespace", entry.Name,
			types.NamespacePackageVersionAnnotation + "=" + ownership.PackageVersion,
			"--overwrite",
		}); err != nil {
			return fmt.Errorf("failed applying Kod ownership annotation to namespace %q: %w", entry.Name, err)
		}
	}
	return nil
}

func namespaceOwnershipSelector(ownership NamespaceOwnership) string {
	return types.NamespaceManagedByLabel + "=" + types.NamespaceManagedByValue +
		"," + types.NamespaceNameLabel + "=" + ownership.PackageName +
		"," + types.NamespaceInstanceLabel + "=" + ownership.DeploymentIdentity
}

// DeleteOwnedNamespaces deletes only namespaces carrying the full Kod
// ownership label selector for this package and deployment identity.
func DeleteOwnedNamespaces(ownership NamespaceOwnership) error {
	selector := namespaceOwnershipSelector(ownership)
	cmd := exec.Command("kubectl", "get", "namespaces", "-l", selector, "-o", "name")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	ConfigureCommand(cmd)
	fmt.Println("Executing", cmd.String())
	if err := cmd.Run(); err != nil {
		return WrapCIError(fmt.Errorf("failed listing Kod-owned namespaces: %v: %s", err, strings.TrimSpace(stderr.String())), "provide KUBECONFIG and non-interactive cluster credentials before running with --ci")
	}
	for _, line := range strings.Split(stdout.String(), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		name = strings.TrimPrefix(name, "namespace/")
		if name == "" {
			continue
		}
		fmt.Println("Deleting namespace", name)
		if err := runKubectl([]string{"delete", "namespace", name, "--wait=true"}); err != nil {
			return fmt.Errorf("failed deleting namespace %q: %w", name, err)
		}
	}
	return nil
}
