# Software High-Level Requirements — The equipment as a whole (`SYS`)

Function: what the equipment says about itself. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

### RB-HLR-SYS-010 — The software shows its version and build

**The system shall give the version and the build identifier that were linked into the running daemon in `/getStatus`, as `Version` and
`Build`, and shall show both on the OTA page.**

- **Parent:** RB-SYS-SYS-040
- **Source:** `main/gen_gdl90.go` `main()`; `Makefile` `LFLAGS`; `web/RB-01/plates/js/ota.js`, `plates/ota.html`
- **Verification:** test
- **Derived:** no

`make` links the git tag and the commit, with `-dirty` when a tracked file was changed. A daemon built without `make` says
`v0.0` and has no build: it is not a release. The versions of the pages and of the addons are not covered here.
