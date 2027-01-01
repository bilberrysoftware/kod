/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

func skopeoInspectPlatformArgs(imagePath, targetOS, targetArch string) []string {
	return []string{"inspect", "--override-os", targetOS, "--override-arch", targetArch, imagePath}
}

func skopeoCopyPlatformArgs(srcPath, destPath, targetOS, targetArch string) []string {
	return []string{"copy", "--override-os", targetOS, "--override-arch", targetArch, "--retry-times", "5", srcPath, destPath}
}
