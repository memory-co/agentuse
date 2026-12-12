"""Generate or verify all language SDKs from the actual registered Server API."""

import argparse
import hashlib
import json
import re
import subprocess
from pathlib import Path

import dynamic
import golang
from model import nullable_references, operations

SDK = Path(__file__).resolve().parents[1]
ROOT = SDK.parent


def release_version():
    chart = (ROOT / "deploy/helm/agentuse/Chart.yaml").read_text()
    match = re.search(r'^appVersion:\s*"?v?(\d+\.\d+\.\d+)"?\s*$', chart, re.MULTILINE)
    if not match:
        raise SystemExit("Expected appVersion in vMAJOR.MINOR.PATCH form in Chart.yaml")
    return match[1]


def generate(version):
    data = subprocess.check_output(["go", "run", "./server/cmd/agentuse-openapi"], cwd=ROOT)
    document = json.loads(data)
    doc = nullable_references(document)
    schemas = dict(sorted(doc["components"]["schemas"].items()))
    ops = list(operations(doc))
    print(f"Server v{version}: {len(ops)} HTTP operations, {len(schemas)} schemas")
    js, ts = dynamic.node(schemas, ops, version)
    # Include constraints and defaults that are not expressible in every language.
    contract = json.dumps(
        [document["paths"], document["components"]["schemas"]], sort_keys=True, separators=(",", ":")
    )
    yield "openapi.sha256", hashlib.sha256(contract.encode()).hexdigest() + "\n"
    yield "golang/api/generated.go", golang.generate(schemas, ops, version)
    yield "nodejs/generated.js", js
    yield "nodejs/generated.d.ts", ts
    yield "python/agentuse/api.py", dynamic.python(schemas, ops, version)
    for path in ("nodejs/package.json", "python/pyproject.toml"):
        text = (SDK / path).read_text()
        text, count = re.subn(r'(?m)^(\s*(?:"version": |version = ))"[^"]+"', rf'\1"{version}"', text)
        if count != 1:
            raise ValueError(f"Cannot set version in {path}")
        yield path, text


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--version", help="verify against a release tag")
    args = parser.parse_args()
    version = release_version()
    if args.version and args.version.lstrip("v") != version:
        parser.error(f"{args.version} differs from Chart.yaml appVersion v{version}")
    stale = []
    for path, content in generate(version):
        target = SDK / path
        if target.exists() and target.read_bytes() == content.encode():
            continue
        if args.check:
            stale.append(path)
        else:
            target.write_bytes(content.encode())
    if stale:
        raise SystemExit(f"Stale SDK files: {', '.join(stale)}. Run make sdk-generate.")


if __name__ == "__main__":
    main()
