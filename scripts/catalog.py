#!/usr/bin/env python3
"""Build an external Silo catalog from release binaries."""

import hashlib
import json
import os
from pathlib import Path

tag = os.environ["RELEASE_TAG"]
repo = os.environ["GITHUB_REPOSITORY"]
if not tag.startswith("v") or not tag[1:]:
    raise SystemExit("release tag must start with v")
manifest = json.loads(Path("manifest.json").read_text())
manifest["version"] = tag[1:]
manifest.pop("checksum", None)
manifest["supported_platforms"] = []
binaries = {}
for arch in ("amd64", "arm64"):
    platform = f"linux/{arch}"
    name = f"plugin-linux-{arch}"
    data = (Path("dist") / name).read_bytes()
    binaries[platform] = {
        "url": f"https://github.com/{repo}/releases/download/{tag}/{name}",
        "checksum": hashlib.sha256(data).hexdigest(),
    }
    manifest["supported_platforms"].append({"os": "linux", "arch": arch})
catalog = {"plugins": [{
    "manifest": manifest,
    "repo_url": f"https://github.com/{repo}",
    "tag": tag,
    "binaries": binaries,
}]}
Path("dist/catalog.json").write_text(json.dumps(catalog, indent=2) + "\n")
