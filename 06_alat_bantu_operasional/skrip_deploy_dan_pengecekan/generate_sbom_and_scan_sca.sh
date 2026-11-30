#!/usr/bin/env bash
# ==============================================================================
# SOFTWARE SUPPLY CHAIN SECURITY (SCA) & SBOM GENERATOR PIPELINE
# Generates live SPDX-2.3 SBOM from go.mod & Python requirements, then executes
# real vulnerability scanners (govulncheck / pip-audit) fail-closed.
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
OUTPUT_DIR="${PROJECT_ROOT}/artifacts/security"

mkdir -p "${OUTPUT_DIR}"

TIMESTAMP=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
SBOM_FILE="${OUTPUT_DIR}/sbom_manifest.json"
REPORT_FILE="${OUTPUT_DIR}/sca_vulnerability_report.json"

echo "======================================================================"
echo "SOFTWARE SUPPLY CHAIN SECURITY (SCA) & SBOM GENERATOR PIPELINE"
echo "======================================================================"

echo "[1/3] Generating live SPDX-2.3 SBOM from go.mod & 04_otak_ai_python/requirements.txt..."
python3 - <<PYEOF
import json, pathlib, subprocess

root = pathlib.Path("${PROJECT_ROOT}")
packages = []

req_file = root / "04_otak_ai_python" / "requirements.txt"
if req_file.exists():
    for raw in req_file.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        name, _, ver = line.partition("==")
        packages.append({
            "name": name.strip(),
            "versionInfo": ver.strip() or "unspecified",
            "ecosystem": "PyPI",
            "sourceFile": str(req_file.relative_to(root)),
        })

if (root / "go.mod").exists():
    try:
        res = subprocess.run(["go", "list", "-m", "-json", "all"], cwd=root, capture_output=True, text=True, check=False)
        dec = json.JSONDecoder()
        idx = 0
        txt = res.stdout
        while idx < len(txt):
            while idx < len(txt) and txt[idx].isspace():
                idx += 1
            if idx >= len(txt):
                break
            obj, end = dec.raw_decode(txt, idx)
            idx = end
            if not obj.get("Main"):
                packages.append({
                    "name": obj.get("Path", ""),
                    "versionInfo": obj.get("Version", "unspecified"),
                    "ecosystem": "Go",
                    "sourceFile": "go.mod",
                })
    except Exception as exc:
        print(f"[WARN] Failed Go module enumeration: {exc}")

sbom = {
    "spdxVersion": "SPDX-2.3",
    "dataLicense": "CC0-1.0",
    "SPDXID": "SPDXRef-DOCUMENT",
    "name": "OSI-Enterprise-AIOps-System",
    "documentNamespace": f"https://osi-aiops.enterprise/spdx/${TIMESTAMP}",
    "creationInfo": {"created": "${TIMESTAMP}", "creators": ["Tool: OSI-SCA-Live-Generator"]},
    "packageCount": len(packages),
    "packages": packages,
}
pathlib.Path("${SBOM_FILE}").write_text(json.dumps(sbom, indent=2), encoding="utf-8")
print(f"SBOM written ({len(packages)} packages) -> ${SBOM_FILE}")
PYEOF

echo "[2/3] Executing real SCA vulnerability scanners (govulncheck / pip-audit)..."
GO_SCAN_STATUS="SCANNER_NOT_INSTALLED"
PY_SCAN_STATUS="SCANNER_NOT_INSTALLED"
FAIL_GATE=0

if command -v govulncheck >/dev/null 2>&1; then
    if (cd "${PROJECT_ROOT}" && govulncheck ./... > "${OUTPUT_DIR}/govulncheck.log" 2>&1); then
        GO_SCAN_STATUS="PASSED"
    else
        GO_SCAN_STATUS="VULNERABILITIES_OR_ERROR"
        FAIL_GATE=1
    fi
else
    FAIL_GATE=1
fi

if command -v pip-audit >/dev/null 2>&1; then
    if pip-audit -r "${PROJECT_ROOT}/04_otak_ai_python/requirements.txt" > "${OUTPUT_DIR}/pip_audit.log" 2>&1; then
        PY_SCAN_STATUS="PASSED"
    else
        PY_SCAN_STATUS="VULNERABILITIES_OR_ERROR"
        FAIL_GATE=1
    fi
else
    FAIL_GATE=1
fi

cat <<EOF > "${REPORT_FILE}"
{
  "scan_timestamp": "${TIMESTAMP}",
  "scanned_targets": ["go.mod", "04_otak_ai_python/requirements.txt"],
  "go_govulncheck_status": "${GO_SCAN_STATUS}",
  "python_pip_audit_status": "${PY_SCAN_STATUS}",
  "overall_status": "$([ ${FAIL_GATE} -eq 0 ] && echo "PASSED" || echo "FAILED_OR_INCOMPLETE")"
}
EOF

echo "SCA Report written -> ${REPORT_FILE}"
if [ "${FAIL_GATE}" -ne 0 ]; then
    echo "[FAIL-CLOSED] Real SCA gate incomplete/failed (go=${GO_SCAN_STATUS}, python=${PY_SCAN_STATUS})."
    exit 1
fi
echo "[PASS] Real SCA scans completed with 0 reported issues."
