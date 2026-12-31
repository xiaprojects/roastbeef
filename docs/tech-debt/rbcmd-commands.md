# `$RBCMD`: commands to RB devices, and who may send them

**Status:** written 2026-12-23; the decisions were taken on 2026-12-23 and 2026-12-25 (section 7). Since
2026-12-31 RB-01 sends commands, from its page `#/addons/devicecommands` (`main/rbcmd_rest.go`), and since 2026-12-30 it obeys two that come in on a
serial input, `NAV` and `SHOW` (`main/displaycmd.go`). Not in a release, and not tried on a unit.

**The reference is in rb-platform**, [docs/remote-commands.md](https://github.com/xiaprojects/rb-platform/blob/main/docs/remote-commands.md): the hello, the handshake, and one table
of commands, devices and priorities. This document keeps what the table does not say: what each class of command can do
wrong, and why it was decided so. The design of the sender is [rbcmd-plan.md](rbcmd-plan.md).

Sources, read 2026-12-23:

- rb-esp `docs/tech-debt/rbcmd-display-settings.md`: the proposal (2026-12-18) and the command
  catalogue for RB-02 and the other displays. It is not published (that folder is ignored by git): its commands are now in the rb-platform table.
  The P1 commands are built in rb-esp after release 1.7.4; P2 and P3 are planned.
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
| Absolute values only, no toggles and no `+1` | A confirmation can be lost and the pilot sends again: a repeat must be harmless |
| Unknown commands dropped silently, a line never partly applied | Old firmware meets new commands |

**Confirmed since 2026-12-25.** A device says each command it understands as `$RBDIA,0,SYS,<line>`: RB-11 does it, and the
RB-02 family with the P1 commands (after rb-esp 1.7.4). It means understood, not succeeded. On a receive-only wire (the
RB-02 UART has only RX connected) nothing comes back, and what a sender can see is indirect: `$RBATT`
field 16 filled after a compass calibration, `$RBAIR` carrying the QNH, `$RBDSP` field 11 the screen shown.

**Read-back** (RB-11, owner 2026-12-20): `$RBCMD,CALIBRATION` makes the node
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
| **C. Data correction, stored** | `MAGCAL,RESET` (deletes the compass calibration), `PANEL`, `FILT`, `ATTCOMP`, `LOOPMS`, `MAGMOUNT`, `MAGOFS`, `MAGVAR`, `MAGDIP`, `MAGFILT`, `BAROADJ`, `IASFILT`, `TCCAL`, `EMSBAR` and `EMSNUM` (RB-04 engine colours: a wrong limit shows green on a hot engine), `MAG,CALIBRATION=`, `AXIS,CALIBRATION=` | The attitude, heading, altitude, airspeed or engine temperatures every master and display then uses | A wrong horizon or heading, believed, kept after a power cycle |
| **D. Procedures** | `CAGE`, `PANELSET`, `IASZERO`, `MAGCAL,…` but `RESET`, `MAGSWING,…`, `MAGALIGN` | Start a calibration that samples the present state | Caged while turning, pitot zeroed with airspeed, compass fitted to a bad circle. The device keeps the checks its button has: not rotating, pressure under 150 Pa; on RB-11 `MAGCAL,START` needs a GPS fix and samples only above 55 km/h, `MAGALIGN` is refused below 55 km/h, without wings level or without a valid heading |
| **E. Link and rate** | `GPSBAUD`, `GPSCOMP`, `NMEAOUT`, `BT`, `BTGPS`, `ATTRATE` | What and how the device sends or listens | The master loses the device's data (`NMEAOUT,0`), the GPS port goes off. `GPSCOMP,0`: on RB-11 roll and pitch go empty; on RB-02 only the GPS acceleration compensation goes off (an attitude change, so class C there) |
| **F. Destructive** | `RESET,ALL,<serial>`, `OFF,<serial>` | Settings cleared, or deep sleep until a power cycle | The device lost for the rest of the flight. They carry the device serial so a stray or broadcast line cannot trigger them |
| **G. Read** | `CALIBRATION` | Answer in `$RBDIA` | None |

## 3. Where a command travels

```
 PC (tools/rb11.py, terminal) ──USB──► node / display          exists today, no RB-01
 RB-01 serial port ────────────USB──► RB-11 / RB-02 / ...      one command to one port, from the commands page
 GPS receiver or master ────UART──► RB-02 UART (RX only)     the RB-02 GPS port
```

The RB-02 UART RX is its **GPS port**, not a FLARM input. It can carry commands only on a build
with no GPS there, or when the master relays GPS on it; RB-01's FLARM NMEA output must never be
that relay (next point).

- **One wire, every listener obeys.** RB-01's NMEA sending (`sendNetFLARM`, `sendNetFLARMFull`,
  `main/network.go`) goes to *every* output with the capability, UDP and TCP clients included.
  A command never goes through it: it would reach every device on every port, and a PC or
  tablet on Wi-Fi. It has its own path to **one** port (`main/rbcmd_targets.go`).
- **Several devices on one wire** cannot be told apart today. rb-esp open decision 5 proposes
  an optional serial number: `$RBCMD,@F412FA9C1E20,LIGHT,60`. To reserve before the first
  release that reads `$RBCMD`, not to add after.
- **RB-01 never relays `$RBCMD`.** Its two passthroughs are allow-lists: UDP from an EFB
  (`passthruePrefixes`, `main/autopilotudp.go`: `$GPRMB`, `$GPAPB`, ...) and BLE
  (`main/network.go`). Adding `$RBCMD` to either would let any Wi-Fi or Bluetooth client
  recalibrate the aircraft's sensors. Keep it off them: `TestCommandIsNeverPassedOn` pins it.
- **The node never echoes or forwards** what it receives (RB-11 `docs/protocol.md`), and drops
  `$RB...` on its GPS port, so a command cannot loop back through it.
- **No authentication on the wire.** Trust is the physical wiring. Whatever reaches the port is
  obeyed, so the gatekeeper has to be the sender: RB-01, by origin, confirmation and, since 2026-12-31, the speed check of RBP-009. A device refuses nothing
  because it is in flight (section 7.2). Each device keeps the checks its buttons have.

## 4. Which RB-01 port carries it

Every serial port in the settings, except the GPS and the radios: [rbcmd-plan.md](rbcmd-plan.md) §2.
A port that RB-01 does not read is marked blind. For a display, the new input setting "messages only" gives the hello
and the confirmation without taking back RB-01's own data (§2.4 there).

## 5. What RB-01 added

In [rbcmd-plan.md](rbcmd-plan.md).

## 6. What the devices already decided

- RB-02: `RESET` and `OFF` need the serial; `GPSBAUD` only on USB; `CAGE`, `PANELSET`,
  `IASZERO`, `MAGCAL` keep the button's checks.
- RB-11: `ATTRATE` and `GPSCOMP` are not stored (back to 10 Hz and on at power-on); a good
  compass fit is applied and saved with no `ACCEPT`; display commands are dropped.
- RB-11 PLAN Q8, "who sends `$RBCMD`": the PC tool, and RB-01 (RBP-008).

## 7. Decisions

7.1, 7.2 and 7.5 are decided. 7.3 and 7.4 are open, and RBP-008 does not need them.

**7.1 Who may originate a command?** As proposed (RBP-008).

| Originator | Rule |
|---|---|
| A PC on the device's own USB (`tools/rb11.py`, a terminal) | Allowed, every class: it is the installer on the ground with the device in hand |
| The pilot, from RB-01 Settings | Allowed, every class, one command per action, confirmed on screen |
| RB-01 by itself (no person) | Not in RBP-008. Later, only class B as a follow (`QNH` to the backup when the pilot sets it on RB-01) and class E `ATTRATE`, and only if decided one by one. Never C, D, F |
| A client on Wi-Fi or BLE (EFB, RB-06, a phone), RB-Cloud, RB-Sim | Never forwarded by RB-01 (section 3). A browser on the network can use the settings page only if that is allowed on the RB-01 screen. RB-Sim talks to its own simulated devices |
| Another RB device on the wire (RB-02 to RB-11) | Never: RB-01 does not relay |

**7.2 When?** Since 2026-12-31 with the speed check of RBP-009 ([rbcmd-plan.md](rbcmd-plan.md) §6.3). Before, decided by the owner, 2026-12-25: **no limits**. RB-01 sends every class on the ground, in flight and
without a GPS fix. The proposal had been to refuse classes C, E and F in flight and to count an unknown state as
flight. The consequence is in [rbcmd-plan.md](rbcmd-plan.md) §6.3 and goes into the FHA.

**7.3 Addressing** (open)**.** Reserve `@<serial>` (rb-esp decision 5) now, in rb-esp and RB-11, so that
two nodes on one hub or a node and an RB-02 on one wire can be told apart. Proposal: RB-01
always addresses, once the nodes report their serial (the hello, field 5).
This is firmware work, not a doc line (RB-11 session, 2026-12-23): today RB-11 drops
`$RBCMD,@<serial>,...` silently as an unknown command; its parser takes at most 4 fields, so an
addressed `PANEL`, `FILT` or `TCCAL` needs that limit raised; and an addressed
`MAG,CALIBRATION=` with wide centres (±4912 µT, two decimals) can pass `RS_CMD_LINE_MAX` 80.
The address needs a length budget, or a shorter form of the long commands.

**7.4 Saving the device's calibration in RB-01** (open)**.** Read back with `CALIBRATION` after every
successful fit and keep it per device serial, so that a replaced or reset node can be
restored. Proposal: yes, with the restore a class C command, confirmed.

**7.5 One catalogue.** Decided: the table in rb-platform `docs/remote-commands.md`. What it settles:

- **Read-back and confirmation:** both devices confirm; only RB-11 has `CALIBRATION`.
- **Names:** those RB-11 reads are fixed.
- **`MAGCAL`:** RB-02 needs `ACCEPT`/`CANCEL`, RB-11 saves a good fit at once. Kept, and written there as a difference.
- **Mounting:** `MAGMOUNT` in both, `AXIS` in RB-11 only.
- **Addressing:** reserved, not built.

## 8. Tests

`main/rbcmd*_test.go`, `test/integration/test_rbcmd.py`, `test_devicecommands_page.py` and `test/display/test_devicecommands.py`. The list planned:
[rbcmd-plan.md](rbcmd-plan.md) §10.
