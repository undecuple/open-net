# Project website and terminal view

The [project website](https://undecuple.github.io/open-net/) presents the feature list, settings,
installation guidance and docs from the deployed revision. The [Pages workflow](../.github/workflows/pages.yml)
runs on `site/` changes pushed to `main` or by manual dispatch. Deployment requires `PAGES_ENABLED=true`.
For `nightly` work, use the [guides in your checkout](README.md#which-build-to-use) and the local index.

When the release predates the rename, the container example builds the current checkout and links to
[the image for that release](renamed.md#container-tags). From v0.18.0 the site uses the new registry
path with the exact version tag. Both the plain page and the terminal read the same generated commands.

The plain document works without JavaScript. Phones start in this view. Choose **terminal view** to use
the menu and command line, or **plain view** to return.

## Numbered output

Each successful command appears as a file with a name, line-number gutter and frame. Wrapped text keeps one line number,
with an empty gutter beside continuation rows. The header and gutter numbers are excluded from text selection. Headings,
options, environment variables and numbers use the existing dark/light palette; colour is an additional cue.

Type `help` for commands. While typing, Tab or Right accepts a suggestion, Up/Down chooses a suggestion, and Esc closes it.
With no suggestion open, Up/Down recalls command history. Commands and settings are read from the site's data; the site
does not connect to a game server or change its configuration.

The site has one dark theme and stores nothing in the browser; a theme choice saved by an earlier version of the page is
removed.

The **Docs** section and the terminal's `links` command also list the optional
[companion projects](integrations.md). Their project pages open only when selected.

## Docs search

`site/docs/index.html` searches the C client's API, the headings of the guides in `docs/` and the features list.
Browse one result per guide or choose a [guide topic](README.md). Typing searches the section headings.
The main page links it from its link box (**docs search**) and its Docs section, the other pages from their link boxes, and the
terminal view's `docs` command lists it first. Each result's name links to its file on GitHub (`blob/main`, as the site's other
repository links do). How the search ranks and what the keys do: [the local documentation index](docs-index.md#search).

The address keeps the search (`docs/index.html?q=room&kind=guide`), so a search can be shared. The page has the site's content
policy: its script is the file `site/docs/search.js` beside it, and the one thing it requests is `site/docs/catalog.json` from
the same folder, so the catalog is published once and the page itself stays small. Without script the page lists the guides.

It is the index of [the local documentation index](docs-index.md#on-the-website), built by `tools/site.py` with the header
scan (no Doxygen), from files Git tracks only and with no proposals, and stamped with `VERSION`, so the output depends only
on the repository's files. Changing a header in `client/`, a heading in `docs/` or the features list changes
`site/docs/`; like the rest of the site it is regenerated after the merge ([How site/ is updated](#how-site-is-updated)).

## How site/ is updated

Pull requests do not commit the generated files in `site/`. After each push to `nightly`, the
[site regenerate workflow](../.github/workflows/site-regenerate.yml) runs `python3 tools/site.py` on the new head. When
`site/` differs from what is committed, it commits only `site/` on top of that head to the branch `site/regenerate`
(recreated from `nightly` every time) and opens one pull request, **site: regenerate**, into `nightly`, or updates the one
that is open. A maintainer merges it like any other pull request; the workflow never pushes to `nightly`. When `site/` is
already current, it closes an open site: regenerate pull request with a comment and stops. The workflow starts the
required checks on the branch itself, because pushes made with the workflow's token start no other workflows.

The [Pages workflow](../.github/workflows/pages.yml) publishes `site/` from `main`, so merge an open site: regenerate pull
request before `nightly` moves to `main`. The [version bump](releasing.md#cut-a-pre-release) goes into `nightly` too, so
its site: regenerate pull request carries the new version. The workflow watches `nightly` only: a maintainer's pull
request straight into `main` still runs `python3 tools/site.py` and commits `site/`.

To preview the site, run `python3 tools/site.py` and serve `site/` (below). Then restore the generated files so they stay
out of your commit; your edits to the hand-written files are kept:

```sh
git checkout -- site/index.html site/data.json site/action.html site/discuss.html site/favicon.svg site/discord-badge.svg site/docs
```

## Contributor checks

`tools/site.py` generates `site/index.html`, `site/action.html`, `site/discuss.html`, `site/data.json`, the footer's Discord badge, `site/discord-badge.svg`
(drawn from the dark palette; the invite address is `DISCORD_URL` in the script), and the [docs search](#docs-search) in `site/docs/`. Edit their repository sources;
CI regenerates them after the merge ([How site/ is updated](#how-site-is-updated)).
`site/style.css`, `site/terminal.js`, `site/action.js`, `site/discuss.js`, and `site/nav.js` are maintained directly. The generator also writes `site/favicon.svg`. Each page loads its own script, with no dependencies;
`action.html`, `discuss.html` and `docs/index.html` also load the shared `nav.js`. Data comes only from the same origin. The one outside
script is the giscus embed on the discussion page, which `discuss.js` loads only after the visitor presses
**Load the discussion**.

CI runs `python3 tools/site.py` on every pull request as a build check: it must succeed, and the unit and script tests
then read the pages it built. It does not compare them with the committed `site/`. `python3 tools/site.py --check` still
does that comparison, for a local look at whether `site/` is current.

```sh
python3 tools/features.py --check
python3 tools/site.py
python3 -m unittest
node --test tools/terminal.test.js tools/status.test.js tools/status_role.test.js tools/action.test.js tools/discuss.test.js tools/nav.test.js tools/docs_index.test.js
```

The optional browser check requires Node 22 or newer and a locally installed Chromium-compatible browser. It adds no
package dependency and is separate from the ordinary unit tests. Use three terminals and a fresh disposable browser
profile; keep both listeners on loopback:

```sh
# Terminal 1: serve the local candidate.
python3 -m http.server 8000 --bind 127.0.0.1 --directory site

# Terminal 2: use a fresh profile, not a personal browsing session.
chromium --headless --no-first-run --disable-background-networking --disable-component-update --disable-sync \
  --remote-debugging-address=127.0.0.1 --remote-debugging-port=9222 \
  --user-data-dir=/tmp/open-net-site-check about:blank

# Terminal 3: check interactions and save local screenshots/results.
node tools/site_browser_check.mjs 9222 http://127.0.0.1:8000/ work/site-browser-check
```

The check creates and closes its own browser tab. Stop the browser and HTTP server afterward. It exercises command entry, autocomplete/history, resizing, text selection, narrow layouts, reduced motion,
forced-colors mode, data-load failure, and the no-JavaScript document. It checks for uncaught exceptions and external
page requests. Emulation and programmatic key input do not replace testing on a physical phone, real keyboard, or screen
reader. Browser checks are contributor tooling, not part of the deployed site.
