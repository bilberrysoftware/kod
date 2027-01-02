#!/usr/bin/env python3
"""Kod S07 end-of-sprint serial E2E sequence runner.

Runs every entry in the frozen sequence manifest serially: clean/prepare,
package, populate, deploy, verify and destroy. Evidence is written outside the
repository under the caller-supplied evidence directory. Credentials are never
read from or written to logs; registry access relies on preconfigured tool auth
files and a Docker config for namespace pull secrets.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import os
import shlex
import shutil
import subprocess
import sys
import tarfile
import time
import urllib.parse
from pathlib import Path

try:
    import yaml
except ImportError:  # pragma: no cover
    print("PyYAML is required (python3-yaml).", file=sys.stderr)
    sys.exit(2)


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def write_json(path: Path, data: object) -> None:
    path.write_text(json.dumps(data, indent=2, sort_keys=False) + "\n", encoding="utf-8")


def load_manifest(path: Path) -> dict:
    data = yaml.safe_load(path.read_text(encoding="utf-8"))
    if not isinstance(data, dict):
        raise ValueError("manifest root must be a mapping")
    return data


def is_url(value: str) -> bool:
    return value.startswith(("http://", "https://", "oci://"))


def looks_like_path(value: str) -> bool:
    return "/" in value or value.endswith((".yaml", ".yml", ".gotmpl", ".tgz", ".tar.gz", ".kodinfo"))


def resolve_repo_path(value: str, repo_root: Path) -> str:
    if is_url(value) or value.startswith("-"):
        return value
    candidate = repo_root / value
    if candidate.exists():
        return str(candidate.resolve())
    return value


def resolve_package_args(args: list[str], repo_root: Path) -> tuple[list[str], list[str]]:
    errors: list[str] = []
    out: list[str] = []
    prev = ""
    for token in args:
        if prev in ("-c", "-f") and not is_url(token):
            candidate = repo_root / token
            if looks_like_path(token) and not candidate.exists():
                errors.append(f"package path does not exist: {token}")
            out.append(str(candidate.resolve()) if candidate.exists() else token)
        else:
            out.append(token)
        prev = token
    return out, errors


def validate_manifest(manifest: dict, repo_root: Path) -> tuple[list[str], int, int]:
    errors: list[str] = []
    if manifest.get("format") != "kod-e2e-sequence":
        errors.append("format must be kod-e2e-sequence")
    if str(manifest.get("formatVersion")) != "1":
        errors.append("formatVersion must be \"1\"")
    if not isinstance(manifest.get("registry"), str) or not manifest["registry"].startswith("https://"):
        errors.append("registry must be an https:// URL (no plain HTTP or insecure registry)")
    entries = manifest.get("entries")
    if not isinstance(entries, list) or not entries:
        errors.append("entries must be a non-empty list")
        return errors, 0, 0
    seen: set[str] = set()
    charts = 0
    helmfiles = 0
    for idx, entry in enumerate(entries, 1):
        prefix = f"entry {idx}"
        if not isinstance(entry, dict):
            errors.append(f"{prefix}: must be a mapping")
            continue
        cid = entry.get("id")
        if not isinstance(cid, str) or not cid:
            errors.append(f"{prefix}: missing id")
            continue
        prefix = f"entry {cid}"
        if cid in seen:
            errors.append(f"{prefix}: duplicate id")
        seen.add(cid)
        kind = entry.get("kind")
        if kind not in ("chart", "helmfile"):
            errors.append(f"{prefix}: kind must be chart or helmfile")
            continue
        if kind == "chart":
            charts += 1
        else:
            helmfiles += 1
        pkg = entry.get("package")
        if not isinstance(pkg, dict) or not isinstance(pkg.get("args"), list) or not pkg["args"]:
            errors.append(f"{prefix}: package.args must be a non-empty list")
        else:
            _, arg_errors = resolve_package_args([str(a) for a in pkg["args"]], repo_root)
            errors.extend(f"{prefix}: {e}" for e in arg_errors)
        namespaces = entry.get("namespaces")
        if not isinstance(namespaces, list) or not namespaces or not all(isinstance(n, str) and n for n in namespaces):
            errors.append(f"{prefix}: namespaces must be a non-empty list of strings")
        deploy = entry.get("deploy")
        if not isinstance(deploy, dict):
            errors.append(f"{prefix}: deploy must be a mapping")
            deploy = {}
        if kind == "chart":
            for field in ("release", "namespace"):
                if not isinstance(deploy.get(field), str) or not deploy[field]:
                    errors.append(f"{prefix}: chart deploy.{field} is required")
            destroy = entry.get("destroy")
            if not isinstance(destroy, dict) or destroy.get("release") != deploy.get("release") or destroy.get("namespace") != deploy.get("namespace"):
                errors.append(f"{prefix}: chart destroy release/namespace must match deploy")
        else:
            releases = entry.get("releases")
            if not isinstance(releases, list) or not releases:
                errors.append(f"{prefix}: helmfile releases must be a non-empty list")
            else:
                for rel in releases:
                    if not isinstance(rel, dict) or not isinstance(rel.get("name"), str) or not isinstance(rel.get("namespace"), str):
                        errors.append(f"{prefix}: each helmfile release needs name and namespace")
        for field in ("valuesFiles", "stateValuesFiles"):
            files = deploy.get(field)
            if files is not None:
                if not isinstance(files, list):
                    errors.append(f"{prefix}: deploy.{field} must be a list")
                else:
                    for value in files:
                        if not (repo_root / value).exists():
                            errors.append(f"{prefix}: deploy.{field} path does not exist: {value}")
        pre = entry.get("prePackageCommands") or []
        if not isinstance(pre, list):
            errors.append(f"{prefix}: prePackageCommands must be a list")
        else:
            for cmd in pre:
                if not isinstance(cmd, list) or not cmd or not all(isinstance(x, str) for x in cmd):
                    errors.append(f"{prefix}: each prePackageCommands entry must be a list of strings")
        verify = entry.get("verify")
        if not isinstance(verify, dict):
            errors.append(f"{prefix}: verify must be a mapping")
        else:
            for field in ("timeoutSeconds",):
                if field in verify and not isinstance(verify[field], int):
                    errors.append(f"{prefix}: verify.{field} must be an integer")
        if not isinstance(entry.get("expectedBlocked", False), bool):
            errors.append(f"{prefix}: expectedBlocked must be boolean")
    return errors, charts, helmfiles


class Runner:
    def __init__(self, args: argparse.Namespace, manifest: dict) -> None:
        self.args = args
        self.manifest = manifest
        self.repo_root = args.repo_root.resolve()
        self.manifest_path = args.manifest
        self.evidence_dir = args.evidence_dir.resolve()
        self.tools_dir = args.tools_dir.resolve()
        self.registry = manifest["registry"].rstrip("/")
        self.registry_host = urllib.parse.urlparse(self.registry).netloc
        self.anchor = args.trust_anchor.resolve()
        self.kod = str(self.tools_dir / "kod")
        self.helm = str(self.tools_dir / "helm")
        self.kubectl = str(self.tools_dir / "kubectl")
        self.docker_config = args.docker_config.resolve()
        self.kubeconfig = args.kubeconfig.resolve()
        self.priority_prefix: list[str] = []
        if shutil.which("nice"):
            self.priority_prefix += ["nice", "-n", "10"]
        if shutil.which("ionice"):
            self.priority_prefix += ["ionice", "-c", "2", "-n", "7"]
        self.signing_env = self._load_signing_env(args.signing_env.resolve())
        self.preserve_namespaces = set(getattr(args, "preserve_namespace", None) or [])
        self.case_tmpdir: Path | None = None
        self.progress_path = self.evidence_dir / "progress.ndjson"
        self.summary_json = self.evidence_dir / "summary.json"
        self.summary_md = self.evidence_dir / "summary.md"
        self.results: list[dict] = []

    @staticmethod
    def _load_signing_env(path: Path) -> dict[str, str]:
        values: dict[str, str] = {}
        if not path.exists():
            raise ValueError(f"signing environment file not found: {path}")
        for raw in path.read_text(encoding="utf-8").splitlines():
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            if "=" not in line:
                raise ValueError(f"invalid signing environment line in {path}")
            key, value = line.split("=", 1)
            values[key.strip()] = value.strip().strip('"')
        required = [
            "KOD_SIGNING_IDENTITY",
            "KOD_SIGNING_KEY_P521_FILE",
            "KOD_SIGNING_KEY_P384_FILE",
            "KOD_SIGNING_KEY_MLDSA87_FILE",
        ]
        missing = [key for key in required if not values.get(key)]
        if missing:
            raise ValueError(f"signing environment missing: {', '.join(missing)}")
        return values

    def env(self, with_signing: bool = False) -> dict[str, str]:
        env = os.environ.copy()
        env["HOME"] = str(Path.home())
        env["PATH"] = f"{self.tools_dir}:{env.get('PATH', '')}"
        env["KUBECONFIG"] = str(self.kubeconfig)
        env["KOD_TRUST_ANCHOR_FILE"] = str(self.anchor)
        if self.case_tmpdir is not None:
            env["TMPDIR"] = str(self.case_tmpdir)
        if with_signing:
            env.update(self.signing_env)
        return env

    def record(self, event: dict) -> None:
        event.setdefault("timestamp", utc_now())
        with self.progress_path.open("a", encoding="utf-8") as handle:
            handle.write(json.dumps(event, sort_keys=False) + "\n")
            handle.flush()
            os.fsync(handle.fileno())

    def run(
        self,
        cmd: list[str],
        log_path: Path,
        cwd: Path,
        *,
        with_signing: bool = False,
        timeout: int | None = None,
        input_text: str | None = None,
        redact: bool = False,
    ) -> tuple[int, float, str]:
        log_path.parent.mkdir(parents=True, exist_ok=True)
        start = time.monotonic()
        shown = shlex.join(cmd)
        if redact:
            shown = shlex.join(cmd) + " [input redacted]"
        with log_path.open("w", encoding="utf-8") as log:
            log.write(f"$ {shown}\n")
            log.flush()
            try:
                proc = subprocess.run(
                    cmd,
                    cwd=str(cwd),
                    env=self.env(with_signing=with_signing),
                    stdout=log,
                    stderr=subprocess.STDOUT,
                    text=True,
                    timeout=timeout,
                    input=input_text,
                )
                rc = proc.returncode
            except subprocess.TimeoutExpired:
                log.write(f"\n[timeout after {timeout}s]\n")
                rc = 124
            except OSError as exc:
                log.write(f"\n[exec error: {exc}]\n")
                rc = 127
            duration = round(time.monotonic() - start, 3)
            log.write(f"\n[exit {rc}; {duration}s]\n")
        return rc, duration, str(log_path)

    def capture(self, cmd: list[str], *, timeout: int = 120, input_text: str | None = None) -> tuple[int, str]:
        try:
            proc = subprocess.run(
                cmd,
                cwd=str(self.repo_root),
                env=self.env(),
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                text=True,
                timeout=timeout,
                input=input_text,
            )
            return proc.returncode, proc.stdout
        except subprocess.TimeoutExpired as exc:
            return 124, (exc.stdout or "") if isinstance(exc.stdout, str) else ""
        except OSError as exc:
            return 127, str(exc)

    def kod_prefix(self) -> list[str]:
        return self.priority_prefix + [self.kod, "--ci", "--trust-anchor", str(self.anchor)]

    def prepare_case(self, entry: dict, case_dir: Path) -> tuple[bool, str, float]:
        prep_dir = case_dir / "prepare"
        prep_dir.mkdir(parents=True, exist_ok=True)
        log_path = prep_dir / "prepare.log"
        messages: list[str] = []
        start = time.monotonic()
        with log_path.open("w", encoding="utf-8") as log:
            def note(text: str) -> None:
                messages.append(text)
                log.write(text + "\n")
                log.flush()

            namespaces = entry["namespaces"]
            # Clean prior namespaces, never touching the default namespace.
            for ns in namespaces:
                if ns == "default" or ns in self.preserve_namespaces:
                    note(f"preserve namespace {ns} (no pre-case delete)")
                    continue
                rc, out = self.capture([self.kubectl, "delete", "namespace", ns, "--ignore-not-found", "--wait=true", "--timeout=180s"], timeout=200)
                note(f"clean namespace {ns}: rc={rc}")
                gone = False
                for _ in range(30):
                    rc_get, _ = self.capture([self.kubectl, "get", "namespace", ns], timeout=30)
                    if rc_get != 0:
                        gone = True
                        break
                    time.sleep(2)
                if not gone:
                    return False, f"namespace {ns} remained after delete (stale Terminating namespace)", round(time.monotonic() - start, 3)
            # Capture CRDs before this case mutates the cluster.
            rc, out = self.capture([self.kubectl, "get", "crd", "-o", "name"], timeout=60)
            (prep_dir / "crds-before.txt").write_text(out, encoding="utf-8")
            note(f"crds-before captured: rc={rc}")
            # Create namespaces, a pull secret from the Docker config and patch default SA.
            for ns in namespaces:
                if ns != "default":
                    rc, out = self.capture([self.kubectl, "get", "namespace", ns], timeout=30)
                    if rc != 0:
                        rc, out = self.capture([self.kubectl, "create", "namespace", ns], timeout=60)
                        note(f"create namespace {ns}: rc={rc}")
                        if rc != 0:
                            return False, f"creating namespace {ns} failed: {out.strip()}", round(time.monotonic() - start, 3)
                # The namespace controller creates the default ServiceAccount
                # asynchronously; wait for it before applying the pull secret.
                sa_ready = False
                for _ in range(120):
                    rc, _ = self.capture([self.kubectl, "-n", ns, "get", "serviceaccount", "default"], timeout=30)
                    if rc == 0:
                        sa_ready = True
                        break
                    time.sleep(1)
                if not sa_ready:
                    return False, f"default ServiceAccount did not appear in namespace {ns}", round(time.monotonic() - start, 3)
                # Build the secret YAML from the Docker auth file without logging it.
                rc, yaml_doc = self.capture(
                    [
                        self.kubectl,
                        "-n",
                        ns,
                        "create",
                        "secret",
                        "generic",
                        "kod-zot-pull",
                        "--type=kubernetes.io/dockerconfigjson",
                        "--from-file=.dockerconfigjson=" + str(self.docker_config),
                        "--dry-run=client",
                        "-o",
                        "yaml",
                    ],
                    timeout=60,
                )
                if rc != 0:
                    return False, f"building pull secret for {ns} failed (rc={rc})", round(time.monotonic() - start, 3)
                rc, out = self.capture([self.kubectl, "apply", "-f", "-"], timeout=60, input_text=yaml_doc)
                note(f"apply pull secret kod-zot-pull in {ns}: rc={rc}")
                if rc != 0:
                    return False, f"applying pull secret in {ns} failed: {out.strip()}", round(time.monotonic() - start, 3)
                rc, out = self.capture(
                    [
                        self.kubectl,
                        "-n",
                        ns,
                        "patch",
                        "serviceaccount",
                        "default",
                        "--type",
                        "merge",
                        "-p",
                        '{"imagePullSecrets":[{"name":"kod-zot-pull"}]}',
                    ],
                    timeout=60,
                )
                note(f"patch default serviceaccount in {ns}: rc={rc}")
                if rc != 0:
                    return False, f"patching default serviceaccount in {ns} failed: {out.strip()}", round(time.monotonic() - start, 3)
            # Save a concise secret check without data.
            rc, out = self.capture([self.kubectl, "get", "secret", "-n", namespaces[0], "kod-zot-pull", "-o", "name"], timeout=30)
            note(f"verify pull secret present in {namespaces[0]}: rc={rc}")
            if rc != 0:
                return False, "pull secret verification failed", round(time.monotonic() - start, 3)
        return True, "; ".join(messages), round(time.monotonic() - start, 3)

    def package_case(self, entry: dict, case_dir: Path) -> tuple[bool, str, float, dict]:
        pkg_dir = case_dir / "work" / "package"
        pkg_dir.mkdir(parents=True, exist_ok=True)
        if self.case_tmpdir is not None:
            self.case_tmpdir.mkdir(parents=True, exist_ok=True)
        log_path = case_dir / "package.log"
        start = time.monotonic()
        info: dict = {}
        # Optional repository setup commands before package.
        if entry.get("prePackageCommands"):
            for index, argv in enumerate(entry["prePackageCommands"], 1):
                argv = [self.helm if argv[0] == "helm" else argv[0]] + argv[1:]
                rc, duration, log = self.run(argv, case_dir / f"prepackage-{index}.log", self.repo_root, timeout=300)
                if rc != 0:
                    return False, f"pre-package command failed: {shlex.join(argv)} (rc={rc})", round(time.monotonic() - start, 3), info
        raw_args = [str(a) for a in entry["package"]["args"]]
        resolved, arg_errors = resolve_package_args(raw_args, self.repo_root)
        if arg_errors:
            return False, "; ".join(arg_errors), 0.0, info
        timeout = entry["package"].get("timeoutSeconds", 7200)
        cmd = self.kod_prefix() + ["package", "--cleanup"] + resolved
        rc, duration, log = self.run(cmd, log_path, pkg_dir, with_signing=True, timeout=timeout)
        total = round(time.monotonic() - start, 3)
        if rc != 0:
            return False, f"kod package failed (rc={rc})", total, info
        # Kod writes default packages beside os.TempDir(); move them and their
        # sidecars into the per-case directory now that TMPDIR is case-scoped.
        if self.case_tmpdir is not None:
            for item in sorted(self.case_tmpdir.iterdir()):
                if item.is_file() and item.name.startswith("kod-"):
                    shutil.move(str(item), pkg_dir / item.name)
        kodpkgs = sorted(pkg_dir.glob("*.kodpkg"), key=lambda p: p.stat().st_mtime)
        kodocis = sorted(pkg_dir.glob("*.kodoci"), key=lambda p: p.stat().st_mtime)
        if not kodpkgs:
            return False, "kod package produced no .kodpkg", total, info
        kodpkg = kodpkgs[-1]
        info["kodpkg"] = str(kodpkg)
        info["kodoci"] = str(kodocis[-1]) if kodocis else ""
        require_kodoci = entry["package"].get("requireKodoci", True)
        if require_kodoci and not kodocis:
            return False, "kod package did not produce the expected .kodoci wrapper (ORAS default path)", total, info
        if kodocis:
            kodoci = kodocis[-1]
            cmd = self.kod_prefix() + ["oci", "inspect", "-p", str(kodoci), "--json"]
            rc2, duration2, log2 = self.run(cmd, case_dir / "oci-inspect.log", case_dir, timeout=900)
            (case_dir / "oci-inspect.json").write_text(
                "\n".join([line for line in Path(log2).read_text(encoding="utf-8").splitlines() if line and not line.startswith("$ ") and not line.startswith("[exit ")]),
                encoding="utf-8",
            )
            if rc2 != 0:
                return False, f"kod oci inspect failed for {kodoci.name} (rc={rc2})", round(time.monotonic() - start, 3), info
            info["oci_inspect"] = str(case_dir / "oci-inspect.log")
        cmd = self.kod_prefix() + ["verify", "-p", str(kodpkg)]
        rc3, duration3, log3 = self.run(cmd, case_dir / "verify-package.log", case_dir, timeout=900)
        if rc3 != 0:
            return False, f"kod verify failed for {kodpkg.name} (rc={rc3})", round(time.monotonic() - start, 3), info
        info["package_verify"] = str(case_dir / "verify-package.log")
        return True, f"packaged {kodpkg.name} and {Path(info.get('kodoci', '')).name if info.get('kodoci') else 'no .kodoci'}", round(time.monotonic() - start, 3), info

    def populate_case(self, entry: dict, case_dir: Path, pkg_info: dict) -> tuple[bool, str, float, dict]:
        work_dir = case_dir / "work"
        log_path = case_dir / "populate.log"
        start = time.monotonic()
        info: dict = {}
        kodpkg = Path(pkg_info["kodpkg"])
        pop_cfg = entry.get("populate") or {}
        input_kind = pop_cfg.get("input", "kodpkg")
        source = Path(pkg_info["kodoci"]) if input_kind == "kodoci" and pkg_info.get("kodoci") else kodpkg
        out_path = work_dir / "app.kodapp"
        cmd = self.kod_prefix() + [
            "populate",
            "-p",
            str(source),
            "-r",
            self.registry,
            "-o",
            str(out_path),
        ]
        if pop_cfg.get("helmProject"):
            cmd += ["--helm-project", str(pop_cfg["helmProject"])]
        if pop_cfg.get("noDockerFallback", True):
            cmd += ["--no-docker-fallback"]
        timeout = pop_cfg.get("timeoutSeconds", 7200)
        rc, duration, log = self.run(cmd, log_path, case_dir, with_signing=True, timeout=timeout)
        total = round(time.monotonic() - start, 3)
        if rc != 0:
            return False, f"kod populate failed (rc={rc})", total, info
        apps = sorted(work_dir.glob("*.kodapp"), key=lambda p: p.stat().st_mtime)
        if not apps:
            return False, "kod populate produced no .kodapp", total, info
        app = apps[-1]
        info["kodapp"] = str(app)
        # Inspect the .kodapp archive for OCI chart metadata (without logging any secret material).
        expect_oci = pop_cfg.get("expectOciCharts", True)
        listing = ""
        chart_meta = ""
        try:
            with tarfile.open(app, "r:xz") as archive:
                for member in archive.getmembers():
                    listing += member.name + "\n"
                    if member.isfile() and Path(member.name).name == "kod-oci-charts.yaml":
                        extracted = archive.extractfile(member)
                        if extracted is not None:
                            chart_meta = extracted.read().decode("utf-8", errors="replace")
        except (tarfile.TarError, OSError) as exc:
            return False, f"could not inspect .kodapp archive: {exc}", round(time.monotonic() - start, 3), info
        (case_dir / "kodapp-listing.txt").write_text(listing, encoding="utf-8")
        if chart_meta:
            (case_dir / "kod-oci-charts.yaml.txt").write_text(chart_meta, encoding="utf-8")
        info["oci_charts_metadata"] = bool(chart_meta)
        if expect_oci and not chart_meta:
            return False, "populate did not record kod-oci-charts.yaml in the .kodapp (S03 OCI chart storage path missing)", total, info
        return True, f"populated {app.name}; oci-charts-metadata={bool(chart_meta)}", total, info

    def deploy_case(self, entry: dict, case_dir: Path, app_path: str) -> tuple[bool, str, float]:
        log_path = case_dir / "deploy.log"
        start = time.monotonic()
        deploy_cfg = entry.get("deploy") or {}
        cmd = self.kod_prefix() + ["deploy", "-p", app_path, "--cleanup"]
        if deploy_cfg.get("wait", True):
            cmd += ["--wait"]
        pull_secret = deploy_cfg.get("pullSecret", "kod-zot-pull")
        if pull_secret:
            cmd += ["-s", str(pull_secret)]
        if entry["kind"] == "chart":
            cmd += ["-n", str(deploy_cfg["namespace"]), "-d", str(deploy_cfg["release"])]
            for value in deploy_cfg.get("valuesFiles", []) or []:
                cmd += ["-f", resolve_repo_path(str(value), self.repo_root)]
        else:
            for value in deploy_cfg.get("stateValuesFiles", []) or []:
                cmd += ["-f", resolve_repo_path(str(value), self.repo_root)]
        timeout = deploy_cfg.get("timeoutSeconds", 2400)
        rc, duration, log = self.run(cmd, log_path, case_dir, timeout=timeout)
        total = round(time.monotonic() - start, 3)
        if rc != 0:
            return False, f"kod deploy failed (rc={rc})", total
        return True, "kod deploy completed", total

    def _releases(self, entry: dict) -> list[tuple[str, str]]:
        if entry["kind"] == "chart":
            return [(entry["deploy"]["release"], entry["deploy"]["namespace"])]
        return [(rel["name"], rel["namespace"]) for rel in entry["releases"]]

    @staticmethod
    def _pods_evaluate(items: list[dict]) -> tuple[bool, list[str]]:
        bad: list[str] = []
        for pod in items:
            meta = pod.get("metadata", {}) or {}
            name = meta.get("name", "?")
            if meta.get("deletionTimestamp"):
                continue
            status = pod.get("status", {}) or {}
            phase = status.get("phase", "Unknown")
            if phase == "Succeeded":
                continue
            if phase == "Running":
                ready = any(c.get("type") == "Ready" and c.get("status") == "True" for c in status.get("conditions", []) or [])
                if not ready:
                    bad.append(f"{name} Running but not Ready")
                continue
            bad.append(f"{name} phase={phase}")
        return (len(bad) == 0, bad)

    def verify_case(self, entry: dict, case_dir: Path) -> tuple[bool, str, float]:
        verify_dir = case_dir / "verify"
        verify_dir.mkdir(parents=True, exist_ok=True)
        start = time.monotonic()
        verify_cfg = entry.get("verify") or {}
        messages: list[str] = []
        releases = self._releases(entry)
        # Helm release statuses.
        status_file = verify_dir / "helm-status.txt"
        with status_file.open("w", encoding="utf-8") as out:
            for name, ns in releases:
                rc, text = self.capture([self.helm, "status", name, "-n", ns], timeout=90)
                out.write(f"=== {name} in {ns} (rc={rc}) ===\n{text}\n")
                if rc != 0 or "STATUS: deployed" not in text:
                    return False, f"helm status failed or not deployed for {name} in {ns} (rc={rc})", round(time.monotonic() - start, 3)
                messages.append(f"{name}: deployed")
        rc, text = self.capture([self.helm, "list", "-A"], timeout=90)
        (verify_dir / "helm-list.txt").write_text(text, encoding="utf-8")
        require_ready = bool(verify_cfg.get("requireAllPodsReady", True))
        timeout = int(verify_cfg.get("timeoutSeconds", 1800))
        expect_images = bool(verify_cfg.get("expectImagesFromRegistry", True))
        deadline = time.monotonic() + timeout
        namespaces = entry["namespaces"]
        final_bad: list[str] = []
        final_total = 0
        while True:
            all_bad: list[str] = []
            total = 0
            for ns in namespaces:
                rc, text = self.capture([self.kubectl, "-n", ns, "get", "pods", "-o", "json"], timeout=60)
                if rc != 0:
                    all_bad.append(f"{ns}: kubectl get pods failed (rc={rc})")
                    continue
                try:
                    items = json.loads(text).get("items", [])
                except json.JSONDecodeError:
                    all_bad.append(f"{ns}: invalid kubectl JSON")
                    continue
                total += len(items)
                ok, bad = self._pods_evaluate(items)
                if not ok:
                    all_bad.extend(f"{ns}: {item}" for item in bad)
            if require_ready and total == 0:
                all_bad.append("no pods found in expected namespaces")
            if not all_bad or time.monotonic() >= deadline:
                final_bad = all_bad
                final_total = total
                break
            time.sleep(5)
        (verify_dir / "pods.txt").write_text("", encoding="utf-8")
        imagery: set[str] = set()
        for ns in namespaces:
            rc, text = self.capture([self.kubectl, "-n", ns, "get", "pods", "-o", "wide"], timeout=60)
            with (verify_dir / "pods.txt").open("a", encoding="utf-8") as out:
                out.write(f"=== {ns} ===\n{text}\n")
            rc, text = self.capture([self.kubectl, "-n", ns, "get", "deploy,statefulset,daemonset,svc,pvc,jobs", "-o", "wide"], timeout=60)
            with (verify_dir / "workloads.txt").open("a", encoding="utf-8") as out:
                out.write(f"=== {ns} ===\n{text}\n")
            rc, text = self.capture([self.kubectl, "-n", ns, "get", "pods", "-o", "json"], timeout=60)
            if rc == 0:
                try:
                    for pod in json.loads(text).get("items", []):
                        spec = pod.get("spec", {}) or {}
                        for key in ("containers", "initContainers"):
                            for container in spec.get(key, []) or []:
                                if container.get("image"):
                                    imagery.add(container["image"])
                except json.JSONDecodeError:
                    pass
        (verify_dir / "images.txt").write_text("\n".join(sorted(imagery)) + ("\n" if imagery else ""), encoding="utf-8")
        if final_bad:
            return False, "pod readiness/health failed: " + "; ".join(final_bad[:8]), round(time.monotonic() - start, 3)
        if expect_images:
            prefix = self.registry_host + "/"
            external = sorted(image for image in imagery if not image.startswith(prefix))
            if external:
                return False, "images not sourced from the target registry: " + ", ".join(external[:6]), round(time.monotonic() - start, 3)
        messages.append(f"pods ready across {len(namespaces)} namespace(s)")
        return True, "; ".join(messages), round(time.monotonic() - start, 3)

    def destroy_case(self, entry: dict, case_dir: Path, app_path: str, *, keep_failed: bool = False) -> tuple[bool, str, float]:
        destroy_dir = case_dir / "destroy"
        destroy_dir.mkdir(parents=True, exist_ok=True)
        start = time.monotonic()
        log_path = destroy_dir / "destroy.log"
        cmd = self.kod_prefix() + ["destroy", "-p", app_path]
        if entry["kind"] == "chart":
            cmd += ["-d", entry["destroy"]["release"], "-n", entry["destroy"]["namespace"]]
        else:
            for value in entry["deploy"].get("stateValuesFiles", []) or []:
                cmd += ["-f", resolve_repo_path(str(value), self.repo_root)]
        rc, duration, log = self.run(cmd, log_path, case_dir, timeout=1800)
        if rc != 0:
            return False, f"kod destroy failed (rc={rc})", round(time.monotonic() - start, 3)
        messages = ["kod destroy completed"]
        # Releases should now be absent.
        status_after = destroy_dir / "helm-status-after.txt"
        with status_after.open("w", encoding="utf-8") as out:
            for name, ns in self._releases(entry):
                rc_st, text = self.capture([self.helm, "status", name, "-n", ns], timeout=90)
                out.write(f"=== {name} in {ns} (rc={rc_st}) ===\n{text}\n")
                if rc_st == 0:
                    return False, f"release {name} in {ns} still present after destroy", round(time.monotonic() - start, 3)
        msg_releases = "releases removed"
        # Namespace ownership and retention check.
        ns_file = destroy_dir / "namespaces-after.txt"
        with ns_file.open("w", encoding="utf-8") as out:
            for ns in entry["namespaces"]:
                rc_ns, text = self.capture([self.kubectl, "get", "namespace", ns, "-o", "json"], timeout=60)
                if rc_ns != 0:
                    out.write(f"=== {ns}: removed (rc={rc_ns}) ===\n{text}\n")
                    continue
                try:
                    labels = json.loads(text).get("metadata", {}).get("labels", {}) or {}
                except json.JSONDecodeError:
                    labels = {}
                out.write(f"=== {ns}: present ===\nlabels: {json.dumps(labels, sort_keys=True)}\n")
                if labels.get("app.kubernetes.io/managed-by") == "kod":
                    out.write("OWNERSHIP LABEL PRESENT AFTER DESTROY\n")
                    return False, f"Kod-owned namespace {ns} remained after destroy", round(time.monotonic() - start, 3)
        # CRD retention is recorded as an explicit expected exception.
        rc, after = self.capture([self.kubectl, "get", "crd", "-o", "name"], timeout=60)
        (destroy_dir / "crds-after.txt").write_text(after, encoding="utf-8")
        before_path = case_dir / "prepare" / "crds-before.txt"
        before = set(before_path.read_text(encoding="utf-8").split()) if before_path.exists() else set()
        after_set = set(after.split())
        added = sorted(after_set - before)
        (destroy_dir / "retained-crds.txt").write_text("\n".join(added) + ("\n" if added else ""), encoding="utf-8")
        msg_crds = f"retained CRDs: {len(added)}"
        # Reset namespaces for the next serial case (except default), even after destroy.
        cleanup_log = destroy_dir / "namespace-cleanup.log"
        with cleanup_log.open("w", encoding="utf-8") as clog:
            for ns in entry["namespaces"]:
                if ns == "default" or ns in self.preserve_namespaces:
                    clog.write(f"skip default namespace {ns}\n")
                    if ns in self.preserve_namespaces:
                        clog.write(f"preserve namespace {ns} (requested)\n")
                    continue
                rc_del, out = self.capture([self.kubectl, "delete", "namespace", ns, "--ignore-not-found", "--wait=true", "--timeout=180s"], timeout=200)
                clog.write(f"delete namespace {ns}: rc={rc_del}\n{out}\n")
        messages += [msg_releases, msg_crds]
        return True, "; ".join(messages), round(time.monotonic() - start, 3)

    def selected_entries(self, args: argparse.Namespace) -> list[dict]:
        entries = self.manifest.get("entries", [])
        if args.case:
            wanted = set(args.case)
            entries = [entry for entry in entries if entry.get("id") in wanted]
        if args.after:
            ids = [entry.get("id") for entry in self.manifest.get("entries", [])]
            if args.after in ids:
                start = ids.index(args.after) + 1
                entries = [entry for entry in entries if entry.get("id") in ids[start:]]
        return entries

    def already_passed(self) -> set[str]:
        passed: set[str] = set()
        if not self.progress_path.exists():
            return passed
        for line in self.progress_path.read_text(encoding="utf-8").splitlines():
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                continue
            if event.get("event") == "case_finished":
                if event.get("status") == "passed":
                    passed.add(str(event.get("case")))
        return passed

    def update_summary(self) -> None:
        merged: dict[str, dict] = {}
        if self.summary_json.exists():
            try:
                previous = json.loads(self.summary_json.read_text(encoding="utf-8"))
                for case in previous.get("cases", []):
                    if isinstance(case, dict) and case.get("id"):
                        merged[str(case["id"])] = case
            except (json.JSONDecodeError, OSError):
                merged = {}
        for result in self.results:
            merged[result["id"]] = result
        ordered: list[dict] = []
        for entry in self.manifest.get("entries", []):
            cid = entry.get("id")
            if cid in merged:
                ordered.append(merged[cid])
        for cid, result in merged.items():
            if cid not in {e.get("id") for e in self.manifest.get("entries", [])}:
                ordered.append(result)
        counts = {"passed": 0, "failed": 0, "blocked": 0}
        for result in ordered:
            if result["status"] in counts:
                counts[result["status"]] += 1
        write_json(self.summary_json, {"generatedAt": utc_now(), "manifest": str(self.manifest_path), "counts": counts, "cases": ordered})
        lines = [
            "# Kod S07 E2E sequence summary",
            "",
            f"Generated: {utc_now()}",
            "",
            f"- Passed: {counts['passed']}",
            f"- Failed: {counts['failed']}",
            f"- Blocked: {counts['blocked']}",
            "",
            "| Case | Kind | Status | Package | Populate | Deploy | Verify | Destroy | Message |",
            "|------|------|--------|---------|----------|--------|--------|---------|---------|",
        ]
        for result in ordered:
            stages = result.get("stages", {})
            def st(name: str) -> str:
                value = stages.get(name)
                if not value:
                    return "-"
                return value.get("status", "-")
            lines.append(
                f"| {result['id']} | {result['kind']} | {result['status']} | {st('package')} | {st('populate')} | {st('deploy')} | {st('verify')} | {st('destroy')} | {result.get('message', '')} |"
            )
        self.summary_md.write_text("\n".join(lines) + "\n", encoding="utf-8")

    def run_case(self, entry: dict) -> dict:
        cid = entry["id"]
        case_dir = self.evidence_dir / "cases" / cid
        if case_dir.exists() and not getattr(self.args, "reuse_app", False):
            shutil.rmtree(case_dir)
        case_dir.mkdir(parents=True, exist_ok=True)
        self.case_tmpdir = case_dir / "work" / "tmp"
        self.case_tmpdir.mkdir(parents=True, exist_ok=True)
        result = {
            "id": cid,
            "kind": entry["kind"],
            "status": "running",
            "expectedBlocked": bool(entry.get("expectedBlocked", False)),
            "notes": entry.get("notes", ""),
            "stages": {},
            "startedAt": utc_now(),
        }
        self.record({"event": "case_started", "case": cid, "kind": entry["kind"]})
        app_path = ""
        app_info: dict = {}
        keep_failed = bool(self.args.keep_failed)
        try:
            ok, message, duration = self.prepare_case(entry, case_dir)
            result["stages"]["prepare"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
            if not ok:
                raise RuntimeError(f"prepare failed: {message}")
            if getattr(self.args, "reuse_app", False):
                existing = sorted((case_dir / "work").glob("*.kodapp"), key=lambda p: p.stat().st_mtime)
                if not existing:
                    raise RuntimeError("--reuse-app requested but no .kodapp exists in the case work directory")
                app_path = str(existing[-1])
                result["stages"]["package"] = {"status": "passed", "durationSeconds": 0.0, "message": "reused existing .kodpkg/.kodoci (not rerun)"}
                result["stages"]["populate"] = {"status": "passed", "durationSeconds": 0.0, "message": "reused existing .kodapp (not rerun)"}
            else:
                ok, message, duration, pkg_info = self.package_case(entry, case_dir)
                result["stages"]["package"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
                if not ok:
                    raise RuntimeError(f"package failed: {message}")
                ok, message, duration, pop_info = self.populate_case(entry, case_dir, pkg_info)
                result["stages"]["populate"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
                if not ok:
                    raise RuntimeError(f"populate failed: {message}")
                app_path = pop_info.get("kodapp", "")
                app_info = pop_info
            if not app_path:
                raise RuntimeError("populate did not return a .kodapp path")
            ok, message, duration = self.deploy_case(entry, case_dir, app_path)
            result["stages"]["deploy"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
            if not ok:
                raise RuntimeError(f"deploy failed: {message}")
            ok, message, duration = self.verify_case(entry, case_dir)
            result["stages"]["verify"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
            if not ok:
                raise RuntimeError(f"verify failed: {message}")
            if getattr(self.args, "skip_destroy", False):
                result["stages"]["destroy"] = {"status": "skipped", "durationSeconds": 0.0, "message": "destroy skipped by --skip-destroy (dependency retained)"}
                result["status"] = "passed"
                result["message"] = "package/populate/deploy/verify passed; destroy skipped by request"
            else:
                ok, message, duration = self.destroy_case(entry, case_dir, app_path, keep_failed=keep_failed)
                result["stages"]["destroy"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": message}
                if not ok:
                    raise RuntimeError(f"destroy failed: {message}")
                result["status"] = "passed"
                result["message"] = "all stages passed"
        except RuntimeError as exc:
            error_message = str(exc)
            result["message"] = error_message
            if entry.get("expectedBlocked", False):
                result["status"] = "blocked"
            else:
                result["status"] = "failed"
            # Best-effort teardown if deploy may have partially installed resources.
            if app_path and not getattr(self.args, "skip_destroy", False) and not result["stages"].get("destroy"):
                ok, message, duration = self.destroy_case(entry, case_dir, app_path, keep_failed=keep_failed)
                result["stages"]["destroy"] = {"status": "passed" if ok else "failed", "durationSeconds": duration, "message": "best-effort cleanup: " + message}
            # Reset namespaces unless the caller asked to keep failed state.
            if not keep_failed:
                cleanup_log = case_dir / "failure-namespace-cleanup.log"
                with cleanup_log.open("w", encoding="utf-8") as clog:
                    for ns in entry["namespaces"]:
                        if ns == "default" or ns in self.preserve_namespaces:
                            clog.write("skip default namespace\n")
                            if ns in self.preserve_namespaces:
                                clog.write(f"preserve namespace {ns} (requested)\n")
                            continue
                        rc_del, out = self.capture([self.kubectl, "delete", "namespace", ns, "--ignore-not-found", "--wait=true", "--timeout=180s"], timeout=200)
                        clog.write(f"delete namespace {ns}: rc={rc_del}\n{out}\n")
        finally:
            result["finishedAt"] = utc_now()
            result["evidenceDir"] = str(case_dir)
            # Large package/.kodapp working archives are only needed during the
            # case; retain them only when explicitly requested or when a failed
            # case must be preserved with --keep-failed.
            keep_artifacts = getattr(self.args, "keep_artifacts", False) or getattr(self.args, "reuse_app", False) or (
                keep_failed and result["status"] in ("failed", "blocked")
            )
            if not keep_artifacts:
                shutil.rmtree(case_dir / "work", ignore_errors=True)
            self.results.append(result)
            self.update_summary()
            self.record({"event": "case_finished", "case": cid, "status": result["status"], "message": result["message"]})
        return result

    def execute(self, entries: list[dict]) -> int:
        self.evidence_dir.mkdir(parents=True, exist_ok=True)
        (self.evidence_dir / "cases").mkdir(parents=True, exist_ok=True)
        shutil.copy2(self.manifest_path, self.evidence_dir / "manifest-frozen.yaml")
        already = self.already_passed() if self.args.resume and not self.args.force else set()
        for entry in entries:
            if entry["id"] in already:
                print(f"SKIP (already passed): {entry['id']}")
                continue
            print(f"RUN {entry['id']} ...", flush=True)
            result = self.run_case(entry)
            print(f"{result['status'].upper()} {entry['id']}: {result['message']}", flush=True)
            if self.args.fail_fast and result["status"] != "passed":
                print("Stopping early because --fail-fast was set.", flush=True)
                break
        return 0 if all(result["status"] != "failed" for result in self.results) else 1


def print_dry_run(entries: list[dict], manifest: dict, runner_anchor: str, repo_root: Path) -> None:
    for entry in entries:
        print(f"[{entry['id']}] ({entry['kind']})")
        for argv in entry.get("prePackageCommands", []) or []:
            print("  pre:   " + shlex.join(argv))
        resolved, _ = resolve_package_args([str(a) for a in entry["package"]["args"]], repo_root)
        print("  pkg:   " + shlex.join(["kod", "package", "--cleanup"] + resolved))
        print("  pop:   " + shlex.join(["kod", "populate", "-p", "<kodpkg>", "-r", manifest["registry"], "-o", "<case>/app.kodapp", "--no-docker-fallback"]))
        deploy_args = ["kod", "deploy", "-p", "<app.kodapp>", "--wait", "-s", str((entry.get("deploy") or {}).get("pullSecret", "kod-zot-pull"))]
        if entry["kind"] == "chart":
            deploy_args += ["-n", entry["deploy"]["namespace"], "-d", entry["deploy"]["release"]]
        print("  deploy:" + shlex.join(deploy_args))
        print("  destroy:" + shlex.join(["kod", "destroy", "-p", "<app.kodapp>"]))


def main() -> int:
    parser = argparse.ArgumentParser(description="Kod S07 serial E2E sequence runner")
    parser.add_argument("--manifest", type=Path, default=Path(__file__).resolve().parents[1] / "sequence-v0.6.0.yaml")
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[3])
    parser.add_argument("--evidence-dir", type=Path, default=Path.home() / "kod-e2e" / "evidence" / dt.datetime.now(dt.timezone.utc).strftime("run-%Y%m%dT%H%M%SZ"))
    parser.add_argument("--trust-anchor", type=Path, default=Path.home() / "kod-e2e" / "trust-anchor.yaml")
    parser.add_argument("--signing-env", type=Path, default=Path.home() / ".config" / "kod-e2e" / "signing.env")
    parser.add_argument("--docker-config", type=Path, default=Path.home() / ".docker" / "config.json")
    parser.add_argument("--kubeconfig", type=Path, default=Path.home() / ".kube" / "config")
    parser.add_argument("--tools-dir", type=Path, default=Path("/opt/kod-tools/bin"))
    parser.add_argument("--case", action="append", help="Run only the named case (repeatable)")
    parser.add_argument("--after", help="Start after the named case (manifest order)")
    parser.add_argument("--from", dest="after", help="Alias for --after")
    parser.add_argument("--fail-fast", action="store_true")
    parser.add_argument("--keep-failed", action="store_true")
    parser.add_argument("--keep-artifacts", action="store_true", help="Retain package/.kodapp working archives in the evidence directory")
    parser.add_argument("--skip-destroy", action="store_true", help="Stop after verify and retain deployed resources (dependency prerequisite runs)")
    parser.add_argument("--preserve-namespace", action="append", help="Do not reset the named namespace during prepare or cleanup (repeatable)")
    parser.add_argument("--reuse-app", action="store_true", help="Reuse an existing .kodapp in the case work directory instead of re-running package/populate")
    parser.add_argument("--resume", action="store_true")
    parser.add_argument("--force", action="store_true")
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--check-manifest", action="store_true")
    args = parser.parse_args()

    try:
        manifest = load_manifest(args.manifest)
    except Exception as exc:
        print(f"Failed to load manifest: {exc}", file=sys.stderr)
        return 2
    errors, charts, helmfiles = validate_manifest(manifest, args.repo_root.resolve())
    if errors:
        print("Manifest invalid:", file=sys.stderr)
        for error in errors:
            print(f"  - {error}", file=sys.stderr)
        return 2
    if args.check_manifest:
        print(f"Manifest valid: {len(manifest['entries'])} entries ({charts} charts, {helmfiles} helmfiles)")
        return 0
    # Pre-flight existence checks for runtime files.
    for field, path in (("trust anchor", args.trust_anchor), ("signing env", args.signing_env), ("Docker config", args.docker_config), ("kubeconfig", args.kubeconfig)):
        if not path.exists():
            print(f"Missing {field}: {path}", file=sys.stderr)
            return 2
    if args.dry_run:
        try:
            runner = Runner(args, manifest)
        except ValueError as exc:
            print(str(exc), file=sys.stderr)
            return 2
        print_dry_run(runner.selected_entries(args), manifest, str(args.trust_anchor), args.repo_root.resolve())
        return 0
    try:
        runner = Runner(args, manifest)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        return 2
    entries = runner.selected_entries(args)
    if not entries:
        print("No matching manifest entries selected.", file=sys.stderr)
        return 2
    print(f"Running {len(entries)} case(s) serially; evidence: {args.evidence_dir}")
    return runner.execute(entries)


if __name__ == "__main__":
    sys.exit(main())
