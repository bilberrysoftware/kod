# Release process

Maintainers release Kod from `main` only. Release publication and the GitHub
release tag are controlled by the repository owner; automation prepares the
release assets before publication and refreshes the OSS documentation site after
publication.

## Workflows

| Workflow | Trigger | Purpose |
|----------|---------|---------|
| `.github/workflows/ci.yaml` (`ci`) | `pull_request` and pushes to `main` | Runs formatting, `go vet` and hermetic tests; on pushes to `main` also builds the linux/amd64 `kod` binary, verifies `kod version` and checksum, and uploads `kod-linux-amd64-<commit>` with `kod` and `kod.sha256` as a 14-day diagnostic artefact (not a release) |
| `.github/workflows/draft-release.yaml` (`draft-release`) | manual `workflow_dispatch` on `main` with `version` (for example `v0.4.0`) | Builds the exact dispatched commit with the requested version injected, verifies `kod version` and `kod.sha256`, and creates a **draft** GitHub release targeting that commit with `kod` and `kod.sha256` attached; it never publishes |
| `.github/workflows/notify-website.yaml` (`notify-website`) | non-prerelease `release: [published]` | Mints a short-lived `bilberry-kod-release-notifier` installation token and sends a `kod-release` `repository_dispatch` to `bilberrysoftware/bilberrysoftware.github.io` |
| Website `.github/workflows/ci.yaml` | push/PR to `main`, manual dispatch, and `repository_dispatch` (`kod-release`) | Resolves the latest Kod release, builds the Kod docs subsite from that tag, and deploys the OSS website to `gh-pages` |

The old tag-triggered GoReleaser release workflow and the separate tag-triggered
docs workflow were removed. GitHub releases are immutable: tags are created when
a release is published, so a tag-push workflow cannot attach assets to an
already-published immutable release. The OSS website repository now hosts and
rebuilds the Kod docs subsite; Kod does not run a second docs build workflow.

## Release sequence

1. **Merge the approved release PR** from `develop` to `main`. Ensure `ci` passes
   on the PR and on the resulting push to `main`. The `build-main` job produces
   the diagnostic artefact; it does not create a tag or release.
2. **Review `main`** and confirm the application version and release content.
   The release workflow runs only from `main`.
3. **Run the draft release workflow:** GitHub → Actions →
   **Draft release** (`draft-release`) → **Run workflow** → choose branch `main`
   and enter `version` (for example `v0.4.0`).
4. The workflow validates the version, rejects an existing tag or release, builds
   `dist/kod` with `-X kod/cmd.version=<version>`, verifies `kod version` reports
   the exact version, writes `kod.sha256` using standard `sha256sum kod` format,
   verifies the checksum, and creates a draft release with `kod` and `kod.sha256`
   attached. The final step checks `isDraft: true` and both asset names and prints
   the draft release URL.
5. **Adam reviews and publishes the draft.** Check the target commit/tag, notes,
   and assets (`kod` executable and `kod.sha256`). Verify the checksum matches:

   ```sh
   sha256sum -c kod.sha256
   ```

   Then click **Publish release**. Do not create a separate tag or upload assets
   after publication: the published release is immutable.
6. **Automatic site refresh:** publishing a non-prerelease release triggers
   `notify-website`, which dispatches `kod-release` to the website repository.
   The website workflow resolves Kod's latest release tag, rebuilds the docs
   subsite from that tag and deploys to `gh-pages`.
7. **Verify:** confirm `notify-website` is green (the dispatch returns HTTP 204),
   the website repository has a `repository_dispatch` workflow run that deploys
   to `gh-pages`, and the live `https://oss.bilberrysoftware.com/kod/` subsite
   shows the new release version and documentation. Confirm workflow logs do not
   contain tokens or private keys.

Global version defaults live in `cmd/version.go`; the draft release workflow
injects the requested release version with `-ldflags`, so local builds report the
current default version while the draft asset reports the exact release version.

## One-time notifier setup

The Kod → website notification uses the dedicated
`bilberry-kod-release-notifier` GitHub App (not a personal access token and not
the coding-agent push App):

- Repository permissions: **Metadata: read-only** and **Contents: read/write**
  only; no webhook is required.
- Installation: restricted to `bilberrysoftware/bilberrysoftware.github.io` only.
- Kod repository secrets: `OSS_SITE_APP_ID` and `OSS_SITE_APP_PRIVATE_KEY`.
  Store the private key only in repository secrets; never commit it, paste it
  into issues, or print it in logs.
- The website repository receiver owns the workflow that accepts
  `repository_dispatch: types: [kod-release]` and deploys only on push to `main`
  or that dispatch event.

To rotate the key, create a new private key on the App, update
`OSS_SITE_APP_PRIVATE_KEY`, then revoke the old key. To revoke access, uninstall
the App from the website repository, remove the Kod repository secrets, and
delete the key.
