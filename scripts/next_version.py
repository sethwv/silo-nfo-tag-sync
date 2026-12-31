#!/usr/bin/env python3
"""Print the next stable semantic version from newline-delimited Git tags."""

import re
import sys


def next_version(tags, bump):
    if bump not in {"Major", "Minor", "Patch"}:
        raise ValueError("bump must be Major, Minor, or Patch")
    versions = []
    for tag in tags:
        match = re.fullmatch(r"v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)", tag.strip())
        if match:
            versions.append(tuple(map(int, match.groups())))
    major, minor, patch = max(versions, default=(0, 0, 0))
    if bump == "Major":
        major, minor, patch = major + 1, 0, 0
    elif bump == "Minor":
        minor, patch = minor + 1, 0
    else:
        patch += 1
    return f"v{major}.{minor}.{patch}"


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: next_version.py Major|Minor|Patch")
    print(next_version(sys.stdin, sys.argv[1]))
