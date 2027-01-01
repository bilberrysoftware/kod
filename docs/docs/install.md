# Installation

This guide walks you through installation of the `kod` CLI. It won't take long...

1. First, grab the latest release from [https://github.com/bilberrysoftware/kod/releases](https://github.com/bilberrysoftware/kod/releases)
2. Unzip / tar this archive `tar xzf kod-*.tar.gz`
3. (Optional) Install system wide `sudo install ./kod-*/kod /usr/local/bin`
4. Test the command `kod version` (or `./kod version` if not installed system wide)

You're now ready to go! Visit the [Quick Start Guide](quickstart.md) for next steps.

To prepare an offline bundle of the external tools Kod uses (Helm 3, helmfile,
kubectl, ORAS, skopeo and kod itself), see the [Offline tools bundle](tools.md)
guide. It covers `package-tools`, `unpack-tools` and `deploy-tools`, including
local and extras modes and the supported platform matrix.

To prepare an offline Zot registry installer for Ubuntu amd64, including its
systemd service and ECDSA P-521 certificate lifecycle, see the
[Offline Zot registry package](zot-package.md) guide.

To enable shell completion for bash, zsh, fish or PowerShell, see the
[Shell completion](reference/completion.md) guide.

For automation and non-interactive use, see the
[Non-interactive CI mode](reference/ci-mode.md) guide.

To inspect the mutating commands Kod would run without executing them, see the
[Output mutating commands only](reference/output-commands.md) guide.

For package signing, SBOMs, sumfiles, trust anchors and `kod verify`, see the
[Supply-chain integrity and signing](reference/supply-chain.md) guide.

## Archive tool prerequisites

Kod requires Unix `tar` with xz and gzip support (GNU tar or macOS bsdtar) on
PATH for package, `.kodapp`, tools/Zot and chart archive operations. Archive
paths and entry names are passed as direct arguments; temporary staging
directories are used for safe extraction. Windows is not a supported target
platform.

## A Note on Windows Support

We [don't support Windows](about.md#why-dont-you-support-windows) for all operations. You can unpack, but you cannot package or deploy.
This is because a dependency we use to package container images, `skopeo`, does not yet support Windows.
When it supports Windows, the Windows `kod.exe` in the above package should work out of the box straight away.
That's why we include it with each release.
