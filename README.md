# Soundgasm metadata for Silo

Describes recordings from soundgasm.net in Silo's audiobook libraries. No account or key is needed.

| In the library | What it gets |
| --- | --- |
| A performer's folder (`jane_sample/…`), which Silo shows as one audiobook | How many recordings the performer has, the most played ones, and their usual tags |
| A single file (`jane_sample - Title.m4a`) | That recording's own description and tags |

Both get the performer as author and narrator, and the rating XXX. The site has no pictures or dates, so
neither does the plugin. Performers who left the site, or were never on it, are not found.

## Install

1. In Silo's admin plugin page, add this repository:
   `https://raw.githubusercontent.com/gamingeek999/silo-plugin-metadata-soundgasm/main/index.json`
2. Install **Soundgasm Metadata** from the catalog. Silo then updates it from here.
3. In the library's audiobook provider chain, turn it on. It is off by default.
4. Give the audiobooks an author, as below, and scan the library.

## Authors

Silo matches an audiobook by itself only when the book has an author, and downloaded recordings rarely name
one. `add-authors.py` adds it from the folder and file names, in small `.opf` files next to the audio. It does
not touch the audio files.

    python3 add-authors.py /path/to/library           # shows what it would write
    python3 add-authors.py /path/to/library --write

For a few items, use Match on the item in Silo instead and search for the performer, for
`performer - Title`, or for a soundgasm.net link.

## File names

`performer - Title` and `Title_performer_1080p` both work, with or without the title's `[tags]`, and with a
title cut short by the downloader. A title that is not on the performer's page is left unmatched.

The site sends long pages slowly. When one takes longer than Silo waits, Silo tries again later and the page is
ready by then.

## Develop

`go test ./...` runs offline. `sh build.sh` builds `dist/` and writes `index.json`, the catalog Silo reads.
To release, raise `version` in `manifest.json`, commit, and run `sh release.sh`.
