#!/usr/bin/env python3
"""Validate the Kod S07 E2E sequence manifest without touching any cluster or registry."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path


def main() -> int:
    here = Path(__file__).resolve()
    repo_root = here.parents[3]
    manifest = here.parents[1] / "sequence-v0.6.0.yaml"
    runner = here.parent / "run-sequence.py"
    return subprocess.call(
        [
            sys.executable,
            str(runner),
            "--manifest",
            str(manifest),
            "--repo-root",
            str(repo_root),
            "--check-manifest",
        ]
    )


if __name__ == "__main__":
    sys.exit(main())
