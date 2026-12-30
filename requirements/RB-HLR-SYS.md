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

### RB-HLR-SYS-020 — A save that is cut short leaves the previous settings

**The system shall write `stratux.conf`, the settings files of the display and the flight log of the Hobbs meter to a second file in full,
and only then put it in the place of the first; when it cannot, it shall leave the first as it was and report an error.**

- **Parent:** none
- **Source:** `main/cloud.go` `writeFileAtomic()`; `main/gen_gdl90.go` `saveSettings()`; `main/managementinterface.go`
  `handleSettingsFileRest()`; `main/hobbsmeter.go` `save()`; issue #241
- **Verification:** test
- **Derived:** yes

Derived: before, the file in use was emptied first and then written, so a power cut in between left an empty file. The boot partition is FAT:
this makes the loss much less likely, and does not exclude it.
