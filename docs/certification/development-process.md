# Development process

Every change to this repository goes through the same steps, in order:

**Requirement → Architecture → Implementation → Automation test → Hardware check → Deploy**

GitHub records each step. The requirement is an issue, and each later step is a commit that
names the issue. That gives the trace a certification audit asks for, from change request to
requirement to code to test to release. It is the working procedure behind the
configuration management plan ([`scmp.md`](scmp.md) §2 and §3, DO-178C Table A-8).

The same process is used in `rb-sdr-radio` (`docs/development-process.md`). This version adds
what is specific here: the `requirements/` tree and its trace gate, the local-only display
and integration suites, and the release and OTA path.

## 1. Requirement: open an issue first

Open the issue before the first commit, even when the code already exists in the working tree.

```bash
gh issue create --label enhancement --title "<what the RB-01 must do>" --body-file issue.md
```

Labels:

| Label | Use |
|---|---|
| `enhancement` | New behaviour |
| `bug` | A fault found during development |
| `problem-report` | A fault found in a released version, filed with `.github/ISSUE_TEMPLATE/problem-report.yml`. It carries version found, affected function, severity 1–3 and the safety-related flag. |
| `documentation` | Docs only |

Severity 1 and safety-related problem reports are triaged before any other work
([`scmp.md`](scmp.md) §3).

The issue body has five sections:

```markdown
## Requirement
What must happen and who needs it (the pilot, the installer, an EFB, another RB device).
No solution here.

## Acceptance criteria
- Testable statements: thresholds, timings, units, what must NOT happen.
- Always state: what the pilot sees when the input is missing or invalid (a flag, a dash,
  never a stale or made-up value), and that a failure of this feature never stops the
  daemon or another output.
- Whether the HTTP/WebSocket API, a setting, NMEA/GDL90 output or a file format changes.

## Certification impact
- Function: ATT / ALT / SPD / HDG / TRF / ALR / EMS / SIT / SYS, or "Level E: none".
- Requirements touched: RB-SYS-… / RB-HLR-… ids, new or changed, or "none".
- FHA: does this change a hazard or a mitigation in docs/certification/fha.md? (yes/no)

## Architecture
Which modules own what (daemon in main/, drivers in sensors/, display in web/RB-01/),
which documents change, and what stays out of scope (docs/tech-debt/<topic>.md).

## Process
- [x] Requirement (this issue)
- [ ] Architecture
- [ ] Implementation
- [ ] Automation test
- [ ] Hardware check: <the concrete test: bench RB-01, or a named flight on the test aircraft>
- [ ] Deploy
```

Put the issue number (`#N`) in every commit that follows.

## 2–4. One commit per step

| Step | Files | Message |
|---|---|---|
| Architecture | `requirements/RB-SYS.md`, `requirements/RB-HLR-<FUNC>.md` (written to [`standards/requirements.md`](standards/requirements.md)), `docs/` (design note, `http-api.md`, `settings-reference.md`, `docs/tech-debt/<topic>.md`), `AGENTS.md` if the architecture changes | `<Feature>: requirements and design #N` |
| Implementation | `main/`, `sensors/`, `common/`, `web/RB-01/`, `web/settings/`, `debian/`, `Makefile` | `<Feature>: implementation #N` |
| Automation test | `main/*_test.go` and the other Go tests, with `// Covers: RB-HLR-…` tags, `test/display/`, `test/integration/`, `tools/` | `<Feature>: tests #N` |

Rules:

- **Commit only the files of this change.** The tree usually holds other work in progress.
  Stage by path (`git add <file>…`), never `git add -A`. Anything unrelated gets its own issue.
- **Files that `.gitignore` matches are never committed, and `git add -f` is never used.** Examples:
  `web/plates/`, `web/settings/elevations.json`. This also holds for the ones git already tracks,
  which `git add -u` and `git commit -a` stage without a warning. Leave them on disk and name them
  on the issue: the owner decides. Read `git show --stat` after each commit, and before a push
  check that this prints nothing:
  `git diff --name-only origin/master... | git check-ignore --no-index --stdin`
- **Line endings.** Go and shell files are LF. `web/` is CRLF (except `map.js` and
  `map.html`), and `requirements/` follows the file you are editing. Check with
  `git diff --stat` that a commit does not rewrite whole files.
- **A step with nothing to change is skipped,** and the issue says so. For example, a bug fix
  that changes no requirement has no architecture commit. A Level E feature has no
  `requirements/` change, but it still has the issue, a design note when it is not trivial,
  and tests.
- **A requirement is not changed to match a bug.** If the code does not do what the
  requirement says, that is a problem report, not a new wording
  ([`standards/requirements.md`](standards/requirements.md) §9).

### Each commit passes on its own

`make check` (gofmt, go vet, go test, provenance hashes, requirements trace) must be green at
every commit, not only at the last one. After the implementation commit, and before the
tests are committed, run the gate on that commit in a clean worktree. A clean worktree
matters because untracked files in your own tree can hide a failure that CI will see.

```bash
WT=$(mktemp -d)/wt
git worktree add "$WT" HEAD
(cd "$WT" && git submodule update --init --recursive \
          && ./scripts/fetch_rbvoice_rules.sh \
          && make libdump978.so \
          && GOWORK=off make check)
git worktree remove --force "$WT"
```

If the implementation fails without its tests (for example because `scripts/trace.py --check`
finds a new requirement with no `Covers:` tag), merge the implementation and test commits
into one, and say so on the issue. Do not add the requirement to `requirements/untraced.txt`
to get past the gate. That file is an agreed budget, and a new line there needs its own
reason on the issue.

`make check` stops at the first failing step. Read it to the end, not just the first green
lines.

### Several people or agents at once

Work in your own worktree, on a branch started from `origin/master`, not from the local `master`:
it can hold someone's unpushed commits, and the shared tree someone's unfinished files.

```bash
git fetch && git worktree add -b feature/<N>-<slug> ../rb-wt-<slug> origin/master
```

Prepare it as in the block above (submodules, rbvoice rules, `libdump978.so`), then run the gate
there.

### Before pushing

1. `GOWORK=off make check`. This is the same gate CI runs.
2. The local-only suites for the area you touched. They never run on GitHub
   ([AGENTS.md](../../AGENTS.md)):

   | Touched | Run |
   |---|---|
   | `web/RB-01/` plates, services, addons | `cd test/display && ./run.py` (or the affected `test_*.py`), one Chromium suite at a time |
   | daemon sockets, traffic, GPS, FLARM output | `cd test/integration && python3 test_daemon.py` |
   | radio or VOR | `python3 test_vor_radio.py`, `python3 test_radio_dual.py` |
   | `web/RB-01/js/perfengine.js` | `node tools/performance/test_perfengine.js` |

   Some suites have known failures. The rule is **no new failures**: record the pass count
   before and after on the issue.
3. `git log origin/master..` lists only the commits of this issue.

## After pushing

```bash
git push origin master
gh run watch <run id> --exit-status      # CI: make check + make ddpkg on arm64
```

Then update the issue:

1. Edit the body to tick Architecture, Implementation and Automation test.
2. Comment with the commit hashes, the link to the green CI run, the local suite numbers,
   and the trace numbers (`scripts/trace.py --matrix`) when requirements changed.
3. **Leave the issue open** until the hardware check and deploy are done.

## 5. Hardware check

Run the test from the checklist on real hardware, and record on the issue the unit, the
`Version`/`Build` it ran (`/getStatus`, without `-dirty`), the place, and what was seen:

- **Bench:** the bench RB-01, with the working copy deployed.
- **Flight:** The test aircraft. Name the flight log (`.sqlite`) and, where it matters, the time window
  inside it.

A behaviour that only a flight can show (attitude in turns, heading, airspeed scale, alerts in
flight) is not ticked from a bench test. Leave it open and say what remains.

## 6. Deploy

Only when the release has been decided, usually after the hardware check:

1. Bump the OTA counter `ota/avionics.version` in one commit: `Release <version> #N`.
2. Tag the release and push the tag. The daemon version comes from the latest tag
   (`scripts/getversion.sh`).
3. Create the GitHub release. Its notes list every issue in it, and every problem report
   fixed or still open with severity 1 or safety-related ([`scmp.md`](scmp.md) §3, status
   accounting).
4. Fill in **Version fixed** and **Root cause** on each problem report that is fixed.
5. Build the OTA package on the Pi with `ota/create_ota_package.sh` and attach it to the
   release with its SHA-256.
6. Tick Deploy and close the issue.

## Pull requests

Today the default is a direct commit to `master`. When GitHub branch protection is turned on
([`scmp.md`](scmp.md) open action 4), every change goes through a pull request:

- branch `feature/<N>-<slug>` (or `fix/<N>-<slug>`),
- the same commits, one per step,
- a description that says `Refs #N` and repeats the Certification impact section. `Closes #N` would
  close the issue at the merge, before the hardware check and deploy,
- merged only with the `check` and `build` jobs green, and, once the SQAP names one, after
  review by the independent reviewer.

Use a pull request now whenever a change should be reviewed before it lands.

## Agents

Coding agents follow this process too. They also follow the house rules in
[`agent-tasks.md`](agent-tasks.md) §1, and they do not commit, push, tag or create issues
unless the person running them asks. When an agent is asked to commit, it checks
`git log` and `git status` first, because the owner may have committed in the meantime.

## What each step leaves for the certification record

| Step | Evidence | DO-178C |
|---|---|---|
| Issue | change request, problem report, status | A-8 obj. 3 |
| Requirements commit | `requirements/` change, reviewed in git history | A-2, A-3 |
| Implementation commit | source change traced by `#N` | A-5, A-8 obj. 2 |
| Test commit | `Covers:` tags, `trace.py` matrix, green CI run | A-6, A-7 |
| Hardware check | issue comment with unit, build and observation | A-6 (on target) |
| Release | tag, `.deb`, image, OTA package, release notes | A-8 obj. 4, 5 |
