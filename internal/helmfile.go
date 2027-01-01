/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// HelmfileMinimumVersion is the minimum external Helmfile CLI version tested
// for Kod's single-Helmfile support. The preflight is reusable so package and
// deploy paths can fail before side effects once Helmfile inputs are wired in.
const HelmfileMinimumVersion = "1.10.0"

var helmfileVersionPattern = regexp.MustCompile(`(?m)^\s*helmfile version\s+v?(\d+)\.(\d+)\.(\d+)([^\s]*)`)

// CheckHelmfileVersion verifies that the external helmfile CLI is on PATH and
// meets the documented tested minimum version. It never downloads tools and is
// safe to call before packaging or deploying a Helmfile input.
func CheckHelmfileVersion() error {
	helmfilePath, err := exec.LookPath("helmfile")
	if err != nil {
		return fmt.Errorf("helmfile CLI (minimum %s) not found on PATH; install the official Helmfile release from https://github.com/helmfile/helmfile/releases and retry", HelmfileMinimumVersion)
	}
	versionCmd := exec.Command(helmfilePath, "--version")
	ConfigureCommand(versionCmd)
	output, err := versionCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to run helmfile --version: %v: %s", err, strings.TrimSpace(string(output)))
	}
	major, minor, patch, versionText, suffix, err := parseHelmfileVersion(string(output))
	if err != nil {
		return fmt.Errorf("could not parse helmfile version output: %v", err)
	}
	if strings.HasPrefix(suffix, "-") {
		return fmt.Errorf("helmfile version %s is a pre-release and is not supported; install %s or later from https://github.com/helmfile/helmfile/releases", versionText+suffix, HelmfileMinimumVersion)
	}
	if compareVersion(major, minor, patch, 1, 10, 0) < 0 {
		return fmt.Errorf("helmfile version %s is too old; minimum required is %s (download from https://github.com/helmfile/helmfile/releases)", versionText, HelmfileMinimumVersion)
	}
	return nil
}

func parseHelmfileVersion(output string) (int, int, int, string, string, error) {
	m := helmfileVersionPattern.FindStringSubmatch(output)
	if len(m) != 5 {
		return 0, 0, 0, "", "", fmt.Errorf("no 'helmfile version x.y.z' line found")
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, "", "", fmt.Errorf("invalid version components")
	}
	return major, minor, patch, fmt.Sprintf("%d.%d.%d", major, minor, patch), m[4], nil
}

func compareVersion(aMajor, aMinor, aPatch, bMajor, bMinor, bPatch int) int {
	if aMajor != bMajor {
		if aMajor < bMajor {
			return -1
		}
		return 1
	}
	if aMinor != bMinor {
		if aMinor < bMinor {
			return -1
		}
		return 1
	}
	if aPatch != bPatch {
		if aPatch < bPatch {
			return -1
		}
		return 1
	}
	return 0
}
