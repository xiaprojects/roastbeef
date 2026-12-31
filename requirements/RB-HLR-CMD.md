# Software High-Level Requirements — RB devices and commands (`CMD`)

Function: know which RB device (RB-02 family, RB-11) is on each serial port and, in later
phases, send it commands (`$RBCMD`).

Requirement of all repositories: RBP-008 in
[rb-platform](https://github.com/xiaprojects/rb-platform/blob/main/requirements/RBP-008-remote-commands.md).
Plan:
[`../docs/tech-debt/rbcmd-plan.md`](../docs/tech-debt/rbcmd-plan.md) §11. Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Built 2026-12-27: the hello is read and shown. Built 2026-12-30: RB-01's own hello, the "messages only" input and the
start texts of an older RB-11; the commands over HTTP (010 to 080 and 120). Built 2026-12-31: the page (140, 150), tried in a browser only. Tried on 2026-12-30 with one real
RB-11 (ESP32-C3, simulated flight) on a computer, not on a unit: an answer, a refusal, no answer, and the flight log row.

### RB-HLR-CMD-010 — A command goes to one serial port

**The system shall write a command to one serial port of the settings (a serial output, a remote sensor, a knob or RB-12) and to no other port
or client. It shall drop a command that has waited more than 2 s, and a port that takes nothing shall hold up no other.**

- **Parent:** none
- **Source:** `main/rbcmd_targets.go` `rbcmdTargets()`; `main/portwriter.go`; `main/remotesensor.go` `remoteWriter()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-40). The GPS receiver, the radios, the FLARM input and every network and Bluetooth client are no target. On a serial
output the command is the first of the queue.

### RB-HLR-CMD-020 — A command that comes in is never passed on

**The system shall send to no output an `$RBCMD` received on any input.**

- **Parent:** none
- **Source:** `main/network.go` `sendNetFLARMTo()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-42). RB-01 passes on only the sentences meant for it.

### RB-HLR-CMD-030 — Only a well-formed command line is made

**A command shall be made only of printable ASCII characters without `$ * ! \ ^ ~`, with a name of 1 to 12 capitals and digits,
as one sentence `$RBCMD` of at most 82 characters with a correct checksum and CR LF; a value of a listed command outside its
limits shall be refused with the reason, unless it is sent unchecked; `ARC`, `EMSBAR` and `EMSNUM` shall never be sent unchecked.**

- **Parent:** none
- **Source:** `main/rbcmd.go` `rbcmdBody()`, `rbcmdDecide()`; `main/rbcmd_catalogue.go` `refuse()`, `rbcmdChecks`
- **Verification:** test
- **Derived:** yes

Derived. A bad speed dial can stop an RB-02 at each start; engine colours in a wrong order hide a hot engine.

### RB-HLR-CMD-040 — The pilot confirms

**A command that the table marks "Confirm", one the device did not say it obeys, and one sent unchecked shall be refused until the pilot has
confirmed it, with a question that holds the exact line and what can go wrong.**

- **Parent:** none
- **Source:** `main/rbcmd_gate.go` `rbcmdGate()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-44). Until 2026-12-31 it also said that speed and flight state refuse nothing (RBP-008-46): RB-HLR-CMD-170 to -200 take its place.

### RB-HLR-CMD-050 — A network client sends nothing unless allowed

**A command that does not come from the screen of RB-01 shall be refused unless network clients are allowed, and `RESET` and
`OFF` always.**

- **Parent:** none
- **Source:** `main/rbcmd_gate.go` `rbcmdGate()`; `main/rbcmd_rest.go` `requestIsLocal()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-48). It prevents accidents. It is no defence against an attacker on the Wi-Fi of the aircraft.

### RB-HLR-CMD-060 — Each command is in the flight log

**The system shall write each command it sent in the flight log, with the port and whether it came from the screen or the network, and
no more than the last 4 characters of a serial number typed in it.**

- **Parent:** none
- **Source:** `main/rbcmd_journal.go` `rbcmdEnd()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-54). A row of the `alerts` table with `Event` = `rbcmd`; it raises no alert.

### RB-HLR-CMD-070 — An unknown command is always confirmed

**A line that is not in the catalogue, or is sent unchecked, shall be of class CUSTOM and shall need the confirmation of the pilot.**

- **Parent:** none
- **Source:** `main/rbcmd.go` `rbcmdDecide()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-44).

### RB-HLR-CMD-080 — The result of a command is shown

**The system shall report a command as confirmed only if the device sent it back on the same port in 2 s, and otherwise as "no answer" or, for a
port it does not read, "not readable". It shall never send a command again by itself.**

- **Parent:** none
- **Source:** `main/rbcmd_journal.go` `rbcmdObserve()`, `rbcmdSince()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-52). Confirmed means understood, not done: what the device says in the 5 s after is kept with the command.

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

**A serial output with the input setting "messages only" shall read `$RBDSP`, `$RBDIA` and `$RBCMD` for a display (RB-HLR-DSP-120, -150) and nothing else, and shall
not be a source of attitude, air, engine or position data.**

- **Parent:** none
- **Source:** `main/network.go` `serialInputHandler()`; `main/remotesensor.go` `handleSerialMessages()`;
  `main/attitudesource.go` `refreshAttitudeSerialOutputs()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-19). An RB-09 prints back every line it receives. Read as sensor data, RB-01 would take its own attitude for that of
another device, which then always agrees with it.

### RB-HLR-CMD-120 — Only what the device obeys is offered

**A listed command shall be offered only if the product, the command groups and the protocol version in the hello of the device
include it; without a hello, those of the model the user set, at version 1; without either, none.**

- **Parent:** none
- **Source:** `main/rbcmd_catalogue.go` `rbcmdOffer()`; `main/rbcmd_catalogue.json`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-50). A test compares the catalogue with the table of rb-platform, copied in `main/testdata/`.

### RB-HLR-CMD-130 — The settings show the device on each port

**The settings page shall show, for each configured serial port, the product, software version
and serial number of its device, or "not available" and none of them, and shall offer the three input settings of a serial output:
none, sensor data and messages, messages only.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `readDevices()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-16, -18, -19). The page reads `GET /devices` every 5 s while its AHRS section is open. A device known only from
its start texts is marked: they can be of a device that is no longer there.

### RB-HLR-CMD-140 — The page shows what will be sent before it is sent

**The commands page shall show for the chosen port only the commands offered for its device, shall not send a value outside the limits
of the catalogue, and, when the daemon asks for the confirmation, shall show the port, the exact line and what can go wrong, with "Cancel"
as the default. One confirmation shall send once. If the device or its port changes or goes while the question is open, the page shall close it and send nothing.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/devicecommands.js` `DevicecommandsCtrl()`, `commandsWrong()`, `commandsIdentity()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-44, -50). The page reads the port again at the confirmation. A press in the first 0.5 s of the question is not taken: it is the
second half of a double press. The limits between two values stay with the daemon (RB-HLR-CMD-030).

### RB-HLR-CMD-150 — The page does not say more than RB-01 knows

**The commands page shall show a confirmed command as understood by the device and not as done, a command with no answer as one that may or may not
have acted, a command to a port that RB-01 does not read as sent without a possible answer, and each refusal with its reason.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/devicecommands.js` `COMMANDS_WORDS`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-54). The device confirms that it read the line. Whether a calibration worked is in its later messages, which are alerts.

### RB-HLR-CMD-160 — A missing engine value is an empty field

**The system shall leave empty the field of `$RBEMS` and `$RBCYL` whose value no sender has sent in the last 5 s, and shall not send a sentence
with every field empty.**

- **Parent:** none
- **Source:** `main/ems.go` `makeEMSString()`, `markReceived()`, `ListenerFunc()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-008-37). A display with colours would show a 0 red, and an old value green. A value received again without a change is new.
A sender must repeat a steady value at least every 5 s. The rules, `/ems` and the pages of RB-01 do not use this age.

### RB-HLR-CMD-170 — No correction, procedure, link change or reset while the aircraft moves

**While the aircraft moves, the system shall refuse each command that is not in RB-HLR-CMD-180, and each line that is not in the catalogue or is sent unchecked, with the reason, also when the pilot has confirmed it.**

- **Parent:** none
- **Source:** `main/rbcmd_gate.go` `rbcmdGate()`; RBP-009-10; FHA-CMD-1
- **Verification:** test
- **Derived:** yes

Derived. The reason says what shows that the aircraft moves.

### RB-HLR-CMD-180 — What can be sent while the aircraft moves

**While the aircraft moves, the system shall treat as on the ground the display commands, the altimeter setting, the reading commands, `ATTRATE`, `MAGCAL` with `START`, `ACCEPT` or `CANCEL`, and `MAGALIGN`.**

- **Parent:** none
- **Source:** `main/rbcmd_gate.go` `rbcmdInFlight()`; RBP-009-20
- **Verification:** test
- **Derived:** yes

Derived. The classes A, B and G of the catalogue, and five commands by name. The compass calibration needs turns in flight. `MAGCAL,ACCEPT` stores a new calibration in flight: the pilot confirms it.

### RB-HLR-CMD-190 — When the aircraft moves

**For its commands the system shall take the aircraft as moving with a ground speed over 5 kt, an airspeed over 30 kt, or a GPS fix lost at a ground speed over 5 kt, and as not moving with no fix since the start and no airspeed.**

- **Parent:** none
- **Source:** `main/ahrstrim.go` `notOnGround()`; RBP-009-30, -40
- **Verification:** test
- **Derived:** yes

Derived. The rule of the calibrations of RB-01 itself (RB-HLR-ATT-570). A hangar without GPS refuses nothing. So does a unit that starts again in flight, until its first fix or airspeed.

### RB-HLR-CMD-200 — The speed is checked again before the write

**The system shall check that the aircraft does not move at each request, and again immediately before it gives the line to the port.**

- **Parent:** none
- **Source:** `main/rbcmd_rest.go` `handleRbcmdPost()`; RBP-009-50; RB-HLR-CMD-010
- **Verification:** test
- **Derived:** yes

Derived. A serial output has a queue: a line can wait there for up to 2 s after the check (RB-HLR-CMD-010).
