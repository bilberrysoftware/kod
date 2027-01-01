/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"strings"

	"kod/internal"
	"kod/types"
)

func verifyPopulatedTargets(result populatedContainerResult, kodPackage types.Package) error {
	for _, ctr := range kodPackage.Containers {
		if ctr.Digests == nil {
			continue
		}
		key := populatedContainerKey(ctr)
		expected, ok := result.TargetDigests[key]
		if !ok || strings.TrimSpace(expected.TargetManifestDigest) == "" {
			return fmt.Errorf("no verified target digest recorded for container %s:%s", ctr.Repository, ctr.Tag)
		}
		ref, ok := result.TargetRefs[key]
		if !ok || strings.TrimSpace(ref) == "" {
			return fmt.Errorf("no target reference recorded for container %s:%s", ctr.Repository, ctr.Tag)
		}
		if err := internal.VerifyTargetImageStable("docker://"+ref, expected); err != nil {
			return fmt.Errorf("pre-install target verification failed for %s:%s: %w", ctr.Repository, ctr.Tag, err)
		}
	}
	return nil
}

func verifyKodappTargetDigests(local types.KodPackageLocal) error {
	for _, ctr := range local.Containers {
		if ctr.Local.Digests == nil || strings.TrimSpace(ctr.Local.Digests.TargetManifestDigest) == "" {
			continue
		}
		if strings.TrimSpace(ctr.Local.Digest) != "" && !strings.EqualFold(strings.TrimSpace(ctr.Local.Digest), strings.TrimSpace(ctr.Local.Digests.TargetManifestDigest)) {
			return fmt.Errorf(".kodapp local digest for %s:%s does not match recorded target manifest digest", ctr.Local.Repository, ctr.Local.Tag)
		}
		ref := "docker://" + ctr.Local.Registry + "/" + ctr.Local.Repository + ":" + ctr.Local.Tag
		if err := internal.VerifyTargetImageStable(ref, *ctr.Local.Digests); err != nil {
			return fmt.Errorf("pre-install target verification failed for %s:%s: %w", ctr.Local.Repository, ctr.Local.Tag, err)
		}
	}
	return nil
}
