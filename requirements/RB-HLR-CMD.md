# Software High-Level Requirements — RB devices and commands (`CMD`)

Function: know which RB device (RB-02 family, RB-11) is on each serial port and, in later
phases, send it commands (`$RBCMD`).

Requirement of all repositories: RBP-008 in
[rb-platform](https://github.com/xiaprojects/rb-platform/blob/main/requirements/RBP-008-remote-commands.md).
Plan, with the numbers kept for the parts not built (010 to 080 and 120):
[`../docs/tech-debt/rbcmd-plan.md`](../docs/tech-debt/rbcmd-plan.md) §11. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Built 2026-12-27: the hello is read and shown. Built 2026-12-30: RB-01's own hello, the "messages only" input and the
start texts of an older RB-11. Not tried with a real device.

### RB-HLR-CMD-090 — The identity of a device comes from its hello

**The system shall take the product, software version, serial number, protocol version and
command groups of the device on a serial input from the last valid `$RBDSP` received on it,
shall take an unreadable field as unknown, shall ignore a `$RBDSP` of product line 1, and
shall report the identity as not available, with no value, when none has arrived for 30 s. For an RB-11 that sent no
hello it shall take image, version and serial number from the start texts, marked as such, until the port closes.
It shall not use a `$RBDSP` or a start text to decide that a source of attitude, air or engine data is working.**

- **Parent:** none
- **Source:** `main/rbdsp.go` `parseRBDSP()`, `applyBootText()`, `deviceHello()`, `serialDevices()`;
  `main/remotesensor.go` `handleSerialLine()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-16, -18, -20, -22). The device repeats its hello every 10 s, so 30 s is three
missed. Product line 1 is RB-01's own, printed back by an RB-09. A node with a failed sensor still says hello.
The start texts come once, so they have no age limit; on a port that stays open while the device is changed they can be wrong, and
AUTO firmware matching does not use them (RB-HLR-FWU-600).

### RB-HLR-CMD-100 — RB-01 says hello on its serial outputs only

**The system shall send its own `$RBDSP`, with product line 1, its software version, its uptime and no command
group, every 10 s to each serial output that carries NMEA, and to no network or Bluetooth client.**

- **Parent:** none
- **Source:** `main/rbdsp.go` `ownHello()`, `sendOwnHello()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-14). It has priority 4, after position, traffic and attitude, so it never delays them on a slow port.

### RB-HLR-CMD-110 — An input read for messages only gives no data

**A serial output with the input setting "messages only" shall read `$RBDSP` and `$RBDIA` and nothing else, and shall
not be a source of attitude, air, engine or position data.**

- **Parent:** none
- **Source:** `main/network.go` `serialInputHandler()`; `main/remotesensor.go` `handleSerialMessages()`;
  `main/attitudesource.go` `refreshAttitudeSerialOutputs()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-19). An RB-09 prints back every line it receives. Read as sensor data, RB-01 would take its own attitude for that of
another device, which then always agrees with it.

### RB-HLR-CMD-130 — The settings show the device on each port

**The settings page shall show, for each configured serial port, the product, software version
and serial number of its device, or "not available" and none of them.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `readDevices()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-16, -18). The page reads `GET /devices` every 5 s while its AHRS section is open.
