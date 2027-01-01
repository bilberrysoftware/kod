/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"kod/types"
)

var stringPullSecretNameRE = regexp.MustCompile(`(?s)range\s+\.Values\.%s.*?-\s*name:\s*\{\{\s*\.\s*\}\}`)

// ApplyImagePullSecretTemplateFormat infers string-list pull-secret formats
// from chart templates. Some charts render imagePullSecrets with
// "- name: {{ . }}" while ranging over secret names; object-list hints would
// produce an invalid nested name value for those charts.
func ApplyImagePullSecretTemplateFormat(chartFolder string, hints *types.HintsFile) {
	if hints == nil || len(hints.ImagePullSecrets) == 0 {
		return
	}
	templatesRoot := filepath.Join(chartFolder, "templates")
	entries, err := os.ReadDir(templatesRoot)
	if err != nil {
		return
	}
	for idx := range hints.ImagePullSecrets {
		hint := &hints.ImagePullSecrets[idx]
		if hint.SecretArrayPath == "" || hint.SecretArrayFormat != "" {
			continue
		}
		pathPattern := regexp.QuoteMeta(hint.SecretArrayPath)
		pattern := regexp.MustCompile(fmt.Sprintf(stringPullSecretNameRE.String(), pathPattern))
		if templatesUsePattern(templatesRoot, entries, pattern) {
			hint.SecretArrayFormat = types.SecretArrayFormatStrings
		}
	}
}

func templatesUsePattern(root string, entries []os.DirEntry, pattern *regexp.Regexp) bool {
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".tpl") && !strings.HasSuffix(name, ".txt") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			continue
		}
		if pattern.Match(data) {
			return true
		}
	}
	return false
}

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
