/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"kod/types"
	"os"
	"path/filepath"
	"reflect"

	"gopkg.in/yaml.v3"
)

func MergeMaps(a, b map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(a))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		if v, ok := v.(map[string]interface{}); ok {
			if bv, ok := out[k]; ok {
				if bv, ok := bv.(map[string]interface{}); ok {
					out[k] = MergeMaps(bv, v)
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}

/**
 * Processes a single source chart folder into a temporary location as the main chart folder
 */
func ProcessChartFolder(valuesFiles []string, rootPackageFolder string, isRootPackage bool, chartFolder string, copyRequired bool, resultToPopulate *types.HelmChartProcessingResult) (string, types.HelmChart, error) {
	return processChartFolder(valuesFiles, nil, nil, nil, rootPackageFolder, isRootPackage, chartFolder, copyRequired, resultToPopulate)
}

// ProcessChartFolderWithDetectionValues behaves like ProcessChartFolder, but
// also merges detectionValueFiles and detectionValueMaps into the values used
// for image detection without copying them into the packaged chart. Helmfile
// packaging uses this so release values files can supply pinning values without
// changing how Helmfile preserves and applies those files at deploy time.
func ProcessChartFolderWithDetectionValues(valuesFiles []string, detectionValueFiles []string, detectionValueMaps []map[string]interface{}, rootPackageFolder string, isRootPackage bool, chartFolder string, copyRequired bool, resultToPopulate *types.HelmChartProcessingResult) (string, types.HelmChart, error) {
	return processChartFolder(valuesFiles, detectionValueFiles, detectionValueMaps, nil, rootPackageFolder, isRootPackage, chartFolder, copyRequired, resultToPopulate)
}

// ProcessChartFolderWithOptions behaves like ProcessChartFolderWithDetectionValues
// and also merges extraHintFiles custom hints before any chart-local
// kod-hints*.yaml files. .kodinfo and Helmfile chartKodinfos hints use this.
func ProcessChartFolderWithOptions(valuesFiles []string, detectionValueFiles []string, detectionValueMaps []map[string]interface{}, extraHintFiles []string, rootPackageFolder string, isRootPackage bool, chartFolder string, copyRequired bool, resultToPopulate *types.HelmChartProcessingResult) (string, types.HelmChart, error) {
	return processChartFolder(valuesFiles, detectionValueFiles, detectionValueMaps, extraHintFiles, rootPackageFolder, isRootPackage, chartFolder, copyRequired, resultToPopulate)
}

func processChartFolder(valuesFiles []string, detectionValueFiles []string, detectionValueMaps []map[string]interface{}, extraHintFiles []string, rootPackageFolder string, isRootPackage bool, chartFolder string, copyRequired bool, resultToPopulate *types.HelmChartProcessingResult) (string, types.HelmChart, error) {
	// See if the Chart.yaml file exists, error if not
	folder, err := os.Stat(chartFolder)
	if err != nil {
		fmt.Println(chartFolder, "does not exist")
		os.Exit(1)
	}
	if !folder.IsDir() {
		fmt.Println("Chart folder", chartFolder, "is not a directory")
		os.Exit(1)
	}
	chartYaml := filepath.Join(chartFolder, "Chart.yaml")
	chartYamlFile, err := os.Stat(chartYaml)
	if err != nil {
		fmt.Println(chartYaml, "does not exist")
		os.Exit(1)
	}
	if chartYamlFile.IsDir() {
		fmt.Println(chartYaml, "is a directory and not a YAML file")
		os.Exit(1)
	}
	// Now read the YAML, and save the name and version information
	fileBytes, err := os.ReadFile(chartYaml)
	if err != nil {
		fmt.Println("File cannot be read", err)
		os.Exit(1)
	}
	var chartDef = types.HelmChart{}
	err = yaml.Unmarshal(fileBytes, &chartDef)
	if err != nil {
		fmt.Println("Error parsing Helm Chart definition", err)
		os.Exit(1)
	}
	// Default to acting like a subchart copy
	tempPath := rootPackageFolder
	chartAndVersion := fmt.Sprintf("%s-%s", chartDef.Name, chartDef.Version)
	if isRootPackage {
		// Now print what we've found
		fmt.Println(fmt.Sprintf("Packaging chart. name: '%s', version: '%s', appVersion: `%s`",
			chartDef.Name, chartDef.Version, chartDef.AppVersion))
		// Create temporary folder based on chart name and version
		folderName := "kod-package-" + chartAndVersion
		tempPath = filepath.Join(os.TempDir(), folderName)
		rootPackageFolder = tempPath
		if err := os.RemoveAll(tempPath); err != nil {
			fmt.Println("Error cleaning temp folder", err)
			os.Exit(1)
		}
		err = os.MkdirAll(tempPath, os.ModePerm)
		if err != nil {
			fmt.Println("Error creating temp folder", err)
			os.Exit(1)
		}
	}

	// Determine the container images required
	// Read the values YAML file and look for common properties
	valuesMap := make(map[string]interface{})
	valuesPath := filepath.Join(chartFolder, "values.yaml")
	valuesFile, err := os.Stat(valuesPath)
	if err != nil {
		fmt.Println(valuesPath, "does not exist")
		os.Exit(1)
	}
	if valuesFile.IsDir() {
		fmt.Println(valuesPath, "is a directory and not a YAML file")
		os.Exit(1)
	}
	valuesYaml, err := os.ReadFile(valuesPath)
	if err != nil {
		fmt.Println(valuesYaml, "could not be read", err)
		os.Exit(1)
	}
	err = yaml.Unmarshal(valuesYaml, &valuesMap)
	if err != nil {
		fmt.Println(valuesPath, "could not be parsed", err)
		os.Exit(1)
	}

	// Create charts folder
	chartsPath := filepath.Join(rootPackageFolder, "charts")
	// Don't copy if folder already exists
	_, err = os.Stat(chartsPath)
	if err != nil {
		err = os.MkdirAll(chartsPath, os.ModePerm)
	}

	// Now merge in any additional values files
	wd, err := os.Getwd()
	if err != nil {
		fmt.Println("Error fetching present working directory", err)
		os.Exit(1)
	}
	commentedHints := types.HintsFile{
		Format:        types.KodHintsFormat,
		FormatVersion: types.KodHintsFormatVersion,
		ChartRef:      types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version},
	}
	commentedContainers := []types.ContainerImage{}
	for valuesIdx, extraValuesPath := range valuesFiles {
		newValuesMap := make(map[string]interface{})
		valuesPath := extraValuesPath
		if !filepath.IsAbs(valuesPath) {
			valuesPath = filepath.Join(wd, valuesPath)
		}
		valuesFile, err := os.Stat(valuesPath)
		if err != nil {
			fmt.Println("Extra values files path does not exist. Skipping.", valuesPath, "details:", err)
			continue
		}
		if valuesFile.IsDir() {
			fmt.Println(valuesPath, "is a directory and not a YAML file. Skipping")
			continue
		}
		valuesYaml, err := os.ReadFile(valuesPath)
		if err != nil {
			fmt.Println(valuesPath, "could not be read. Skipping", err)
			continue
		}
		err = yaml.Unmarshal(valuesYaml, &newValuesMap)
		if err != nil {
			fmt.Println(valuesPath, "could not be parsed. Skipping", err)
			continue
		}
		if isRootPackage {
			parsedHints, parsedContainers, parseErr := ParseCommentedValuesImageHints(chartDef, valuesYaml)
			if parseErr != nil {
				fmt.Println("Error reading commented image hints from values file:", valuesPath, "error:", parseErr)
				os.Exit(1)
			}
			commentedHints.Images = append(commentedHints.Images, parsedHints.Images...)
			commentedHints.ImagePullSecrets = append(commentedHints.ImagePullSecrets, parsedHints.ImagePullSecrets...)
			commentedContainers = append(commentedContainers, parsedContainers...)
		}
		valuesMap = MergeMaps(valuesMap, newValuesMap)

		// Now copy file into charts folder, and rename
		valuesTargetPath := filepath.Join(chartsPath, fmt.Sprintf("%s-values-%03d.yaml", chartAndVersion, valuesIdx+1))
		err = os.WriteFile(valuesTargetPath, valuesYaml, os.ModePerm)
		if err != nil {
			fmt.Println("Error copying values file:", valuesPath, "to:", valuesTargetPath, "error:", err)
			os.Exit(1)
		}
	}

	for _, detectionValuePath := range detectionValueFiles {
		detectionBytes, readErr := os.ReadFile(detectionValuePath)
		if readErr != nil {
			return "", chartDef, fmt.Errorf("failed to read detection values file %q: %w", detectionValuePath, readErr)
		}
		detectionMap := map[string]interface{}{}
		if unmarshalErr := yaml.Unmarshal(detectionBytes, &detectionMap); unmarshalErr != nil {
			return "", chartDef, fmt.Errorf("failed to parse detection values file %q: %w", detectionValuePath, unmarshalErr)
		}
		valuesMap = MergeMaps(valuesMap, detectionMap)
	}
	for _, detectionMap := range detectionValueMaps {
		if detectionMap != nil {
			valuesMap = MergeMaps(valuesMap, detectionMap)
		}
	}
	valuesMap = NormaliseInternalDefaultsWrapper(valuesMap)

	// Create hints file for all that we learn about the container images used by this chart
	hints := types.HintsFile{
		Format:        types.KodHintsFormat,
		FormatVersion: types.KodHintsFormatVersion,
		ChartRef: types.HelmChartReference{
			Name:    chartDef.Name,
			Version: chartDef.Version,
		},
		Images: []types.ContainerImageHint{},
	}

	// Now look for various common image config locations
	// Option 1. Helm create default single container values.yaml elements
	vImageEl := valuesMap["image"]
	if vImageEl != nil {
		if vImage, ok := vImageEl.(map[string]interface{}); ok {
			err = FindContainerImagesByImageChildValues(chartDef, "image", &vImage, &resultToPopulate.Containers, &hints)
			if err != nil {
				fmt.Println("Error finding image child elements in values.yaml", err)
				os.Exit(1)
			}
		}
	}
	// End Option 1.

	// Option 2. Underneath any element in values.yaml with a parent called .*[iI]mage:
	fmt.Println("Searching for any element named '.*[iI]mage'...")
	err = FindContainerImagesByImageTagSearch(chartDef, "", &valuesMap, &resultToPopulate.Containers, &hints)
	if err != nil {
		fmt.Println("Error finding container images by depth first values.yaml search", err)
		os.Exit(1)
	}
	// End Option 2.

	// Option 3. Try a global imageRegistry and imageNamespace, and a local COMPONENT.image.name
	// This matches cert-manager
	fmt.Println("Searching for top level imageRegistry and imageRepository|imageNamespace...")
	err = FindContainerImagesByGlobalRegistryAndComponentName(chartDef, "", &valuesMap, &resultToPopulate.Containers, &hints)
	if err != nil {
		fmt.Println("Error finding container images by global imageRegistry and component image.name", err)
		os.Exit(1)
	}
	// End Option 3.

	// Add image declarations found in commented -f values files, reusing the same methods.
	if len(commentedHints.Images) > 0 || len(commentedContainers) > 0 {
		hints.Images = append(hints.Images, commentedHints.Images...)
		hints.ImagePullSecrets = append(hints.ImagePullSecrets, commentedHints.ImagePullSecrets...)
		resultToPopulate.Containers = append(resultToPopulate.Containers, commentedContainers...)
	}

	// Legacy imageName/imageTag component sections (including initContainerImageTag).
	if err := FindContainerImagesByImageNameAndTag(chartDef, "", &valuesMap, &resultToPopulate.Containers, &hints); err != nil {
		fmt.Println("Error finding container images by imageName/imageTag values", err)
		os.Exit(1)
	}

	// Istio-style short image names composed with hub and tag (including global.proxy.image).
	if err := FindContainerImagesByHubTagScalarImage(chartDef, "", &valuesMap, &resultToPopulate.Containers, &hints); err != nil {
		fmt.Println("Error finding container images by hub/tag scalar image values", err)
		os.Exit(1)
	}

	// Snake_case image_name/image_version components and image_pull_secrets arrays.
	if err := FindContainerImagesBySnakeCaseImageName(chartDef, "", &valuesMap, &resultToPopulate.Containers, &hints); err != nil {
		fmt.Println("Error finding container images by snake_case image_name values", err)
		os.Exit(1)
	}

	// Apply a non-empty global.imageRegistry override to the discovered images.
	globalRegistry := FindGlobalImageRegistryOverride(valuesMap)
	if globalRegistry != "" {
		if IsNestedGlobalImageRegistryOverride(valuesMap) {
			ApplyNestedGlobalImageRegistryOverride(globalRegistry, &resultToPopulate.Containers, &hints)
		} else {
			ApplyGlobalImageRegistryOverride(globalRegistry, &resultToPopulate.Containers, &hints)
		}
	}

	// Now search for ImagePullSecrets
	fmt.Println("Searching for imagePullSecrets...")
	globalEl := valuesMap["global"]
	if globalEl != nil {
		global := globalEl.(map[string]interface{})
		ipsEl := global["imagePullSecrets"]
		if ipsEl != nil {
			ipsh := types.SecretHint{}
			ipsh.PackagedSecrets = []types.SecretReference{}

			fmt.Println(" - Found global.imagePullSecrets")
			// Option 1a. It's an array of strings as per K8s specification
			// This is if it has a value specified. It will be an empty interface{} if blank (which is the norm)
			if reflect.TypeOf(ipsEl) == reflect.TypeOf([]string{}) {
				fmt.Println("DEBUG: got string or interface (blank) array for global.imagePullSecrets")
				ips := ipsEl.([]string)
				for _, secretRef := range ips {
					ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: secretRef})
				}
				//} else {
				//	hints.ImagePullSecrets.PackagedSecrets = []string{}
				ipsh.SecretArrayPath = "global.imagePullSecrets"
				hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
			}
			// Option 1b. It's an empty string array, which comes back as an interface array
			if reflect.TypeOf(ipsEl) == reflect.TypeOf([]interface{}{}) {
				fmt.Println("DEBUG: got array of interface{} for global.imagePullSecrets")
				// Must be a blank imagePullSecrets
				ipsh.SecretArrayPath = "global.imagePullSecrets"
				hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
			}

			// Option 2. It's a single secret name with an enabling flag
			// Ensure type is map[string]interface{}{}, otherwise check for 'enabled' boolean and 'name'(which may not exist) - NiFiKop operator
			if reflect.TypeOf(ipsEl) == reflect.TypeOf(map[string]interface{}{}) {
				fmt.Println("DEBUG: got map[string]interface for global.imagePullSecrets")
				ipsNonArray := ipsEl.(map[string]interface{})

				nameEl := ipsNonArray["name"]
				if nameEl != nil {
					ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: nameEl.(string)})
				}
				ipsh.SecretNamePath = "global.imagePullSecrets.name"

				enabledEl := ipsNonArray["enabled"]
				if enabledEl != nil {
					ipsh.EnabledFlagPath = "global.imagePullSecrets.enabled"
				}

				hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
			}
		}
	}

	// Note: Some charts like loki have a 'global' element, but imagePullSecrets is not under it, being instead still at the top level
	ipsEl := valuesMap["imagePullSecrets"]
	if ipsEl != nil {
		ipsh := types.SecretHint{}
		ipsh.PackagedSecrets = []types.SecretReference{}

		fmt.Println(" - Found top level imagePullSecrets")
		// Option 1a. It's an array of strings as per K8s specification
		// This is if it has a value specified. It will be an empty interface{} if blank (which is the norm)
		fmt.Println("DEBUG: type of imagePulLSecrets:", reflect.TypeOf(ipsEl).String())
		if reflect.TypeOf(ipsEl) == reflect.TypeOf([]string{}) {
			fmt.Println("DEBUG: got string or interface (blank) array for imagePullSecrets")
			ips := ipsEl.([]string)
			for _, secretRef := range ips {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: secretRef})
			}
			ipsh.SecretArrayPath = "imagePullSecrets"
			hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
		}
		// Option 1b. It's an empty string array, which comes back as an interface array
		if reflect.TypeOf(ipsEl) == reflect.TypeOf([]interface{}{}) {
			fmt.Println("DEBUG: got array of interface{} for imagePullSecrets")
			// Must be a blank imagePullSecrets
			ipsh.SecretArrayPath = "imagePullSecrets"
			hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
		}

		// Option 2. It's a single secret name with an enabling flag
		// Ensure type is map[string]interface{}{}, otherwise check for 'enabled' boolean and 'name'(which may not exist) - NiFiKop operator
		if reflect.TypeOf(ipsEl) == reflect.TypeOf(map[string]interface{}{}) {
			fmt.Println("DEBUG: got map[string]interface for imagePullSecrets")
			ipsNonArray := ipsEl.(map[string]interface{})

			nameEl := ipsNonArray["name"]
			if nameEl != nil {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: nameEl.(string)})
			}
			ipsh.SecretNamePath = "imagePullSecrets.name"

			enabledEl := ipsNonArray["enabled"]
			if enabledEl != nil {
				ipsh.EnabledFlagPath = "imagePullSecrets.enabled"
			}

			hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
		}
	}

	if deploymentEl, ok := valuesMap["deployment"].(map[string]interface{}); ok {
		if ipsEl, ok := deploymentEl["imagePullSecrets"]; ok && ipsEl != nil {
			fmt.Println(" - Found deployment.imagePullSecrets")
			AppendImagePullSecretsHint(ipsEl, "deployment.imagePullSecrets", &hints)
		}
	}
	ApplyImagePullSecretTemplateFormat(chartFolder, &hints)

	// Copy the Chart folder into a subfolder
	fmt.Println("Copying the helm chart...")
	chartCopyPath := filepath.Join(rootPackageFolder, "charts", chartAndVersion)
	// Don't copy if folder already exists
	_, err = os.Stat(chartCopyPath)
	if err == nil {
		fmt.Println("Chart exists, skipping copy of", chartAndVersion)
		copyRequired = false
	}
	//} else {
	err = os.MkdirAll(chartCopyPath, os.ModePerm)
	if err != nil {
		fmt.Println("Error copying chart to temporary folder:", chartCopyPath, "error:", err)
		os.Exit(1)
	}
	// Don't copy if we're a subchart, as that's already been done for us
	if copyRequired {
		err = os.CopyFS(chartCopyPath, os.DirFS(chartFolder))
		if err != nil {
			fmt.Println("Error copying chart to temporary folder from:", chartFolder, "to:", chartCopyPath, "error:", err)
			os.Exit(1)
		}
	}
	// For each dependency in MYCHART/charts/MYDEPENDENCY, read its Chart.yaml, and move it to the MYKOD/charts folder, replacing with a sym link to the right version
	// Note: VERSION comes from the PARENT Chart.yaml file only, not the subchart Chart.yaml file
	// Do this recursively for each chart
	// Now pull in each of their container images
	// Note: Always processing sub chart folder even if it already exists, as we need to know the hintsfile for the children
	for _, dep := range chartDef.Dependencies {
		resolved, resolveErr := ResolveSubchartDependency(chartCopyPath, dep)
		if resolveErr != nil {
			fmt.Println("Error resolving dependency chart:", resolveErr)
			os.Exit(1)
		}
		fmt.Println("  Processing dependency:", resolved.PackageKey, "source folder:", resolved.SourceDirName, "exact version:", resolved.ExactVersion)
		// create new versioned folder
		newDepNameAndVersion := resolved.PackageFolderName
		newDepFolder := filepath.Join(tempPath, "charts", newDepNameAndVersion)
		// TODO verify this folder exists - we know helm pull creates it, but against a flat file system it probably won't be created! We may have to cd MYCHARTFOLDER; helm dependency update to create them
		//err = os.MkdirAll(newDepFolder, os.ModePerm)
		//if err != nil {
		//	fmt.Println("Error creating subchart target folder:", newDepFolder, "error:", err)
		//	os.Exit(1)
		//}

		// Copy into the folder
		depSrcPath := resolved.SourcePath
		err = os.CopyFS(newDepFolder, os.DirFS(depSrcPath))
		if err != nil {
			fmt.Println("Error copying subchart to temporary folder from:", depSrcPath, "to:", newDepFolder, "error:", err)
			os.Exit(1)
		}
		// Remove the old folder
		err = os.RemoveAll(depSrcPath)
		if err != nil {
			fmt.Println("Error removing subchart from:", depSrcPath, err)
			os.Exit(1)
		}
		// Create a relative symlink
		symLinkRelPath := "../../" + newDepNameAndVersion
		err = os.Symlink(symLinkRelPath, depSrcPath)
		if err != nil {
			fmt.Println("Error creating subchart symlink to temporary folder. Actual path", newDepFolder, "symlink relative path:", symLinkRelPath, "dependency source path:", depSrcPath, "error:", err)
			os.Exit(1)
		}

		// Now process each child folder for its dependent container images (recursive call)
		absPath, err := filepath.Abs(rootPackageFolder)
		if err != nil {
			fmt.Println("Error getting absolute path for chart at:", rootPackageFolder, "error:", err)
			os.Exit(1)
		}
		absSubPath, err := filepath.Abs(newDepFolder)
		if err != nil {
			fmt.Println("Error getting absolute path for subchart at:", newDepFolder, "error:", err)
			os.Exit(1)
		}
		childResult := types.HelmChartProcessingResult{}
		_, _, err = processChartFolder(valuesFiles, detectionValueFiles, detectionValueMaps, nil, absPath, false, absSubPath, false, &childResult)
		if err != nil {
			fmt.Println("Error processing helm subchart:", newDepNameAndVersion, "error:", err)
			os.Exit(1)
		}
		// Use the dependency alias (or name) for parent values/hints mapping.
		childResult.HintsFile.ChartRef.Name = resolved.PackageKey
		resultToPopulate.Children = append(resultToPopulate.Children, childResult)
	}
	//}
	if globalRegistry != "" {
		ApplyGlobalImageRegistryOverrideToChildren(globalRegistry, resultToPopulate)
	}

	// Copy hints file over
	if isRootPackage {
		// include subcharts in hints file
		FlattenHintsToParent(&hints, resultToPopulate, "")
		NormaliseDependencyGlobalHints(&hints, HasRootGlobalImagePullSecretsHint(&hints), globalRegistry != "")
	}
	extraCustomHints, extraCustomHintFiles, extraHintErr := LoadCustomHintsFromPaths(extraHintFiles, chartDef)
	if extraHintErr != nil {
		return "", chartDef, fmt.Errorf("error loading extra custom hints files: %w", extraHintErr)
	}
	localCustomHints, localCustomHintFiles, customHintErr := LoadCustomHintsFiles(chartFolder, chartDef)
	if customHintErr != nil {
		fmt.Println("Error loading custom hints files:", customHintErr)
		os.Exit(1)
	}
	customHints := CombineCustomHints(extraCustomHints, localCustomHints)
	customHintFiles := append(extraCustomHintFiles, localCustomHintFiles...)
	if len(customHintFiles) > 0 {
		fmt.Println(" - Found custom hints files for chart:", chartAndVersion, "count:", len(customHintFiles))
		if err := CopyCustomHintsFilesToPackage(rootPackageFolder, chartAndVersion, customHintFiles); err != nil {
			fmt.Println("Error copying custom hints files to package:", err)
			os.Exit(1)
		}
	}
	if len(customHints.Images) > 0 || len(customHints.ImagePullSecrets) > 0 || len(customHints.IgnoreImages) > 0 {
		MergeCustomHints(&hints, &resultToPopulate.Containers, customHints)
	}
	if len(customHints.IgnoreImages) > 0 {
		hints.Images = FilterIgnoredContainerImageHints(hints.Images, customHints.IgnoreImages)
		FilterIgnoredImagesInResult(resultToPopulate, customHints.IgnoreImages)
	}
	hints.Images = DeduplicateContainerImageHints(hints.Images)
	hintsFileName := filepath.Join(rootPackageFolder, "charts", chartAndVersion+"-hints.yaml")
	_, err = os.Stat(hintsFileName)
	if err == nil {
		// File exists
		fmt.Println(" - Hints file already exists for chart, skipping. Chart:", chartAndVersion)
	} else {
		fmt.Println(" - Writing hints file for chart:", chartAndVersion)
		fmt.Println(" - Number of container images in hints file:", len(hints.Images))
		hintsBytes, err := yaml.Marshal(hints)
		if err != nil {
			fmt.Println("Error marshaling hints file", err)
			os.Exit(1)
		}
		err = os.WriteFile(hintsFileName, hintsBytes, os.ModePerm)
		if err != nil {
			fmt.Println("Error writing hints file", err)
			os.Exit(1)
		}
	}

	resultToPopulate.HintsFile = hints

	return rootPackageFolder, chartDef, nil

}

/*
 * Flattens all helm chart results in all children into the root HintsFile specified.
 * This allows deploy to override deep chart dependencies from a single root values file.
 * Note: We only do this for each root chart, we don't generate them for intermediate charts that both are and have subcharts.
 *       This is due to the way helm applies dependency values into subcharts from a single deploy on the root chart.
 */
func FlattenHintsToParent(rootHints *types.HintsFile, result *types.HelmChartProcessingResult, parentPath string) {
	for _, child := range result.Children {
		newParentPath := parentPath + "." + child.HintsFile.ChartRef.Name
		if "" == parentPath {
			newParentPath = child.HintsFile.ChartRef.Name
		}
		FlattenHintsToParent(rootHints, &child, newParentPath)
	}
	if "" != parentPath {
		for _, hint := range result.HintsFile.Images {
			rootHints.Images = append(rootHints.Images, types.ContainerImageHint{
				ParentPath:     parentPath + "." + hint.ParentPath,
				RegistryPath:   hint.RegistryPath,
				RepositoryPath: hint.RepositoryPath,
				TagPath:        hint.TagPath,
				DigestPath:     hint.DigestPath,
				PackagedImage:  hint.PackagedImage,
			})
		}
		for _, secretHint := range result.HintsFile.ImagePullSecrets {
			prefixed := types.SecretHint{PackagedSecrets: secretHint.PackagedSecrets}
			if secretHint.SecretArrayPath != "" {
				prefixed.SecretArrayPath = parentPath + "." + secretHint.SecretArrayPath
			}
			if secretHint.SecretNamePath != "" {
				prefixed.SecretNamePath = parentPath + "." + secretHint.SecretNamePath
			}
			if secretHint.EnabledFlagPath != "" {
				prefixed.EnabledFlagPath = parentPath + "." + secretHint.EnabledFlagPath
			}
			rootHints.ImagePullSecrets = append(rootHints.ImagePullSecrets, prefixed)
		}
		for _, ignore := range result.HintsFile.IgnoreImages {
			if !containsContainerImage(rootHints.IgnoreImages, ignore) {
				rootHints.IgnoreImages = append(rootHints.IgnoreImages, ignore)
			}
		}
	}
}

func PopulateContainerList(containerList *types.ContainerImageList, helmResultTree *types.HelmChartProcessingResult) {
	// Add our containers first
	for cidx, ctr := range helmResultTree.Containers {
		found := false
		for imgidx, img := range containerList.Containers {
			justFound := (ctr.Registry == img.Registry) && (ctr.Repository == img.Repository) &&
				((ctr.Tag != "" && ctr.Tag == img.Tag) || ( /* Implied: ctr.Tag == "" && */ ctr.Digest != "" && ctr.Digest == img.Digest))
			found = found || justFound
			if justFound && ctr.Registry == "" {
				fmt.Println("WARNING: Found empty container registry reference. Defaulting to docker.io for repository:", ctr.Repository)
				ctr.Registry = "docker.io"
				img.Registry = "docker.io"
				containerList.Containers[imgidx] = img
				helmResultTree.Containers[cidx] = ctr
			}
		}
		if !found {
			containerList.Containers = append(containerList.Containers, ctr)
		}
	}
	// Now add sub chart images
	for _, child := range helmResultTree.Children {
		PopulateContainerList(containerList, &child)
	}
}
