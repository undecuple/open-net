# Local documentation index

This prototype searches the five public C headers, headings in `docs/` and its immediate subfolders,
and the validated feature list. The HTML works offline, including when opened from a file manager.

## Build

From the repository root, use a fresh temporary directory outside the checkout. The XML config inherits
the settings in [Doxyfile](Doxyfile). Use the same checkout for Doxygen and the index so line numbers match.

```sh
out=$(mktemp -d)
export OPEN_NET_DOCS_OUTPUT="$out" OPEN_NET_DOCS_VERSION="$(cat VERSION)"
doxygen docs/Doxyfile.xml
python3 tools/docs_index.py --doxygen-xml "$out/xml" --out "$out/index" --revision "$(git rev-parse --short HEAD)"
```

Without Doxygen, skip the XML step and use the header scanner for functions and constants.

```sh
out=$(mktemp -d)
python3 tools/docs_index.py --no-doxygen --out "$out/index"
```

Open `$out/index/index.html` in a browser. Press `/` to focus search and Escape to clear it.
The adjacent `catalog.json` contains the same records. The revision defaults to `unknown`.

Paths are plain text by default. Pass `--source-base URL` with the repository file viewer prefix for the
indexed revision to link to files and headings. Add drafts with `--proposal first.md second.md`. They
appear under All and Proposals, labelled **proposal, not released**, and have no source links.

In a Git checkout only tracked files in `docs/` become guides, so a local draft stays out unless it is
passed with `--proposal`. Every path in the catalog is relative to the repository root; a proposal from
outside the checkout keeps only its file name.

## Tests

```sh
python3 -m unittest -v tools.test_docs_index
node --test tools/docs_index.test.js
```
