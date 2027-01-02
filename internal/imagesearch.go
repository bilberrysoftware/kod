/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"kod/types"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func imageValueAsString(value interface{}) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

/*
 * Find a container image reference directly below the given values.yaml element
 */
func FindContainerImagesByImageChildValues(chartDef types.HelmChart, parentPath string, parent *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	vImage := *parent

	hint := types.ContainerImageHint{
		ParentPath: parentPath,
		//RegistryPath:   vImageRegistryStr,
		//RepositoryPath  vImageRepositoryStr
		//TagPath:        vImageTagStr,
		//DigestPath:     vImageDigestStr,
		//PackagedImage:  ctrObj,
	}
	// check for 'registry' first
	vImageRegistry := vImage["registry"]     // TODO change this to be more dynamic in future versions
	vImageRepository := vImage["repository"] // TODO change this to be more dynamic in future versions
	vImageRegistryStr := ""
	if vImageRepository != nil {
		vImageRepositoryStr := imageValueAsString(vImageRepository)
		if vImageRepositoryStr != "" {
			hint.RepositoryPath = "repository" // TODO change this to be more dynamic in future versions

			vImageDigest := vImage["digest"] // TODO change this to be more dynamic in future versions
			vImageDigestStr := ""
			if vImageDigest == nil {
				// take the last part from repository after the @, if specified, otherwise leave as ""
				idx := strings.LastIndex(vImageRepositoryStr, "@")
				if idx != -1 {
					vImageRepositoryStr = vImageRepositoryStr[:idx]
					vImageDigestStr = vImageRepositoryStr[idx+1:]
					hint.DigestPath = "repository.@"
				}
			} else {
				vImageDigestStr = imageValueAsString(vImageDigest)
				hint.DigestPath = "digest"
			}
			vImageDefaultRegistry := imageValueAsString(vImage["defaultRegistry"])
			if (vImageRegistry == nil || imageValueAsString(vImageRegistry) == "") && vImageDefaultRegistry != "" {
				// Kyverno-style image blocks leave registry unset and declare a
				// defaultRegistry fallback alongside the repository and tag.
				vImageRegistryStr = vImageDefaultRegistry
				hint.RegistryPath = "defaultRegistry"
			} else if vImageRegistry == nil {
				hint.RegistryPath = "repository./"
				// Get Registry from the first part of repository if it looks like a URL, OR default to docker.io
				idx := strings.Index(vImageRepositoryStr, "/")
				if idx != -1 {
					strToCompare := vImageRepositoryStr[:idx]
					fqdnRE := regexp.MustCompile("^[a-zA-Z0-9._-]+[a-zA-Z0-9](\\.[a-zA-Z0-9._-]+[a-zA-Z0-9])+$")
					// Ensure the first part is NOT an FQDN before we set to docker.io
					if fqdnRE.MatchString(strToCompare) {
						// Arriving here means the registry tag does not exist, but the first part of repository is an FQDN
						// Still a repository with a registry path in it
						vImageRegistryStr = vImageRepositoryStr[:idx]
						vImageRepositoryStr = vImageRepositoryStr[idx+1:]
					} else {
						// Arriving here means the registry tag does not exist, and the first part of repository is missing a registry FQDN
						fmt.Println(" - WARNING: registry path is not specified, so setting to docker.io and assuming it's overridden in the repository tag path of:", vImageRepositoryStr)
						vImageRegistryStr = "docker.io"
						//vImageRegistryStr = vImageRepositoryStr[:idx]
						//vImageRepositoryStr = vImageRepositoryStr[idx+1:]
						//hint.RegistryPath = "repository./"
					}
				} else {
					// Arriving here means that the registry tag does not exist, and the repository string doesn't include an FQDN
					// vImageRegistry isn't in repository either - so default to docker.io, and assume the override is in repository
					fmt.Println(" - WARNING: registry path is not specified, so setting to docker.io and assuming it's overridden in the repository tag path of:", vImageRepositoryStr)
					vImageRegistryStr = "docker.io"
					//hint.RegistryPath = "repository./"
				}
			} else {
				vImageRegistryStr = imageValueAsString(vImageRegistry)
				hint.RegistryPath = "registry"
				// It's possible to have a blank registry but have the registry in the repository flag (See prometheus/pushgateway)
				if "" == vImageRegistryStr {
					idx := strings.Index(vImageRepositoryStr, "/")
					if idx != -1 {
						// Ensure the first part is NOT an FQDN before we set to docker.io
						strToCompare := vImageRepositoryStr[:idx]
						fqdnRE := regexp.MustCompile("^[a-zA-Z0-9._-]+[a-zA-Z0-9](\\.[a-zA-Z0-9._-]+[a-zA-Z0-9])+$")
						if fqdnRE.MatchString(strToCompare) {
							// Still a repository with a registry path in it
							vImageRegistryStr = vImageRepositoryStr[:idx]
							vImageRepositoryStr = vImageRepositoryStr[idx+1:]
							//hint.RegistryPath = "repository./"
							hint.PackagedImage.Registry = vImageRegistryStr
							hint.PackagedImage.Repository = vImageRepositoryStr
						} else {
							// vImageRegistry isn't in repository either - so default to docker.io, and assume the override is in repository
							fmt.Println(" - WARNING: registry path is not specified, so setting to docker.io and assuming it's overridden in the repository tag path of:", vImageRepositoryStr)
							vImageRegistryStr = "docker.io"
							hint.PackagedImage.Registry = "docker.io"
							//hint.RegistryPath = "repository./"
						}
					}
				}
			}
			vImageTag := vImage["tag"] // TODO change this to be more dynamic in future versions
			vImageTagKey := "tag"
			if imageValueAsString(vImageTag) == "" {
				// Some charts use a sibling release field (for example OPA Gatekeeper)
				if releaseTag := vImage["release"]; releaseTag != nil && imageValueAsString(releaseTag) != "" {
					vImageTag = releaseTag
					vImageTagKey = "release"
				}
			}
			vImageTagStr := ""
			if vImageTag == nil {
				// Get Tag from the last part of the repository (now that we've removed digest
				idx := strings.LastIndex(vImageRepositoryStr, ":")
				if idx != -1 {
					vImageTagStr = vImageRepositoryStr[:idx]
					vImageRepositoryStr = vImageRepositoryStr[idx+1:]
					hint.TagPath = "repository.:"
				}
			} else {
				vImageTagStr = imageValueAsString(vImageTag)
				hint.TagPath = vImageTagKey
			}
			// Last catch all for tag
			if vImageTagStr == "" {
				fmt.Println("WARNING: no version tag found for container. Defaulting to 'Chart.appVersion' for", vImageRepositoryStr)
				//vImageTagStr = "latest"
				// default to Chart.AppVersion when this is blank in the values file
				vImageTagStr = chartDef.AppVersion
				// TODO Consider specifying a target version of "sha256-SHAVALUE" when this happens, to avoid CIS Benchmark issues on deployment
			}
			fmt.Println(fmt.Sprintf("- Found container image: '%s/%s:%s@%s' at path '%s'", vImageRegistryStr, vImageRepositoryStr, vImageTagStr, vImageDigestStr, parentPath))
			ctrObj := types.ContainerImage{
				Registry:   vImageRegistryStr,
				Repository: vImageRepositoryStr,
				Tag:        vImageTagStr,
				Digest:     vImageDigestStr,
			}
			*containers = append(*containers, ctrObj) // TODO verify that this works OK with dereferencing
			// Save the value mappings of this information so we can override the correct parameters on deployment of the package

			hint.PackagedImage = ctrObj
			hints.Images = append(hints.Images, hint)

			if crdRepo := imageValueAsString(vImage["crdRepository"]); crdRepo != "" {
				// Gatekeeper-style sibling CRD repository image sharing the release tag.
				crdRegistry := "docker.io"
				crdRepository := crdRepo
				if idx := strings.Index(crdRepo, "/"); idx != -1 {
					first := crdRepo[:idx]
					fqdnRE := regexp.MustCompile(`^[a-zA-Z0-9._-]+[a-zA-Z0-9](\.[a-zA-Z0-9._-]+[a-zA-Z0-9])+$`)
					if fqdnRE.MatchString(first) {
						crdRegistry = first
						crdRepository = crdRepo[idx+1:]
					}
				}
				crdTag := imageValueAsString(vImage["release"])
				if crdTag == "" {
					crdTag = chartDef.AppVersion
				}
				crdCtr := types.ContainerImage{Registry: crdRegistry, Repository: crdRepository, Tag: crdTag}
				*containers = append(*containers, crdCtr)
				hints.Images = append(hints.Images, types.ContainerImageHint{
					ParentPath:     parentPath,
					RegistryPath:   "crdRepository./",
					RepositoryPath: "crdRepository",
					TagPath:        "release",
					PackagedImage:  crdCtr,
				})
			}
		}
	}

	// Some charts use an image block containing per-component child maps, for
	// example Keda's image.{keda,metricsApiServer,webhooks}.{registry,repository,tag}.
	// If the image block itself has no repository, treat nested component maps
	// as image blocks and discover them deterministically.
	if vImageRepository == nil || imageValueAsString(vImageRepository) == "" {
		keys := make([]string, 0, len(vImage))
		for key := range vImage {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			childMap, ok := vImage[key].(map[string]interface{})
			if !ok || imageValueAsString(childMap["repository"]) == "" {
				continue
			}
			child := childMap
			childPath := key
			if parentPath != "" {
				childPath = parentPath + "." + key
			}
			if err := FindContainerImagesByImageChildValues(chartDef, childPath, &child, containers, hints); err != nil {
				return err
			}
		}
	}

	return nil
}

/*
 * Search for a potential container image parent by matching its name to .*[iI]mage$, and trying to add containers from within it.
 * To begin a search at the top element, pass parentPath as the empty string ""
 */
func FindContainerImagesByImageTagSearch(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	var imageTag = regexp.MustCompile(`.*[iI]mage$`)
	targetType := reflect.TypeOf(*valuesMap)
	for key, value := range *valuesMap {
		if value != nil {
			if reflect.TypeOf(value) == targetType {
				// Calculate value's full key path
				valuePath := parentPath
				if valuePath != "" {
					valuePath += "."
				}
				valuePath += key

				// Check if this key matches, and don't process sub keys if it does
				if imageTag.MatchString(key) {
					// This is possible if the element exists but has a nil value
					el := value.(map[string]interface{})
					err := FindContainerImagesByImageChildValues(chartDef, valuePath, &el, containers, hints)
					if err != nil {
						return err
					}

					// Check for imagePullSecrets under here too
					if ipsEl := el["imagePullSecrets"]; ipsEl != nil {
						AppendImagePullSecretsHint(ipsEl, valuePath+".imagePullSecrets", hints)
					}
				} else {
					// Otherwise, process sub keys (depth first search
					// Qn: Is there any circumstance where an image parent may be within another tag whose parent matches the regexp too?
					valueMap := value.(map[string]interface{})
					err := FindContainerImagesByImageTagSearch(chartDef, valuePath, &valueMap, containers, hints)
					if err != nil {
						return err
					}
				}

			}
		}
	}

	return nil
}

func FindContainerImagesByGlobalRegistryAndComponentName(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	// Find global components first
	vImage := *valuesMap
	vImageRegistry := vImage["imageRegistry"]     // TODO change this to be more dynamic in future versions
	vImageRepository := vImage["imageRepository"] // TODO change this to be more dynamic in future versions
	vImageRegistryStr := ""
	vImageRepositoryStr := ""
	repositoryField := "imageNamespace"
	registryField := "imageRegistry"
	if vImageRegistry != nil {
		vImageRegistryStr = strings.TrimSpace(vImageRegistry.(string))
	}
	if vImageRepository != nil {
		vImageRepositoryStr = strings.TrimSpace(vImageRepository.(string))
		repositoryField = "imageRepository"
	} else {
		// try image namespace instead
		vImageRepository = vImage["imageNamespace"]
		if nil != vImageRepository {
			vImageRepositoryStr = strings.TrimSpace(vImageRepository.(string))
		}
	}
	// Also support the Strimzi convention of top-level defaultImageRegistry,
	// defaultImageRepository and defaultImageTag with component image.name values.
	if vImageRegistryStr == "" {
		if defaultRegistry := vImage["defaultImageRegistry"]; defaultRegistry != nil {
			if value, ok := defaultRegistry.(string); ok {
				vImageRegistryStr = strings.TrimSpace(value)
				if vImageRegistryStr != "" {
					registryField = "defaultImageRegistry"
				}
			}
		}
	}
	if vImageRepositoryStr == "" {
		if defaultRepository := vImage["defaultImageRepository"]; defaultRepository != nil {
			if value, ok := defaultRepository.(string); ok {
				vImageRepositoryStr = strings.TrimSpace(value)
				if vImageRepositoryStr != "" {
					repositoryField = "defaultImageRepository"
				}
			}
		}
	}
	if vImageRegistryStr == "" || vImageRepositoryStr == "" {
		// Not a valid match, return
		fmt.Println(" - Evaluation looking for top level imageRegistry AND (imageRepository OR imageNamespace) is negative. Skipping container search for this discovery method.")
		return nil
	}
	tagChartDef := chartDef
	if defaultTag := vImage["defaultImageTag"]; defaultTag != nil {
		if value, ok := defaultTag.(string); ok && strings.TrimSpace(value) != "" {
			tagChartDef.AppVersion = strings.TrimSpace(value)
		}
	}
	// Then search for COMPONENT.image.name
	return FindContainerImageByComponentNameSearchGivenPath(tagChartDef, parentPath, valuesMap, registryField, vImageRegistryStr, repositoryField, vImageRepositoryStr, containers, hints)
}

/*
 * This looks for a top level imageRegistry AND (imageRepository OR imageNamespace), and then recursively searches
 * child elements for the specific image name, tag, and digest.
 * Used by cert-manager at least
 */
func FindContainerImageByComponentNameSearchGivenPath(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, registryFieldPath string, vImageRegistryStr string, repositoryFieldPath string, vImageRepositoryStr string, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	targetType := reflect.TypeOf(*valuesMap)
	for key, value := range *valuesMap {
		if value != nil {
			if reflect.TypeOf(value) == targetType {
				// Calculate value's full key path
				valuePath := parentPath
				if valuePath != "" {
					valuePath += "."
				}
				valuePath += key

				// Check if this key matches, and don't process sub keys if it does
				if key == "image" {
					// This is possible if the element exists but has a nil value
					el := value.(map[string]interface{})
					nameElement := el["name"]
					digestElement := el["digest"]
					tagElement := el["tag"]
					nameStr := ""
					vImageDigestStr := ""
					vImageTagStr := ""
					// Look for 'name'
					if nameElement == nil {
						fmt.Println(" - Name element is missing, skipping element with content:", el)
						continue
					}
					hint := types.ContainerImageHint{
						ParentPath:     "",
						RegistryPath:   registryFieldPath,
						RepositoryPath: repositoryFieldPath + "/" + valuePath + ".name",
						//TagPath:        vImageTagStr,
						//DigestPath:     vImageDigestStr,
						//PackagedImage:  ctrObj,
					}
					nameStr = nameElement.(string)

					// Look for 'digest' and 'tag' also
					if digestElement != nil {
						vImageDigestStr = digestElement.(string)
						hint.DigestPath = valuePath + ".digest"
					}
					if tagElement != nil {
						vImageTagStr = tagElement.(string)
						hint.TagPath = valuePath + ".tag"
					}
					if vImageTagStr == "" {
						fmt.Println("WARNING: no version tag found for container. Defaulting to 'Chart.appVersion' for", vImageRepositoryStr)
						// default to Chart.AppVersion when this is blank in the values file
						vImageTagStr = chartDef.AppVersion
						// TODO ensure this doesn't break an installation if it doesn't exist
						hint.TagPath = valuePath + ".tag"
					}

					fmt.Println(fmt.Sprintf("- Found container image: '%s/%s/%s:%s@%s' at path '%s'", vImageRegistryStr, vImageRepositoryStr, nameStr, vImageTagStr, vImageDigestStr, parentPath))

					ctrObj := types.ContainerImage{
						Registry:   vImageRegistryStr,
						Repository: vImageRepositoryStr + "/" + nameStr,
						Tag:        vImageTagStr,
						Digest:     vImageDigestStr,
					}
					*containers = append(*containers, ctrObj)
					// Save the value mappings of this information so we can override the correct parameters on deployment of the package

					hint.PackagedImage = ctrObj
					hints.Images = append(hints.Images, hint)

				} else {
					// Otherwise, process sub keys (depth first search
					// Qn: Is there any circumstance where an image parent may be within another tag whose parent matches the regexp too?
					valueMap := value.(map[string]interface{})
					err := FindContainerImageByComponentNameSearchGivenPath(chartDef, valuePath, &valueMap, registryFieldPath, vImageRegistryStr, repositoryFieldPath, vImageRepositoryStr, containers, hints)
					if err != nil {
						return err
					}
				}
			}
		}
	}

	return nil
}
