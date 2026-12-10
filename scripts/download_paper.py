#!/usr/bin/env python3
"""Download a paper as HTML from a URL and save it to a file."""

from __future__ import annotations

import sys
from pathlib import Path
import urllib.request


def download(url: str, dest: Path) -> None:
    req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    with urllib.request.urlopen(req, timeout=30) as resp:
        content = resp.read()
    dest.write_bytes(content)
    print(f"Saved {dest} ({len(content)} bytes)")


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print("Usage: python3 download_paper.py URL OUTPUT_PATH")
        return 1
    download(argv[1], Path(argv[2]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))