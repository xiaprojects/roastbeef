# `$RBCMD`: commands to RB devices, and who may send them

**Status:** open, written 2026-12-23. RB-01 neither sends nor obeys `$RBCMD`; its `RB-SERIAL`
input skips the sentence (`handleAttitudeSerialLine()`, `main/attitudesource.go`, test
`TestRBCMDIsSkipped`). This document describes how the protocol works today in the devices
that read it, what RB-01 would need to send it, and the decisions the owner has to make first:
**who may send a command, and when** (section 7). Nothing here is to be built before them.

**2026-12-23, owner:** the user may send custom commands (a free-text field as well as the
forms), any device mapped in the configuration can be a target, and the design must be easy to
extend. The implementation plan, built on the section 7 proposals as defaults, is
[rbcmd-plan.md](rbcmd-plan.md). This changes 5.5 (free text is now wanted) and section 4 (every
configured port, a port RB-01 does not read marked blind).

Sources, read 2026-12-23:

- rb-esp `docs/tech-debt/rbcmd-display-settings.md`: the proposal (2026-12-18) and the command
  catalogue for RB-02 and the other displays. Not implemented in rb-esp `2bb67c4`.
- rb-remote-sensor `docs/protocol.md` ("Input to the node") and `components/rs_core/src/rs_cmd.c`:
  the first implementation, in the RB-11 sensor and EMS nodes. "Whichever firmware implements it
  first fixes the details for both": RB-11 did.
- The answers come back as `$RBDIA` ([slave-nmea-display-format.md §5](../integration/slave-nmea-display-format.md#5-rbdia-and-rbcmd--node-messages-and-commands)).

## 1. The sentence

```
$RBCMD,<command>[,<value>...]*hh<CR><LF>
```

| Rule | Why |
|---|---|
| Checksum mandatory (XOR between `$` and `*`) | A corrupted byte must not change a setting |
| 82 characters at most with CR LF | The NMEA limit; RB-11 `RS_CMD_LINE_MAX` 80 |
| Upper case, exact match, `.` as the decimal point | No case folding in the parsers |
| The exact number of values; out of range is **dropped**, never clamped | A clamped typo looks like success |
| Absolute values only, no toggles and no `+1` | There is no ACK, so the sender may repeat: a repeat must be harmless |
| Unknown commands dropped silently, a line never partly applied | Old firmware meets new commands |

**One way.** The device obeys and does not acknowledge. It works on a receive-only wire (the
RB-02 UART has only RX connected). What a sender can see afterwards is indirect: the data the
device already sends (`$RBATT` field 16 filled after a compass calibration, `$RBAIR` carrying
the QNH, `$RBDSP` field 11 the screen shown) and, on RB-11, `$RBDIA` lines (the `ATTRATE` chosen,
the calibration read back, the reason a calibration was refused).

**Read-back is the exception** (RB-11, owner 2026-12-20): `$RBCMD,CALIBRATION` makes the node
answer with two `$RBDIA,0,MAG,CALIBRATION=...` / `$RBDIA,0,AXIS,CALIBRATION=...` lines; sending
those back with `$RBCMD` in place of `$RBDIA,0` writes them. That is how a calibration is
saved and restored without a screen.

## 2. The commands, by what they can do in flight

The catalogue is rb-esp's (§ Commands), plus what RB-11 added (`ATTRATE`, `CALIBRATION`, `MAG`,
`AXIS`, `TCCAL`). Grouped here by consequence, because that is what the "who and when"
decisions hang on.

| Class | Commands | Effect | Worst case if sent at the wrong moment |
|---|---|---|---|
| **A. Presentation** | `SCR`, `SCRDEF`, `LIGHT`, `DEMO`, `UNITSPD`, `UNITQNH`, `UNITTEMP`, `GSCALE`, `GRESET`, `TIMER`, `HDG` (RB-02 heading source MAG/TRK/GYR, a centre tap in flight today) | What a display shows | A screen changes or goes dark (`LIGHT,0`) in flight |
| **B. Altimeter setting** | `QNH`, `QNHAUTO` | The indicated altitude | A wrong QNH on the backup altimeter |
| **C. Data correction, stored** | `MAGCAL,RESET` (deletes the compass calibration), `PANEL`, `FILT`, `ATTCOMP`, `LOOPMS`, `MAGMOUNT`, `MAGOFS`, `MAGVAR`, `MAGDIP`, `MAGFILT`, `BAROADJ`, `IASFILT`, `TCCAL`, `MAG,CALIBRATION=`, `AXIS,CALIBRATION=` | The attitude, heading, altitude, airspeed or engine temperatures every master and display then uses | A wrong horizon or heading, believed, kept after a power cycle |
| **D. Procedures** | `CAGE`, `PANELSET`, `IASZERO`, `MAGCAL,…` but `RESET`, `MAGSWING,…`, `MAGALIGN` | Start a calibration that samples the present state | Caged while turning, pitot zeroed with airspeed, compass fitted to a bad circle. The device keeps the checks its button has: not rotating, pressure under 150 Pa; on RB-11 `MAGCAL,START` needs a GPS fix and samples only above 55 km/h, `MAGALIGN` is refused below 55 km/h, without wings level or without a valid heading |
| **E. Link and rate** | `GPSBAUD`, `GPSCOMP`, `NMEAOUT`, `BT`, `BTGPS`, `ATTRATE` | What and how the device sends or listens | The master loses the device's data (`NMEAOUT,0`), the GPS port goes off. `GPSCOMP,0`: on RB-11 roll and pitch go empty; on RB-02 only the GPS acceleration compensation goes off (an attitude change, so class C there) |
| **F. Destructive** | `RESET,ALL,<serial>`, `OFF,<serial>` | Settings cleared, or deep sleep until a power cycle | The device lost for the rest of the flight. They carry the device serial so a stray or broadcast line cannot trigger them |
| **G. Read** | `CALIBRATION` | Answer in `$RBDIA` | None |

## 3. Where a command travels

```
 PC (tools/rb11.py, terminal) ──USB──► node / display          exists today, no RB-01
 RB-01 serial output port ─────USB──► RB-11 / RB-02            the line RB-01 already writes
 GPS receiver or master ────UART──► RB-02 UART (RX only)     the RB-02 GPS port
```

The RB-02 UART RX is its **GPS port**, not a FLARM input. It can carry commands only on a build
with no GPS there, or when the master relays GPS on it; RB-01's FLARM NMEA output must never be
that relay (next point).

- **One wire, every listener obeys.** RB-01's NMEA sending (`sendNetFLARM`, `sendNetFLARMFull`,
  `main/network.go`) goes to *every* output with the capability, UDP and TCP clients included.
  A command must never go through it: it would reach every device on every port, and a PC or
  tablet on Wi-Fi. A command needs its own path to **one** port.
- **Several devices on one wire** cannot be told apart today. rb-esp open decision 5 proposes
  an optional serial number: `$RBCMD,@F412FA9C1E20,LIGHT,60`. To reserve before the first
  release that reads `$RBCMD`, not to add after.
- **RB-01 never relays `$RBCMD`.** Its two passthroughs are allow-lists: UDP from an EFB
  (`passthruePrefixes`, `main/autopilotudp.go`: `$GPRMB`, `$GPAPB`, ...) and BLE
  (`main/network.go`). Adding `$RBCMD` to either would let any Wi-Fi or Bluetooth client
  recalibrate the aircraft's sensors. Keep it off them; a test should pin it (section 8).
- **The node never echoes or forwards** what it receives (RB-11 `docs/protocol.md`), and drops
  `$RB...` on its GPS port, so a command cannot loop back through it.
- **No authentication on the wire.** Trust is the physical wiring. Whatever reaches the port is
  obeyed, so the gatekeeper has to be the sender: RB-01. rb-esp's open decision 1 puts an
  in-flight refusal in the device too (GPS speed). Both can hold: the device's check is the
  last line for a PC sender, RB-01's the first for its own (section 7.2).

## 4. Which RB-01 port would carry it

The ports RB-01 already reads a node on (`attitudeSerialInputs()`):

| Port | Today | To send |
|---|---|---|
| A serial output with `InputProtocol` `1` (`SerialOutputs`) | written by the output queue, read by `serialInputReader` | write through the same `serialConnection`, at the head of its queue, never dropped by `maxAge` |
| `AttitudeSerialInDevice` | opened by `initAttitudeSerial()`, read only | the port is open read-write already; a writer would share it with `attitudeSerialReader` |

A node RB-01 only sends to (no input set) has no way back for `$RBDIA`, so a command there is
blind. Proposal: only ports RB-01 also reads.

## 5. What RB-01 would add (not to build yet)

1. `sendRBCMD(port, command string, values ...string) error`: builds and checksums the line,
   refuses over 82 characters, characters outside the printable ASCII, a `$` or `*` in a value,
   and any command not in an allow-list compiled into RB-01 (class by class, section 2).
2. The gate (section 7): who asked, and whether the aircraft state allows the command's class.
3. An entry for every command sent: the alert list as a silent info (`RBCMD <port>: <line>`)
   and the flight log, so a changed horizon can be traced to the command that changed it.
4. The answer: the `$RBDIA` lines of the next seconds (`main/rbdia.go` already lists them),
   and for a read-back a parser of `CALIBRATION=` to store a copy in RB-01 (restoring a
   replaced node).
5. The caller: a REST endpoint (`POST /rbcmd`, local only) for the Settings page, not a free
   text field. A Settings section per device type with the commands of its class.

## 6. What the devices already decided

- RB-02: `RESET` and `OFF` need the serial; `GPSBAUD` only on USB; `CAGE`, `PANELSET`,
  `IASZERO`, `MAGCAL` keep the button's checks.
- RB-11: `ATTRATE` and `GPSCOMP` are not stored (back to 10 Hz and on at power-on); a good
  compass fit is applied and saved with no `ACCEPT`; display commands are dropped.
- RB-11 PLAN Q8, "who sends `$RBCMD`": answered "PC tool first". That is the state today.

## 7. Decisions for the owner

Each with a proposal. Nothing in RB-01 sends a command until 7.1 and 7.2 are decided.

**7.1 Who may originate a command?**

| Originator | Proposal |
|---|---|
| A PC on the device's own USB (`tools/rb11.py`, a terminal) | Allowed, every class: it is the installer on the ground with the device in hand |
| The pilot, from RB-01 Settings | Allowed for the classes 7.2 permits, one command per action, confirmed on screen |
| RB-01 by itself (no person) | Only class B as a follow (`QNH` to the backup when the pilot sets it on RB-01) and class E `ATTRATE`, and only if decided one by one. Never C, D, F |
| A client on Wi-Fi or BLE (EFB, RB-06, a phone), RB-Cloud, RB-Sim | Never through RB-01 (section 3). RB-Sim talks to its own simulated devices |
| Another RB device on the wire (RB-02 to RB-11) | Never: RB-01 does not relay |

**7.2 When?** RB-01 knows the aircraft state better than a node, which cannot tell flight
without GNSS. Proposal, with "on the ground" = GPS ground speed under 30 km/h and indicated
airspeed under 55 km/h for 10 s, and unknown counted as flying:

| Class | On the ground | In flight |
|---|---|---|
| A presentation, G read | yes | yes |
| B altimeter setting | yes | yes, by the pilot |
| C data correction | yes | **no** |
| D procedures | yes, except `MAGCAL,START` and `MAGALIGN` | only `MAGCAL,START` and `MAGALIGN`, which need flight, plus `MAGCAL,CANCEL` |
| E link and rate | yes | **no**, but `ATTRATE` |
| F destructive | yes, with the serial typed by the pilot | **no** |

**7.3 Addressing.** Reserve `@<serial>` (rb-esp decision 5) now, in rb-esp and RB-11, so that
two nodes on one hub or a node and an RB-02 on one wire can be told apart. Proposal: RB-01
always addresses, once the nodes report their serial (a `$RBDIA,0,SYS,...` line).
This is firmware work, not a doc line (RB-11 session, 2026-12-23): today RB-11 drops
`$RBCMD,@<serial>,...` silently as an unknown command; its parser takes at most 4 fields, so an
addressed `PANEL`, `FILT` or `TCCAL` needs that limit raised; and an addressed
`MAG,CALIBRATION=` with wide centres (±4912 µT, two decimals) can pass `RS_CMD_LINE_MAX` 80.
The address needs a length budget, or a shorter form of the long commands.

**7.4 Saving the device's calibration in RB-01.** Read back with `CALIBRATION` after every
successful fit and keep it per device serial, so that a replaced or reset node can be
restored. Proposal: yes, with the restore a class C command (ground only).

**7.5 One catalogue.** rb-esp and RB-11 each keep a list, and they have started to differ
(`ATTRATE` 2-100 in RB-11, not in rb-esp; `TCCAL` only in RB-11). Proposal: one table, in
rb-esp's document, that RB-11 and RB-01 point to. The rb-esp session listed what that table has
to settle (2026-12-23):

- **Read-back.** rb-esp's scope says no ACK, no reply, no read command; RB-11 has `CALIBRATION`
  answered in `$RBDIA`. The scope becomes per device.
- **Frozen names.** rb-esp says names can change until the first release that reads them;
  RB-11 has read them since, so the shared ones are fixed.
- **`MAGCAL`.** rb-esp needs `ACCEPT`/`CANCEL`; RB-11 saves a good fit at once. Same command,
  different meaning: name it per device or align one firmware.
- **Mounting.** rb-esp `MAGMOUNT,<0-47>`, RB-11 `AXIS,CALIBRATION=...`: one concept, two forms.
- **Addressing.** rb-esp decision 5 calls `@<serial>` optional, 7.3 here wants it always;
  `@` + 12 hex + comma takes 14 of the 80 characters (7.3).

## 8. Tests to write with the implementation

- `sendRBCMD`: checksum, length limit, refused characters, commands outside the allow-list.
- The gate: each class against the ground/flight states of 7.2, unknown state counts as flying.
- No relay: a `$RBCMD` arriving on UDP, BLE, a FLARM input or an `RB-SERIAL` input never reaches
  any output (already true by the allow-lists; pin it).
- One port: a command written to one serial output appears on no other output and no network client.
- On a real RB-11: `CALIBRATION` read back, written back, the node's `$RBDIA` confirms.
