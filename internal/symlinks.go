/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DereferenceSymlinks replaces symlinks under root with copies of their
// targets so package archives contain only regular files and directories.
// Symlinks that escape root, are broken, or form cycles are rejected.
func DereferenceSymlinks(root string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	for {
		var links []string
		err := filepath.WalkDir(absRoot, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				links = append(links, path)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(links) == 0 {
			return nil
		}
		for _, link := range links {
			target, err := filepath.EvalSymlinks(link)
			if err != nil {
				return fmt.Errorf("resolving symlink %s: %w", link, err)
			}
			rel, err := filepath.Rel(absRoot, target)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("symlink %s target %s escapes package root", link, target)
			}
			if err := os.Remove(link); err != nil {
				return fmt.Errorf("removing symlink %s: %w", link, err)
			}
			if err := copyDereferenced(target, link, absRoot, map[string]bool{}); err != nil {
				return err
			}
		}
	}
}

func copyDereferenced(src, dst, root string, stack map[string]bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(src)
		if err != nil {
			return fmt.Errorf("resolving symlink %s: %w", src, err)
		}
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("symlink %s target %s escapes package root", src, resolved)
		}
		return copyDereferenced(resolved, dst, root, stack)
	}
	if info.IsDir() {
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			return err
		}
		if stack[real] {
			return fmt.Errorf("symlink cycle detected at %s", src)
		}
		stack[real] = true
		defer delete(stack, real)
		if err := os.MkdirAll(dst, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyDereferenced(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()), root, stack); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported symlink target type for %s", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
