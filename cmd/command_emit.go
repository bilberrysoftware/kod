/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"kod/internal"
	"kod/types"

	"github.com/ulikunitz/xz"
)

type deployEmitOptions struct {
	NoDigests        bool
	AllowLatestTag   bool
	CreateSecret     bool
	SkipInstall      bool
	HelmWait         bool
	Cleanup          bool
	NamespaceChanged bool
	RegistryChanged  bool
	ProjectChanged   bool
}

type emitPackage struct {
	root     string
	pkg      types.Package
	hints    types.HintsFile
	appMeta  *types.KodAppMetadata
	appLocal *types.KodPackageLocal
	isKodapp bool
	cleanup  func()
}

func runPopulateEmit(in populateInputs, noDigests, allowLatestTag bool) error {
	if err := validatePopulateInputs(in); err != nil {
		return err
	}
	if err := verifyPackageForCommand(in.PackagePath); err != nil {
		return fmt.Errorf("verifying input package: %w", err)
	}
	if strings.TrimSpace(in.ProjectFolder) == "" {
		in.ProjectFolder = "kod/containers"
	}
	absInput, err := filepath.Abs(in.PackagePath)
	if err != nil {
		return err
	}
	unpacked, err := unpackPackageForEmit(in.PackagePath)
	if err != nil {
		return err
	}
	defer unpacked.cleanup()
	pkg := unpacked.pkg
	if err := validateRequiredContainerArchives(unpacked.root, pkg.Containers); err != nil {
		return err
	}
	if err := validateContainerTagList(pkg.Containers, !noDigests, allowLatestTag); err != nil {
		return err
	}
	packageArch, err := internal.NormalizeArchitecture(pkg.Arch)
	if err != nil {
		return fmt.Errorf("package has invalid architecture: %w", err)
	}
	if packageArch == "multi" {
		return fmt.Errorf("package architecture \"multi\" is not a single target architecture")
	}
	targetOS := runtime.GOOS
	if suffixOS, suffixArch, ok := internal.ParsePlatformSuffix(filepath.Base(absInput)); ok {
		if suffixArch != packageArch {
			return fmt.Errorf("input filename records architecture %s but package metadata arch is %s", suffixArch, packageArch)
		}
		targetOS = suffixOS
	}
	stagingRoot, err := internal.PrepareCommandStaging(".", pkg.Name, pkg.Version, targetOS, packageArch)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(stagingRoot)
		}
	}()
	if err := internal.CopyCommandStagingTree(unpacked.root, stagingRoot); err != nil {
		return fmt.Errorf("preparing command staging: %w", err)
	}
	plan := &internal.CommandPlan{}
	regPath := normaliseRegistryHost(in.RegistryURL)
	for _, ctr := range pkg.Containers {
		ctrPath := containerArchivePath(stagingRoot, ctr)
		repoPath := populatedRepositoryPath(ctr, in.ProjectFolder)
		finalPath := regPath + "/" + repoPath + ":" + ctr.Tag
		plan.Add("skopeo", "copy", "docker-archive:"+ctrPath, "docker://"+finalPath, "--retry-times", "5")
	}
	if err := plan.Err(); err != nil {
		return err
	}
	if err := plan.WriteLines(os.Stdout); err != nil {
		return err
	}
	success = true
	return nil
}

func runDeployEmit(in deployInputs, opts deployEmitOptions) error {
	if err := validateDeployEmitCommon(in); err != nil {
		return err
	}
	if err := verifyPackageForCommand(in.PackagePath); err != nil {
		return fmt.Errorf("verifying input package: %w", err)
	}
	targetOS, targetArch, err := internal.ResolveTargetPlatform(in.TargetOS, in.TargetArch, in.TargetOSSet, in.TargetArchSet)
	if err != nil {
		return err
	}
	unpacked, err := unpackPackageForEmit(in.PackagePath)
	if err != nil {
		return err
	}
	defer unpacked.cleanup()
	pkg := unpacked.pkg
	if unpacked.isKodapp {
		meta := unpacked.appMeta
		if meta == nil || unpacked.appLocal == nil {
			return fmt.Errorf("missing .kodapp metadata")
		}
		if err := validateKodAppDeployFlags(*meta, opts.RegistryChanged, in.RegistryURL, opts.ProjectChanged, in.ProjectFolder, opts.NoDigests); err != nil {
			return err
		}
		if err := internal.ValidateKodAppMetadataAgainstPackage(meta, &pkg); err != nil {
			return fmt.Errorf("error validating .kodapp metadata against package: %w", err)
		}
		if err := internal.ValidateKodPackageLocalAgainstPackage(unpacked.appLocal, &pkg); err != nil {
			return fmt.Errorf("error validating .kodapp local overlay against package: %w", err)
		}
		if err := internal.ValidateDeployPlatform(pkg.Arch, in.PackagePath, targetOS, targetArch); err != nil {
			return err
		}
		if err := internal.ValidateDeployPlatform(pkg.Arch, meta.Package.Filename, targetOS, targetArch); err != nil {
			return err
		}
		if err := validateLocalOverlayContainerTags(*unpacked.appLocal, !opts.NoDigests, opts.AllowLatestTag); err != nil {
			return err
		}
	} else {
		if err := internal.ValidateDeployPlatform(pkg.Arch, in.PackagePath, targetOS, targetArch); err != nil {
			return err
		}
		if err := validateContainerTagList(pkg.Containers, !opts.NoDigests, opts.AllowLatestTag); err != nil {
			return err
		}
		if err := validateRequiredContainerArchives(unpacked.root, pkg.Containers); err != nil {
			return err
		}
	}
	if pkg.Type == "helmfile" {
		if err := validateHelmfileDeployFlags(opts.NamespaceChanged, in.DeploymentName); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(in.DeploymentName) == "" {
			return fmt.Errorf("-d/--deployment is required for helm packages")
		}
		if err := validateHelmReleaseName(in.DeploymentName); err != nil {
			return err
		}
	}
	namespacesDoc, err := internal.LoadNamespacesFromPackageDir(unpacked.root)
	if err != nil {
		return err
	}
	var dockerConfigPath string
	if opts.CreateSecret && len(in.AdditionalImagePullSecrets) > 0 {
		dockerConfigPath, err = emitDockerConfigPath()
		if err != nil {
			return err
		}
	}
	if opts.SkipInstall && unpacked.isKodapp {
		return nil
	}
	stagingRoot, err := internal.PrepareCommandStaging(".", pkg.Name, pkg.Version, targetOS, targetArch)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(stagingRoot)
		}
	}()
	if err := internal.CopyCommandStagingTree(unpacked.root, stagingRoot); err != nil {
		return fmt.Errorf("preparing command staging: %w", err)
	}

	projectFolder := in.ProjectFolder
	if strings.TrimSpace(projectFolder) == "" {
		projectFolder = "kod/containers"
	}
	regPath := normaliseRegistryHost(in.RegistryURL)
	var containerFileMap, fallbackTagPaths map[string]string
	var updatedHints types.HintsFile
	if !unpacked.isKodapp {
		updatedHints, containerFileMap, fallbackTagPaths = buildEmitHints(pkg, unpacked.hints, in.RegistryURL, projectFolder, stagingRoot)
	}

	var generatedValuesPath, statePath string
	if !opts.SkipInstall {
		generatedValuesPath = filepath.Join(stagingRoot, "charts", pkg.Name+"-"+pkg.Version+"-values.yaml")
		if pkg.Type == "helmfile" {
			if unpacked.isKodapp {
				chartHints, hintsErr := loadHelmfileChartHints(stagingRoot, pkg)
				if hintsErr != nil {
					return hintsErr
				}
				valuesDoc, loadErr := loadValuesFile(filepath.Join(stagingRoot, unpacked.appMeta.Values.File))
				if loadErr != nil {
					return fmt.Errorf("error reading .kodapp helmfile values file: %w", loadErr)
				}
				generatedValues, mapErr := writeHelmfileChartValuesFromMapping(stagingRoot, chartHints, valuesDoc, in.AdditionalImagePullSecrets)
				if mapErr != nil {
					return mapErr
				}
				statePath, err = writeOfflineHelmfile(stagingRoot, pkg, generatedValues)
				if err != nil {
					return err
				}
			} else {
				chartHints, hintsErr := splitHelmfileHints(stagingRoot, pkg, updatedHints)
				if hintsErr != nil {
					return hintsErr
				}
				generatedValues, _, valuesErr := writeHelmfileChartValuesFromHintsTo(stagingRoot, chartHints, containerFileMap, fallbackTagPaths, in.AdditionalImagePullSecrets, opts.NoDigests, os.Stderr)
				if valuesErr != nil {
					return valuesErr
				}
				statePath, err = writeOfflineHelmfile(stagingRoot, pkg, generatedValues)
				if err != nil {
					return err
				}
			}
		} else if unpacked.isKodapp {
			valuesFile, loadErr := loadValuesFile(filepath.Join(stagingRoot, unpacked.appMeta.Values.File))
			if loadErr != nil {
				return fmt.Errorf("error reading .kodapp values file: %w", loadErr)
			}
			applyPullSecretOverridesTo(valuesFile, unpacked.hints, in.AdditionalImagePullSecrets, os.Stderr)
			if writeErr := writeValuesFile(generatedValuesPath, valuesFile); writeErr != nil {
				return fmt.Errorf("error writing .kodapp deployment values file: %w", writeErr)
			}
		} else {
			valuesFile := generateDeploymentValuesTo(updatedHints, containerFileMap, fallbackTagPaths, in.AdditionalImagePullSecrets, opts.NoDigests, os.Stderr)
			if writeErr := writeValuesFile(generatedValuesPath, valuesFile); writeErr != nil {
				return fmt.Errorf("error writing values file: %w", writeErr)
			}
		}
	}

	plan := &internal.CommandPlan{}
	if !unpacked.isKodapp {
		for _, ctr := range pkg.Containers {
			ctrPath := containerArchivePath(stagingRoot, ctr)
			repoPath := populatedRepositoryPath(ctr, projectFolder)
			finalPath := regPath + "/" + repoPath + ":" + ctr.Tag
			plan.Add("skopeo", "copy", "docker-archive:"+ctrPath, "docker://"+finalPath, "--retry-times", "5")
		}
	}
	if opts.SkipInstall {
		if err := plan.Err(); err != nil {
			return err
		}
		if err := plan.WriteLines(os.Stdout); err != nil {
			return err
		}
		success = true
		return nil
	}

	identity := packageDeploymentIdentity(pkg, in.DeploymentName)
	emittedNamespaces := map[string]bool{}
	if namespacesDoc != nil {
		emitNamespaceCommands(plan, namespacesDoc.Namespaces, pkg, identity, emittedNamespaces)
	}
	if opts.CreateSecret {
		if len(in.AdditionalImagePullSecrets) == 0 {
			fmt.Fprintln(os.Stderr, "WARNING: Skipping secret creation as no -s secret option was provided as the name")
		} else {
			secretName := in.AdditionalImagePullSecrets[0]
			if pkg.Type == "helmfile" {
				seenReleaseNamespaces := map[string]bool{}
				for _, release := range pkg.Helmfile.Releases {
					ns := strings.TrimSpace(release.Namespace)
					if ns == "" {
						ns = "default"
					}
					if seenReleaseNamespaces[ns] {
						continue
					}
					seenReleaseNamespaces[ns] = true
					if ns != "default" && !emittedNamespaces[ns] {
						plan.Add("kubectl", "create", "namespace", ns)
						emittedNamespaces[ns] = true
					}
					emitSecretCommand(plan, secretName, ns, dockerConfigPath)
				}
			} else {
				emitSecretCommand(plan, secretName, in.Namespace, dockerConfigPath)
			}
		}
	}
	if pkg.Type == "helmfile" {
		args := []string{"helmfile", "sync", "--file", statePath, "--skip-deps", "--skip-refresh", "--concurrency", "1"}
		for _, valuesFile := range in.ValuesFiles {
			args = append(args, "--state-values-file", valuesFile)
		}
		plan.Add(args...)
	} else {
		chartPath := filepath.Join(stagingRoot, "charts", pkg.Name+"-"+pkg.Version)
		args := []string{"helm", "upgrade", "--install", in.DeploymentName, chartPath, "-n", in.Namespace, "--create-namespace"}
		count := 1
		for {
			vfName := filepath.Join(stagingRoot, "charts", fmt.Sprintf("%s-%s-values-%03d.yaml", pkg.Name, pkg.Version, count))
			if _, statErr := os.Stat(vfName); statErr != nil {
				break
			}
			args = append(args, "-f", vfName)
			count++
		}
		args = append(args, "-f", generatedValuesPath)
		for _, valuesFile := range in.ValuesFiles {
			args = append(args, "-f", valuesFile)
		}
		if opts.HelmWait {
			args = append(args, "--wait")
		}
		plan.Add(args...)
	}
	if err := plan.Err(); err != nil {
		return err
	}
	if err := plan.WriteLines(os.Stdout); err != nil {
		return err
	}
	success = true
	return nil
}

func runDestroyEmit(in destroyInputs) error {
	if err := validateDestroyEmitCommon(in); err != nil {
		return err
	}
	unpacked, err := unpackPackageForEmit(in.PackagePath)
	if err != nil {
		return err
	}
	defer unpacked.cleanup()
	pkg := unpacked.pkg
	if unpacked.isKodapp && unpacked.appMeta != nil && unpacked.appLocal != nil {
		if err := internal.ValidateKodAppMetadataAgainstPackage(unpacked.appMeta, &pkg); err != nil {
			return fmt.Errorf("error validating .kodapp metadata against package: %w", err)
		}
		if err := internal.ValidateKodPackageLocalAgainstPackage(unpacked.appLocal, &pkg); err != nil {
			return fmt.Errorf("error validating .kodapp local overlay against package: %w", err)
		}
	}
	if pkg.Type == "helmfile" {
		if err := validateHelmfileDeployFlags(in.NamespaceSet, in.DeploymentName); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(in.DeploymentName) == "" {
			return fmt.Errorf("-d/--deployment is required for helm packages")
		}
		if err := validateHelmReleaseName(in.DeploymentName); err != nil {
			return err
		}
	}
	identity := packageDeploymentIdentity(pkg, in.DeploymentName)
	plan := &internal.CommandPlan{}
	if pkg.Type == "helmfile" {
		targetOS := runtime.GOOS
		if suffixOS, _, ok := internal.ParsePlatformSuffix(filepath.Base(in.PackagePath)); ok {
			targetOS = suffixOS
		}
		packageArch, archErr := internal.NormalizeArchitecture(pkg.Arch)
		if archErr != nil {
			return fmt.Errorf("package has invalid architecture: %w", archErr)
		}
		stagingRoot, stageErr := internal.PrepareCommandStaging(".", pkg.Name, pkg.Version, targetOS, packageArch)
		if stageErr != nil {
			return stageErr
		}
		success := false
		defer func() {
			if !success {
				_ = os.RemoveAll(stagingRoot)
			}
		}()
		if copyErr := internal.CopyCommandStagingTree(unpacked.root, stagingRoot); copyErr != nil {
			return fmt.Errorf("preparing command staging: %w", copyErr)
		}
		statePath, stateErr := writeOfflineHelmfile(stagingRoot, pkg, nil)
		if stateErr != nil {
			return stateErr
		}
		args := []string{"helmfile", "destroy", "--file", statePath, "--skip-deps", "--skip-refresh", "--concurrency", "1"}
		for _, valuesFile := range in.ValuesFiles {
			args = append(args, "--state-values-file", valuesFile)
		}
		plan.Add(args...)
		success = true
	} else {
		plan.Add("helm", "uninstall", in.DeploymentName, "--namespace", in.Namespace, "--ignore-not-found")
	}
	selector := types.NamespaceManagedByLabel + "=" + types.NamespaceManagedByValue +
		"," + types.NamespaceNameLabel + "=" + pkg.Name +
		"," + types.NamespaceInstanceLabel + "=" + identity
	plan.Add("kubectl", "delete", "namespace", "-l", selector, "--wait=true")
	if err := plan.Err(); err != nil {
		return err
	}
	return plan.WriteLines(os.Stdout)
}

func validateDeployEmitCommon(in deployInputs) error {
	if _, _, err := internal.ResolveTargetPlatform(in.TargetOS, in.TargetArch, in.TargetOSSet, in.TargetArchSet); err != nil {
		return err
	}
	if strings.TrimSpace(in.PackagePath) == "" {
		return fmt.Errorf("-p/--package is required (path to a .kodpkg, .kodoci or .kodapp file)")
	}
	lower := strings.ToLower(strings.TrimSpace(in.PackagePath))
	isKodapp := strings.HasSuffix(lower, ".kodapp")
	if !isKodapp && !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodoci") {
		return fmt.Errorf("-p/--package %q must end with .kodpkg, .kodoci or .kodapp", in.PackagePath)
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg", ".kodoci", ".kodapp"); err != nil {
		return err
	}
	if err := validateNamespaceName(in.Namespace); err != nil {
		return err
	}
	if !isKodapp && strings.TrimSpace(in.RegistryURL) == "" {
		return fmt.Errorf("-r/--registry is required when deploying a .kodpkg or .kodoci file")
	}
	if strings.TrimSpace(in.RegistryURL) != "" {
		if err := validateRegistryURLValue(in.RegistryURL, "-r/--registry"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(in.ProjectFolder) != "" {
		if err := validateProjectPathValue(in.ProjectFolder, "-j/--project"); err != nil {
			return err
		}
	}
	if err := validateValuesFilesInput(in.ValuesFiles, "-f/--values"); err != nil {
		return err
	}
	if err := validateImagePullSecretNames(in.AdditionalImagePullSecrets); err != nil {
		return err
	}
	return nil
}

func validateDestroyEmitCommon(in destroyInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return fmt.Errorf("-p/--package is required (path to a .kodpkg, .kodoci or .kodapp file)")
	}
	lower := strings.ToLower(strings.TrimSpace(in.PackagePath))
	if !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodoci") && !strings.HasSuffix(lower, ".kodapp") {
		return fmt.Errorf("-p/--package %q must end with .kodpkg, .kodoci or .kodapp", in.PackagePath)
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg", ".kodoci", ".kodapp"); err != nil {
		return err
	}
	if err := validateNamespaceName(in.Namespace); err != nil {
		return err
	}
	if err := validateValuesFilesInput(in.ValuesFiles, "-f/--values"); err != nil {
		return err
	}
	return nil
}

func unpackPackageForEmit(packagePath string) (*emitPackage, error) {
	lower := strings.ToLower(strings.TrimSpace(packagePath))
	if strings.HasSuffix(lower, ".kodapp") {
		tempDir, err := os.MkdirTemp("", "kod-emit-kodapp-*")
		if err != nil {
			return nil, err
		}
		cleanup := func() { _ = os.RemoveAll(tempDir) }
		app, err := internal.ExtractKodApp(packagePath, tempDir)
		if err != nil {
			cleanup()
			return nil, err
		}
		pkg, hints, err := loadPackageAndHintsQuiet(app.RootFolder)
		if err != nil {
			cleanup()
			return nil, err
		}
		meta := app.Metadata
		local := app.Local
		return &emitPackage{root: app.RootFolder, pkg: pkg, hints: hints, appMeta: &meta, appLocal: &local, isKodapp: true, cleanup: cleanup}, nil
	}
	resolved, cleanupInput, err := resolveKodpkgInput(packagePath)
	if err != nil {
		return nil, err
	}
	tempDir, err := os.MkdirTemp("", "kod-emit-kodpkg-*")
	if err != nil {
		cleanupInput()
		return nil, err
	}
	cleanup := func() {
		cleanupInput()
		_ = os.RemoveAll(tempDir)
	}
	root, err := extractKodpkgForEmit(resolved, tempDir)
	if err != nil {
		cleanup()
		return nil, err
	}
	pkg, hints, err := loadPackageAndHintsQuiet(root)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &emitPackage{root: root, pkg: pkg, hints: hints, cleanup: cleanup}, nil
}

func extractKodpkgForEmit(packagePath, destDir string) (string, error) {
	file, err := os.Open(packagePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	reader, err := xz.NewReader(file)
	if err != nil {
		return "", fmt.Errorf("opening .kodpkg xz stream: %w", err)
	}
	tr := tar.NewReader(reader)
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", fmt.Errorf("reading .kodpkg archive: %w", nextErr)
		}
		if header.Typeflag == tar.TypeXHeader || header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		clean, cleanErr := cleanEmitArchivePath(header.Name)
		if cleanErr != nil {
			return "", cleanErr
		}
		if clean == "" {
			continue
		}
		destPath := filepath.Join(destDir, filepath.FromSlash(clean))
		rel, relErr := filepath.Rel(destDir, destPath)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", fmt.Errorf("unsafe .kodpkg path %q", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return "", err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return "", err
			}
			mode := os.FileMode(0o644)
			if header.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, createErr := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if createErr != nil {
				return "", createErr
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return "", copyErr
			}
			if closeErr != nil {
				return "", closeErr
			}
		default:
			return "", fmt.Errorf("unsupported .kodpkg entry type for %q", header.Name)
		}
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return "", fmt.Errorf(".kodpkg archive must contain one top-level directory")
	}
	return filepath.Join(destDir, entries[0].Name()), nil
}

func cleanEmitArchivePath(raw string) (string, error) {
	if strings.ContainsRune(raw, '\x00') || strings.Contains(raw, `\`) || strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("unsafe archive entry %q", raw)
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive entry %q escapes the archive root", raw)
	}
	return clean, nil
}

func buildEmitHints(pkg types.Package, hints types.HintsFile, registryURL, projectFolder, stagingRoot string) (types.HintsFile, map[string]string, map[string]string) {
	updated := hints
	updated.Images = append([]types.ContainerImageHint(nil), hints.Images...)
	containerFileMap := map[string]string{}
	fallbackTagPaths := map[string]string{}
	regPath := normaliseRegistryHost(registryURL)
	for _, ctr := range pkg.Containers {
		repoPath := populatedRepositoryPath(ctr, projectFolder)
		finalPath := regPath + "/" + repoPath + ":" + ctr.Tag
		containerFileMap[finalPath] = containerArchivePath(stagingRoot, ctr)
		fallbackTagPaths[regPath+"/"+repoPath] = ctr.Tag
		for hIdx, hint := range updated.Images {
			if hint.PackagedImage.Registry == ctr.Registry && hint.PackagedImage.Tag == ctr.Tag && hint.PackagedImage.Repository == ctr.Repository {
				hint.PackagedImage.Registry = regPath
				hint.PackagedImage.Repository = repoPath
				hint.PackagedImage.Tag = ctr.Tag
				if ctr.Digest != "" {
					hint.PackagedImage.Digest = ctr.Digest
				}
				if ctr.Digests != nil {
					hint.PackagedImage.Digests = cloneContainerDigestsLocal(ctr.Digests)
				}
				updated.Images[hIdx] = hint
				continue
			}
			if hint.PackagedImage.Registry == ctr.Registry && hint.PackagedImage.Repository == ctr.Repository && !internal.ContainerVersionExists(pkg.Containers, hint.PackagedImage) {
				hint.PackagedImage.Registry = regPath
				hint.PackagedImage.Repository = repoPath
				hint.PackagedImage.Tag = ctr.Tag
				if ctr.Digest != "" {
					hint.PackagedImage.Digest = ctr.Digest
				}
				if ctr.Digests != nil {
					hint.PackagedImage.Digests = cloneContainerDigestsLocal(ctr.Digests)
				}
				updated.Images[hIdx] = hint
			}
		}
	}
	return updated, containerFileMap, fallbackTagPaths
}

func emitNamespaceCommands(plan *internal.CommandPlan, entries []types.NamespaceConfig, pkg types.Package, identity string, emitted map[string]bool) {
	for _, entry := range entries {
		plan.Add("kubectl", "create", "namespace", entry.Name)
		if emitted != nil {
			emitted[entry.Name] = true
		}
		if len(entry.Labels) > 0 {
			args := []string{"kubectl", "label", "namespace", entry.Name}
			for _, key := range sortedStringMapKeys(entry.Labels) {
				args = append(args, key+"="+entry.Labels[key])
			}
			args = append(args, "--overwrite")
			plan.Add(args...)
		}
		if len(entry.Annotations) > 0 {
			args := []string{"kubectl", "annotate", "namespace", entry.Name}
			for _, key := range sortedStringMapKeys(entry.Annotations) {
				args = append(args, key+"="+entry.Annotations[key])
			}
			args = append(args, "--overwrite")
			plan.Add(args...)
		}
		plan.Add("kubectl", "label", "namespace", entry.Name,
			types.NamespaceManagedByLabel+"="+types.NamespaceManagedByValue,
			types.NamespaceNameLabel+"="+pkg.Name,
			types.NamespaceInstanceLabel+"="+identity,
			"--overwrite")
		plan.Add("kubectl", "annotate", "namespace", entry.Name,
			types.NamespacePackageVersionAnnotation+"="+pkg.Version,
			"--overwrite")
	}
}

func sortedStringMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func emitDockerConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory for Docker config: %w", err)
	}
	dockerConfigPath := filepath.Join(home, ".docker", "config.json")
	info, err := os.Stat(dockerConfigPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("Docker config file %s is missing or not readable; provide ~/.docker/config.json before emitting --create-secret commands", dockerConfigPath)
	}
	return dockerConfigPath, nil
}

func emitSecretCommand(plan *internal.CommandPlan, secretName, namespace, dockerConfigPath string) {
	plan.Add("kubectl", "create", "secret", "docker-registry", secretName,
		"--from-file=.dockerconfigjson="+dockerConfigPath,
		"-n", namespace)
}
