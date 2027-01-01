/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

// fakeSkopeoDigestPrelude provides deterministic raw manifest/config responses
// and a valid minimal docker-archive for package tests. The layer/config
// content and digests are fixed so the Go digest verification can validate the
// archive member bytes as well as skopeo's synthesized manifest.
const fakeSkopeoDigestPrelude = `
FAKE_CONFIG='{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":["sha256:b01c6cc3b2605d40bfc669efd4bd6a26e04300e838cdb1c0c9a2e6835a91fff2"]}}'
FAKE_MANIFEST='{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":"sha256:7b35a6ea978161109e1d2b654f5d5eef86e5b6d94be1fc6c5f21646b3ff45965","size":151},"layers":[{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","digest":"sha256:b01c6cc3b2605d40bfc669efd4bd6a26e04300e838cdb1c0c9a2e6835a91fff2","size":11}]}'
if [ "$1" = "inspect" ]; then
  raw=0
  cfg=0
  for arg in "$@"; do
    if [ "$arg" = "--raw" ]; then raw=1; fi
    if [ "$arg" = "--config" ]; then cfg=1; fi
  done
  if [ "$raw" = "1" ] && [ "$cfg" = "1" ]; then
    printf '%s' "$FAKE_CONFIG"
    exit 0
  fi
  if [ "$raw" = "1" ]; then
    printf '%s' "$FAKE_MANIFEST"
    exit 0
  fi
  if [ "$cfg" = "1" ]; then
    printf '%s' "$FAKE_CONFIG"
    exit 0
  fi
fi
if [ "$1" = "copy" ]; then
  dest=""
  for arg in "$@"; do
    case "$arg" in
      docker-archive:*) dest="${arg#docker-archive:}" ;;
    esac
  done
  if [ -n "$dest" ]; then
    tmpdir="$(mktemp -d)"
    printf '%s' "$FAKE_CONFIG" > "$tmpdir/config.json"
    printf '%s\n' 'fake-layer' > "$tmpdir/layer.tar"
    printf '%s' '[{"Config":"config.json","RepoTags":[],"Layers":["layer.tar"]}]' > "$tmpdir/manifest.json"
    mkdir -p "$(dirname "$dest")"
    tar -C "$tmpdir" -cf "$dest" manifest.json config.json layer.tar
    rm -rf "$tmpdir"
  fi
  exit 0
fi
`
