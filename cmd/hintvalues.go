/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

func hintLeafContentMap(lastLevel map[string]interface{}, part string) map[string]string {
	if existing, ok := lastLevel[part].(map[string]string); ok && existing != nil {
		return existing
	}
	return map[string]string{}
}

func hintNestedMap(lastLevel map[string]interface{}, part string) (map[string]interface{}, bool) {
	if lastLevel[part] == nil {
		nested := map[string]interface{}{}
		lastLevel[part] = nested
		return nested, true
	}
	switch existing := lastLevel[part].(type) {
	case map[string]interface{}:
		return existing, true
	case map[string]string:
		converted := make(map[string]interface{}, len(existing))
		for key, value := range existing {
			converted[key] = value
		}
		lastLevel[part] = converted
		return converted, true
	default:
		return nil, false
	}
}
