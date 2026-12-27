#!/usr/bin/env python3
"""Tells Silo who made each audiobook in a library of Soundgasm recordings.

Silo matches an audiobook by itself only when it has an author, and these files
rarely carry one. For each performer's folder this writes a small metadata.opf,
and for each loose "performer - Title.m4a" a "performer - Title.opf", holding
only the performer's name. Audio files are not touched, and a folder or file
that already has an .opf or metadata.json is skipped.

    python3 add-authors.py /path/to/library           shows what it would write
    python3 add-authors.py /path/to/library --write   writes it
"""
import argparse
import os
import re
from xml.sax.saxutils import escape

AUDIO = (".m4a", ".m4b", ".mp3", ".opus", ".ogg", ".flac", ".wav")
OPF = """<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:creator opf:role="aut">{}</dc:creator>
  </metadata>
</package>
"""


def performer(name):
    """The performer in "performer - Title" or "Title_performer_1080p"."""
    m = re.match(r"(\S.{0,38}?\S)\s+-\s+\S", name) or re.search(r"_([A-Za-z0-9-]+)_\d{3,4}p$", name)
    return m[1] if m else None


def plan(library):
    """Yields (file to write, author), or (audio file, None) when unsure."""
    for entry in sorted(os.scandir(library), key=lambda e: e.name.lower()):
        if entry.name.startswith("."):
            continue
        if entry.is_dir():
            names = [n.lower() for n in os.listdir(entry.path)]
            if any(n.endswith(AUDIO) for n in names) and not any(n.endswith(".opf") or n == "metadata.json" for n in names):
                yield os.path.join(entry.path, "metadata.opf"), entry.name
        elif entry.name.lower().endswith(AUDIO):
            stem = os.path.splitext(entry.path)[0]
            if not os.path.exists(stem + ".opf"):
                who = performer(os.path.basename(stem))
                yield (stem + ".opf" if who else entry.path), who


def main():
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("library")
    args.add_argument("--write", action="store_true", help="write the files instead of listing them")
    args = args.parse_args()
    count = 0
    for path, author in plan(args.library):
        shown = os.path.relpath(path, args.library)
        if author is None:
            print(f"skipped, no performer in the name: {shown}")
            continue
        if args.write:
            with open(path, "x", encoding="utf-8", newline="\n") as f:
                f.write(OPF.format(escape(author)))
        print(f"{author}: {shown}")
        count += 1
    print(f"{count} files " + ("written" if args.write else "to write; add --write to do it"))


if __name__ == "__main__":
    main()
