---
name: rb-finish-change
description: Checklist for finishing a change in roastbeef before reporting it done or committing it. Covers the make check gate as CI sees it, clean-tree verification, Covers tags and the requirements trace, line endings, local suites and their baselines, docs to update, the owner's mid-session commits, and how to report what is still uncommitted. Use at the end of any code task in this repo, before any commit or push the owner asks for, and when CI is red but the local tree is green.
---

# Finishing a change in roastbeef

The process is `docs/certification/development-process.md`. Agents don't commit, push, tag or
open issues unless the owner asks. When asked: issue first, one commit per step naming `#N`, and
`make check` green at **every** commit.

## 1. Gate

```sh
GOWORK=off make check        # gofmt (common uatparse godump978 sensors), vet, test, provenance, trace
```

- It **stops at the first failing step**. Read it to the end, and re-run after fixing gofmt.
- `go vet` is clean on every package. Use `log.Print(s)`, never `log.Printf(s)` with a variable.
- `main/` is not gofmt-gated, and many files there are unformatted. Don't reformat them on the side.
- A local green says nothing about **untracked files**: `scripts/trace.py` reads every test on
  disk, and the mapping tests read the working-tree `web/`. To be sure, run the gate in a clean
  worktree (command block in the process doc, "Each commit passes on its own").
- If you used the simulator tags: `make check-sim` too.

- **Ignored files:** never commit a file that `.gitignore` matches, tracked or not (`web/plates/`,
  `web/settings/elevations.json`), and never use `git add -f`. "Commit what is left" does not
  include them: name them in the report. Before a push this must print nothing:
  `git diff --name-only origin/master... | git check-ignore --no-index --stdin`

## 2. Traceability

- A test declares what it verifies with `// Covers: RB-HLR-XXX-nnn` above it.
- When you rename or delete a tagged test, move its tag.
- Never add to `requirements/untraced.txt` to get past the gate.
- New requirement files are untracked until committed, so a commit of the tests alone turns HEAD red.

## 3. Line endings

- `.go` is LF (`.gitattributes`), but some blobs are committed CRLF (for example
  `main/autopilot.go`). Write LF and review with `git diff --ignore-cr-at-eol`.
- RB-01 plate JS is mostly CRLF (map.js/map.html are LF). Keep what the file has.
- `web/settings/synthview.json` is CRLF.
- Python edits use `newline=""` or binary mode.
- Check: `git diff --ignore-cr-at-eol --stat` shows only the intended lines.

## 4. Local suites for the area touched

| Touched | Run |
|---|---|
| `web/RB-01/` | the affected `test/display/test_*.py`, one at a time (skill `rb01-display-tests`) |
| daemon sockets, traffic, GPS, FLARM | `test/integration/test_daemon.py` (skill `daemon-local-run`) |
| radio / VOR | `test_vor_radio.py`, `test_radio_dual.py` |
| `perfengine.js` | `node tools/performance/test_perfengine.js` |

No new failures. Compare against the known-red baselines in memory and report both counts.

## 5. Docs that track the code

- AGENTS.md: the testing notes (new test files and suites) and the feature → file map.
- `docs/http-api.md` for a new endpoint, the settings reference for a new `globalSettings` field,
  and `docs/hardware/` for drivers.
- User-facing text goes to the wiki, not `docs/`.
- Keep the SD image small.

## 6. Report

- Run `git log --since=<session start>` and `git status`: **the owner commits mid-session** and
  sweeps half-done edits into their own commits. Say which of your edits are already in HEAD, which
  are still uncommitted, and whether HEAD passes the gate without the rest.
- State what was verified and how (gate, suite counts, bench, flight), and what was not.
- Update the matching project memory (status, uncommitted or committed, open questions) with
  absolute dates.
