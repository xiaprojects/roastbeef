# Software High-Level Requirements — RB devices and commands (`CMD`)

Function: know which RB device (RB-02 family, RB-11) is on each serial port and, in later
phases, send it commands (`$RBCMD`).

Requirement of all repositories: RBP-008 in
[rb-platform](https://github.com/xiaprojects/rb-platform/blob/main/requirements/RBP-008-remote-commands.md).
Plan, with the numbers kept for the parts not built (010 to 080 and 100 to 120):
[`../docs/tech-debt/rbcmd-plan.md`](../docs/tech-debt/rbcmd-plan.md) §11. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Built 2026-12-27: the hello is read and shown. Not tried with a real device.

### RB-HLR-CMD-090 — The identity of a device comes from its hello

**The system shall take the product, software version, serial number, protocol version and
command groups of the device on a serial input from the last valid `$RBDSP` received on it,
shall take an unreadable field as unknown, shall ignore a `$RBDSP` of product line 1, and
shall report the identity as not available, with no value, when none has arrived for 30 s. It shall not use a `$RBDSP` to decide that a source of attitude,
air or engine data is working.**

- **Parent:** none
- **Source:** `main/rbdsp.go` `parseRBDSP()`, `deviceHello()`, `serialDevices()`;
  `main/remotesensor.go` `handleSerialLine()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-16, -18, -20, -22). The device repeats its hello every 10 s, so 30 s is three
missed. Product line 1 is RB-01's own, printed back by an RB-09. A node with a failed sensor still says hello.

### RB-HLR-CMD-130 — The settings show the device on each port

**The settings page shall show, for each configured serial port, the product, software version
and serial number of its device, or "not available" and none of them.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `readDevices()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-16, -18). The page reads `GET /devices` every 5 s while its AHRS section is open.
