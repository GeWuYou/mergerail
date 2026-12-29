#!/usr/bin/env python3
"""Validate the MergeRail Kubernetes Helm chart structure, security defaults, and neutrality.

Uses only the Python standard library so CI and local governance checks run without
external YAML or Helm CLI dependencies.
"""

from __future__ import annotations

import argparse
from dataclasses import dataclass
from pathlib import Path
import re
import sys


CHART_REL_DIR = Path("deployments/helm/mergerail")

REQUIRED_TEMPLATES: tuple[str, ...] = (
    "_helpers.tpl",
    "deployment.yaml",
    "service.yaml",
    "ingress.yaml",
    "pdb.yaml",
    "servicemonitor.yaml",
    "networkpolicy.yaml",
    "configmap.yaml",
    "secret.yaml",
)

TEMPLATE_KIND_EXPECTATIONS: dict[str, str] = {
    "deployment.yaml": "Deployment",
    "service.yaml": "Service",
    "ingress.yaml": "Ingress",
    "pdb.yaml": "PodDisruptionBudget",
    "servicemonitor.yaml": "ServiceMonitor",
    "networkpolicy.yaml": "NetworkPolicy",
    "configmap.yaml": "ConfigMap",
    "secret.yaml": "Secret",
}

FORBIDDEN_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("hardcoded-secret", re.compile(r"\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{12,}|mrk_[A-Za-z0-9_-]{12,}|AKIA[0-9A-Z]{16})\b")),
    ("private-key-material", re.compile(r"BEGIN [A-Z0-9 ]*PRIVATE KEY")),
    ("private-network-host", re.compile(r"https?://(?:10\.\d+\.\d+\.\d+|192\.168\.\d+\.\d+|100\.\d+\.\d+\.\d+|172\.(?:1[6-9]|2\d|3[01])\.\d+\.\d+)|\.ts\.net\b", re.IGNORECASE)),
    ("machine-local-path", re.compile(r"(?:/home/[a-zA-Z0-9._-]+/|/Users/[a-zA-Z0-9._-]+/|[A-Za-z]:\\Users\\)")),
    ("downstream-repo-ref", re.compile(r"(?:github\.com|ghcr\.io)/gewuyou/(?!mergerail(?:[/:\"' \t\r\n]|$))[a-zA-Z0-9._-]+", re.IGNORECASE)),
)

URL_RE = re.compile(r"https?://[^\s\"'<>]+", re.IGNORECASE)
ALLOWED_PUBLIC_URL_PREFIXES = (
    "https://github.com/gewuyou/mergerail",
    "https://forge.example.com",
    "https://mergerail.example.com",
    "http://example.com",
    "https://example.com",
)


@dataclass(frozen=True)
class Finding:
    code: str
    path: str
    message: str

    def format(self) -> str:
        return f"[{self.code}] {self.path} — {self.message}"


def repo_root_default() -> Path:
    return Path(__file__).resolve().parents[2]


def _check_chart_yaml(chart_dir: Path) -> list[Finding]:
    findings: list[Finding] = []
    rel = (CHART_REL_DIR / "Chart.yaml").as_posix()
    chart_file = chart_dir / "Chart.yaml"
    if not chart_file.is_file():
        return [Finding("chart-missing", rel, "Chart.yaml does not exist")]

    text = chart_file.read_text(encoding="utf-8")
    required_patterns = (
        ("chart-api-version", r"(?m)^apiVersion:\s*v2\s*$", "Chart.yaml must declare apiVersion: v2"),
        ("chart-name", r"(?m)^name:\s*mergerail\s*$", "Chart.yaml must declare name: mergerail"),
        ("chart-type", r"(?m)^type:\s*application\s*$", "Chart.yaml must declare type: application"),
        ("chart-version", r"(?m)^version:\s*[\"']?\d+\.\d+\.\d+(?:[-+][^\s\"']+)?[\"']?\s*$", "Chart.yaml must declare a valid semver version"),
        ("chart-app-version", r"(?m)^appVersion:\s*[\"']?[^\s\"']+[\"']?\s*$", "Chart.yaml must declare a non-empty appVersion"),
    )
    for code, pattern, msg in required_patterns:
        if not re.search(pattern, text):
            findings.append(Finding(code, rel, msg))
    return findings


def _check_values_yaml(chart_dir: Path) -> list[Finding]:
    findings: list[Finding] = []
    rel = (CHART_REL_DIR / "values.yaml").as_posix()
    values_file = chart_dir / "values.yaml"
    if not values_file.is_file():
        return [Finding("values-missing", rel, "values.yaml does not exist")]

    text = values_file.read_text(encoding="utf-8")
    required_checks = (
        ("nonroot-required", r"(?m)^\s*runAsNonRoot:\s*true\s*$", "values.yaml must set runAsNonRoot: true"),
        ("nonroot-uid", r"(?m)^\s*runAsUser:\s*65532\s*$", "values.yaml must set runAsUser: 65532"),
        ("nonroot-gid", r"(?m)^\s*runAsGroup:\s*65532\s*$", "values.yaml must set runAsGroup: 65532"),
        ("nonroot-fsgroup", r"(?m)^\s*fsGroup:\s*65532\s*$", "values.yaml must set fsGroup: 65532"),
        ("no-priv-escalation", r"(?m)^\s*allowPrivilegeEscalation:\s*false\s*$", "values.yaml must set allowPrivilegeEscalation: false"),
        ("readonly-rootfs", r"(?m)^\s*readOnlyRootFilesystem:\s*true\s*$", "values.yaml must set readOnlyRootFilesystem: true"),
        ("drop-all-caps", r"(?ms)^\s*drop:\s*(?:\[\s*[\"']?ALL[\"']?\s*\]|\n\s*-\s*[\"']?ALL[\"']?\s*$)", "values.yaml must drop ALL Linux capabilities"),
        ("probe-health", r"/api/v1/health\b", "values.yaml must configure /api/v1/health probe path"),
        ("probe-ready", r"/api/v1/ready\b", "values.yaml must configure /api/v1/ready probe path"),
        ("storage-driver", r"(?m)^\s*driver:\s*(?:postgres|sqlite)\s*$", "values.yaml must configure a valid storage.driver (postgres or sqlite)"),
        ("image-repo", r"(?m)^\s*repository:\s*ghcr\.io/gewuyou/mergerail\s*$", "values.yaml must reference ghcr.io/gewuyou/mergerail"),
    )
    for code, pattern, msg in required_checks:
        if not re.search(pattern, text):
            findings.append(Finding(code, rel, msg))

    replica_match = re.search(r"(?m)^replicaCount:\s*(\d+)\s*$", text)
    if not replica_match or int(replica_match.group(1)) != 1:
        findings.append(Finding("lightweight-replicas", rel, "values.yaml must default replicaCount to 1 for lightweight single-replica operation"))

    return findings


def _check_templates(chart_dir: Path) -> list[Finding]:
    findings: list[Finding] = []
    tpl_dir = chart_dir / "templates"
    if not tpl_dir.is_dir():
        return [Finding("templates-dir-missing", (CHART_REL_DIR / "templates").as_posix(), "templates/ directory does not exist")]

    for tpl_name in REQUIRED_TEMPLATES:
        tpl_path = tpl_dir / tpl_name
        rel = (CHART_REL_DIR / "templates" / tpl_name).as_posix()
        if not tpl_path.is_file():
            findings.append(Finding("template-missing", rel, f"required template {tpl_name} is missing"))
            continue
        text = tpl_path.read_text(encoding="utf-8")
        if not text.strip():
            findings.append(Finding("template-empty", rel, f"template {tpl_name} must not be empty"))
            continue
        if text.count("{{") != text.count("}}"):
            findings.append(Finding("template-braces", rel, f"unbalanced Helm template delimiters in {tpl_name}"))

        expected_kind = TEMPLATE_KIND_EXPECTATIONS.get(tpl_name)
        if expected_kind and not re.search(rf"(?m)^kind:\s*{re.escape(expected_kind)}\s*$", text):
            findings.append(Finding("template-kind", rel, f"{tpl_name} must declare kind: {expected_kind}"))

        if tpl_name == "deployment.yaml":
            for code, needle, msg in (
                ("deploy-pod-sec", "podSecurityContext", "deployment.yaml must wire podSecurityContext"),
                ("deploy-sec", "securityContext", "deployment.yaml must wire container securityContext"),
                ("deploy-liveness", "livenessProbe:", "deployment.yaml must wire livenessProbe"),
                ("deploy-readiness", "readinessProbe:", "deployment.yaml must wire readinessProbe"),
                ("deploy-instance-id", "MERGERAIL_INSTANCE_ID", "deployment.yaml must wire MERGERAIL_INSTANCE_ID"),
                ("deploy-metadata-name", "metadata.name", "deployment.yaml must source MERGERAIL_INSTANCE_ID from metadata.name"),
                ("deploy-mount-tmp", "mountPath: /tmp", "deployment.yaml must mount /tmp for readOnlyRootFilesystem"),
                ("deploy-home-tmp", "name: HOME", "deployment.yaml must set HOME=/tmp for readOnlyRootFilesystem"),
                ("deploy-mount-data", "mountPath: /data", "deployment.yaml must mount /data for git cache/storage"),
            ):
                if needle not in text:
                    findings.append(Finding(code, rel, msg))

        if tpl_name == "ingress.yaml":
            for code, needle, msg in (
                ("ingress-sse-buffering", "proxy-buffering", "ingress.yaml must configure unbuffered SSE proxy annotations"),
                ("ingress-deny-internal", "webhook|metrics", "ingress.yaml must deny external /webhook and /metrics paths by default"),
            ):
                if needle not in text:
                    findings.append(Finding(code, rel, msg))

    return findings


def _check_neutrality_and_hygiene(chart_dir: Path) -> list[Finding]:
    findings: list[Finding] = []
    for file_path in sorted(chart_dir.rglob("*")):
        if not file_path.is_file():
            continue
        rel = (CHART_REL_DIR / file_path.relative_to(chart_dir)).as_posix()
        text = file_path.read_text(encoding="utf-8")
        for code, pattern in FORBIDDEN_PATTERNS:
            if pattern.search(text):
                findings.append(Finding(code, rel, f"chart file matches forbidden pattern {code}"))
        if file_path.name in ("Chart.yaml", "values.yaml"):
            for url in URL_RE.findall(text):
                lower = url.lower()
                if not any(lower.startswith(prefix) for prefix in ALLOWED_PUBLIC_URL_PREFIXES):
                    findings.append(
                        Finding(
                            "non-neutral-url",
                            rel,
                            f"URL {url!r} is not an allowed public/example URL in chart defaults",
                        )
                    )
    return findings


def validate_helm_chart(repo_root: Path) -> list[Finding]:
    chart_dir = (repo_root / CHART_REL_DIR).resolve()
    if not chart_dir.is_dir():
        return [Finding("chart-dir-missing", CHART_REL_DIR.as_posix(), f"Helm chart directory not found: {chart_dir}")]

    findings: list[Finding] = []
    findings.extend(_check_chart_yaml(chart_dir))
    findings.extend(_check_values_yaml(chart_dir))
    findings.extend(_check_templates(chart_dir))
    findings.extend(_check_neutrality_and_hygiene(chart_dir))
    return findings


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Validate MergeRail Kubernetes Helm chart.")
    parser.add_argument("--repo-root", default=str(repo_root_default()), help="Repository root directory")
    args = parser.parse_args(argv)

    repo_root = Path(args.repo_root).resolve()
    findings = validate_helm_chart(repo_root)
    if findings:
        print(f"✗ Helm chart check failed with {len(findings)} finding(s):", file=sys.stderr)
        for item in findings:
            print(f"  {item.format()}", file=sys.stderr)
        return 1

    print(f"✓ Helm chart valid ({CHART_REL_DIR.as_posix()}: Chart.yaml, values.yaml, {len(REQUIRED_TEMPLATES)} required templates, nonroot 65532, probes, HA & neutrality)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
