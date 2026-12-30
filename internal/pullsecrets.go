/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import "kod/types"

// AppendImagePullSecretsHint records an imagePullSecrets value path using the
// existing hint conventions: an array of secret names/objects, or a single
// secret name map with an optional enabled flag.
func AppendImagePullSecretsHint(ipsEl interface{}, path string, hints *types.HintsFile) {
	if ipsEl == nil || hints == nil || path == "" {
		return
	}
	ipsh := types.SecretHint{PackagedSecrets: []types.SecretReference{}}
	switch value := ipsEl.(type) {
	case []string:
		for _, secretName := range value {
			if secretName != "" {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: secretName})
			}
		}
		ipsh.SecretArrayPath = path
		hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
	case []interface{}:
		for _, item := range value {
			switch element := item.(type) {
			case string:
				if element != "" {
					ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: element})
				}
			case map[string]interface{}:
				if name, ok := element["name"].(string); ok && name != "" {
					ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: name})
				}
			}
		}
		ipsh.SecretArrayPath = path
		hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
	case map[string]interface{}:
		if nameEl, ok := value["name"]; ok && nameEl != nil {
			if name, ok := nameEl.(string); ok && name != "" {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: name})
			}
		}
		ipsh.SecretNamePath = path + ".name"
		if _, ok := value["enabled"]; ok {
			ipsh.EnabledFlagPath = path + ".enabled"
		}
		hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
	}
}
