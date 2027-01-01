# Kod S07 three-VM E2E validation

This directory contains the runbook, frozen v0.6.0 sequence manifest and
harnesses for the end-of-sprint three-VM validation on Boudica.

- **Runbook:** [runbook.md](runbook.md) — single end-to-end procedure for an
  operator repeating the validation on a fresh Boudica lab.
- **Frozen manifest:** [sequence-v0.6.0.yaml](sequence-v0.6.0.yaml) — single
  source of truth for the 20 chart cases and 8 Helmfile cases. Do not edit it
  after the freeze without Guppy/Adam approval; evidence keeps a copy and SHA.
- **Runner:** [scripts/run-sequence.py](scripts/run-sequence.py) — serial
  package → populate → deploy → verify → destroy driver with per-stage logs,
  progress NDJSON, JSON/Markdown summaries, resume/retry controls and explicit
  blockers.
- **Validation:** `python3 integration-tests/e2e/scripts/check-manifest.py`
  checks schema, recipes, local paths and registry safety without mutating
  anything.
- **Lab helpers:** `bootstrap-guest.sh`, `setup-microk8s-three-node.sh`,
  `install-zot-from-package.sh`, `install-tools-from-package.sh`,
  `provision-boudica-lab.sh` and `collect-evidence.sh` under `scripts/`.

The vendored Helmfile examples under `helmfiles/` retain upstream structure and
licence attribution; see [helmfiles/README.md](helmfiles/README.md).

## Quick outline on VM1

```sh
export PATH=/opt/kod-tools/bin:$PATH
python3 integration-tests/e2e/scripts/run-sequence.py \
  --manifest integration-tests/e2e/sequence-v0.6.0.yaml \
  --repo-root "$PWD" \
  --evidence-dir "$HOME/kod-e2e/evidence/run-$(date -u +%Y%m%dT%H%M%SZ)" \
  --trust-anchor "$HOME/.config/kod-e2e/signing/kod-trust-anchor.yaml" \
  --signing-env "$HOME/.config/kod-e2e/signing.env"
```

Use `--case ID` to rerun one entry, `--after ID` to start after an entry,
`--resume` to skip cases recorded as passed in `progress.ndjson`, and
`--dry-run` to print planned commands without mutating anything. See the
runbook for credentials, evidence layout, pass/fail gates and go/no-go rules.
