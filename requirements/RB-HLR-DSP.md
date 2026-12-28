# Software High-Level Requirements — Connected displays (`DSP`)

Function: know which browser displays are connected, and send a key or a page to one of them.

Design and owner decisions: [`../docs/tech-debt/connected-displays.md`](../docs/tech-debt/connected-displays.md).
Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Built 2026-12-28. Not tried on a unit.

### RB-HLR-DSP-010 — Every connected display is listed

**The system shall list at `GET /display`, by identifier, the name, size, sound state, page and open
panels of each display from its last heartbeat, with the address it came from and its age.**

- **Parent:** none
- **Source:** `main/displays.go` `displayHeard()`, `connectedDisplays()`
- **Verification:** test
- **Derived:** yes

Derived. The identifier, not the name, is the key: two displays with the same name, or with none, are
two entries.

### RB-HLR-DSP-020 — A silent display leaves the list

**The system shall not list a display whose last heartbeat is more than 60 s old.**

- **Parent:** none
- **Source:** `main/displays.go` `displaysForget()`
- **Verification:** test
- **Derived:** yes

Derived. The age is on the monotonic clock: the wall clock jumps at the first GPS fix.

### RB-HLR-DSP-030 — A bad heartbeat has no effect on the keys

**The system shall ignore a message from a display that is not a valid heartbeat or is longer than
4096 bytes, keep its socket open, and list at most 32 displays, dropping the oldest.**

- **Parent:** none
- **Source:** `main/displays.go` `readDisplaySocket()`, `displayHeard()`
- **Verification:** test
- **Derived:** yes

Derived. The socket is the one that carries the keys and the voice commands, and any client on the
Wi-Fi can write to it.

### RB-HLR-DSP-040 — A command for one display acts on that display only

**A display shall ignore a key, page or voice event whose `targetId` is not its own identifier.**

- **Parent:** none
- **Source:** `main/keypad.go` `KeyEvent`; `web/RB-01/services/servicedisplay.js` `displayIsTarget()`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-050 — A display sends a heartbeat

**Each display shall send a heartbeat every 10 s ± 1.5 s while its socket is open, and within 2 s of a
change of its name, size, sound state, page or open panels.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicedisplay.js` `DisplayService()`
- **Verification:** test
- **Derived:** yes

A browser slows the timers of a hidden tab: such a display can leave the list.

### RB-HLR-DSP-060 — The pilot names the display in Settings

**The settings page shall store the display name typed by the pilot, up to 32 characters and without
outer spaces, in that display only, and remove it when the field is empty.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `displaySection`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-070 — A named display ignores commands for another name

**A display that has a name shall ignore a key or page command whose `target` is a different name, letter
case and outer spaces apart; a display without a name shall obey every `target`.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicedisplay.js` `displayIsTarget()`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-080 — The remote control cannot press itself

**A display showing the displays addon shall ignore the knob keys sent by a displays addon.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicekeypad.js`
- **Verification:** test
- **Derived:** yes

Derived. Otherwise PUSH sent to a display on that page presses its own PUSH, without end.
