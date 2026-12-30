# Dynon FlightDEK-D180: engine data into RB-01

Status (2026-12-25): **planned, nothing built.** The old prototype, `EMSDrivers/`, is removed. The
frame format below comes from Dynon's manual and was checked against the prototype's recorded log.
No D-180 has been connected to an RB-01.

**Goal:** an aircraft with a D-180 sees its engine data on the RB-01 EMS pages, with the engine
alerts and the flight log, by connecting one serial cable and changing one setting.

**Approach:** the daemon reads the port itself, as a new `InputProtocol` on the existing serial
ports, and passes each frame to `ems.postFrame()`, the entry point `POST /setEMS` already uses.
Pages, alerts, log, `$RBEMS` / `$RBCYL` output and rbvoice then need no change. There is no separate
driver process.

**Out of scope:** the D-180's EFIS port (attitude, airspeed, altitude; its format is on page 11-5 of
the manual) and Dynon SkyView, which is a different product with a different format.

## 1. What the D-180 sends

Source: *FlightDEK-D180 Pilot's User Guide* Rev H, Appendix A, and *Installation Guide* Rev H
(links in §7).

- **Port:** the EMS 37-pin connector. The EFIS 25-pin connector is a separate port that carries only
  EFIS data. The manual says the EMS data is streamed constantly in normal operation.
- **Line:** RS-232, 115200 baud, 8 data bits, no parity, 1 stop bit, no flow control.
- **Frame:** 119 ASCII characters, then CR LF. Fixed columns, no separators, no start marker.
- **Rate:** 4 frames a second in the recorded log, about 480 bytes a second. The manual gives no rate.

| Offset | Width | Field | Unit as sent | EMS key | Conversion |
|---:|---:|---|---|---|---|
| 0 | 8 | Time: hour, minute, second, 1/64 s | 2 digits each | – | not used |
| 8 | 4 | Manifold pressure | inHg × 100 | `manifoldpressure` | ÷ 100 |
| 12 | 3 | Oil temperature | °F | `oiltemperature` | to °C |
| 15 | 3 | Oil pressure | PSI | `oilpressure` | as is |
| 18 | 3 | Fuel pressure | PSI × 10 | `fuelpressure` | ÷ 10 |
| 21 | 3 | Volts | V × 10 | `batteryvoltage` | ÷ 10 |
| 24 | 3 | Amps, signed | A | `amps` | as is |
| 27 | 3 | RPM | RPM ÷ 10 | `enginerpm` | × 10 |
| 30 | 3 | Fuel flow | US gal/h × 10 | `fuelflow` | ÷ 10 × 3.785, L/h |
| 33 | 4 | Fuel remaining, signed | US gal × 10 | `fuelremaining` | ÷ 10 × 3.785, L |
| 37 | 3 | Fuel level 1 | US gal × 10 | `fuel1` | ÷ 10 × 3.785, L |
| 40 | 3 | Fuel level 2 | US gal × 10 | `fuel2` | ÷ 10 × 3.785, L |
| 43 | 3 × 8 | General purpose inputs 1 to 3 | see below | see below | see below |
| 67 | 4 | General purpose thermocouple | °F | – | not used |
| 71 | 6 × 4 | EGT 1 to 6 | °F | `egt1` … `egt4` | to °C |
| 95 | 6 × 3 | CHT 1 to 6 | °F | `cht1` … `cht4` | to °C |
| 113 | 2 | Contacts 1 and 2 | `0` / `1` | – | not used |
| 115 | 2 | Product ID | hex | – | not used |
| 117 | 2 | Checksum | hex | – | §1.1 |

Negative values carry a `-` inside the width: `-12`, `-034`.

Each **general purpose input** is a 3-character label and 5 characters of data, chosen by the
installer. Look up the label, never the position:

| Label | Meaning | Use |
|---|---|---|
| `OAT` | Outside air temperature, °F | `outsidetemperature`, to °C |
| `CLT` | Coolant temperature, °F | `coolanttemperature`, to °C |
| `N/A` | Unused, data is `XXXXX` | skip |
| `CRB`, `CLP`, `FL3`, `FL4`, `CHT`, `TRA`, `TRE`, `TRR`, `FLP` | Carburettor temperature, coolant pressure, fuel levels 3 and 4, CHT, trims, flaps | skip for now: no EMS key today |

Inputs wired through an HS34 expansion module are not in the stream at all.

**Why these units.** RB-01 keeps EMS temperatures in °C and converts them for the pilot
(`emsApplyPilotUnits`, `web/RB-01/js/global.js`), and the limits in `rbvoice-aircraft-rules.json` are
in °C too. The shipped `ems.json` draws fuel in litres, pressures in PSI and manifold pressure on an
inHg scale (its label says `mmHg`, which is wrong).

### 1.1 Checksum

The value makes the frame add up to zero: the sum of the first 117 bytes, plus the checksum read as
hex, is 0 modulo 256.

This is **not** the NMEA checksum, which is an XOR. The rule holds on every complete line of the
recorded log and on the manual's own example, a good first test case:

```
0012224826351340262441240122631320562191191OAT00090TRE-0061FLP0001020481378139214061421143514503583533633743843951103D2
```

### 1.2 The recorded log

6,923 complete frames from a real engine (and a first line cut short), 28 min 50 s, from 23:32:36 to 00:01:27 by the D-180 clock. The
aircraft, date and firmware are not recorded. RPM goes from 0 to 2730 and manifold pressure from 5.2
to 29.15 inHg. It teaches two things:

- **Unconnected inputs send numbers, not blanks.** Judging by the values, only four cylinders are
  fitted, yet EGT 5 sits near 591, EGT 6 reads 70 to 97 and CHT 6 is often 999. This is why only
  cylinders 1 to 4 are read.
- **The clock passes midnight**, one more reason not to use the D-180's time.

## 2. Why the prototype was dropped

`EMSDrivers/edm/EMSSocketDriverEDM.py` (July 2024) never talked to a D-180. It replayed the log file
above into `POST /setEMS`, one frame per second. It should not be used as a reference:

- **Most scale factors are wrong.** The table shows one frame of the log.
- **Its key names are not read any more.** `map`, `volt` and `rpm` are now `manifoldpressure`,
  `batteryvoltage` and `enginerpm`.
- **It ignores the checksum**, so a damaged frame would be shown as engine data.

| Value | Sent | Prototype | Correct |
|---|---|---|---|
| Manifold pressure | `1120` | 22.4 | 11.2 inHg |
| RPM | `098` | 1960 | 980 |
| Oil pressure | `064` | 3.2 | 64 PSI |
| Oil temperature | `108` | 54 | 42.2 °C |
| EGT 1 | `0945` | 47.25 | 507.2 °C |
| CHT 1 | `284` | 113.6 | 140.0 °C |

The column widths were right, and so was the log. Both stay in the git history (§4, step 1).

## 3. Wiring and settings

**Cable.** From the EMS 37-pin connector: pin 11 is the D-180's transmit, pin 30 is ground. Dynon's
harness brings them to a DB9 female, pins 2 and 5.

- Leave **pin 12, the D-180's receive, unconnected.** RB-01 has nothing to send, and Dynon uses the
  EMS port's receive line for other devices, such as a GPS or SL30 radio.
- The levels are **RS-232, not 3.3 V**: use a USB to RS-232 adapter or a level converter. Wired
  straight to the Pi's UART pins it can damage the Pi.
- **The port has one purpose at a time.** If a GPS or an SL30 is already on it, RB-01 cannot have it.

**Device name.** The daemon opens only `/dev/serialout0` … `9` and `/dev/serialout_nmea0` … `9`. A
plain USB adapter appears as `/dev/ttyUSB0`, or as `/dev/prolific0` for a PL2303, and is not opened.
It needs a udev rule in `debian/10-stratux.rules` that matches **that adapter** (by serial number or
USB port) and gives it a free `serialout` name. Do not match every PL2303: some GPS receivers use the
same chip.

**Setting**, once built. There is no page for `InputProtocol` today, only the API:

```sh
curl -X POST http://192.168.10.1/setSettings -d \
 '{"SerialOutput": {"DeviceString": "/dev/serialout1", "Baud": 115200, "Capability": 0, "InputProtocol": 3}}'
```

A new port starts at 38400 baud, so the speed must be set too.

## 4. The work

Open the issue first (`docs/certification/development-process.md`); the function is EMS.

1. **Fixture.** Cut a short piece of the log into `main/testdata/`. Do not use `test-data/`: git
   ignores it. This takes an idle, a cruise and a midnight section, 300 frames:

   ```sh
   mkdir -p main/testdata
   git show 323d75c5:EMSDrivers/edm/stream_0620_0032.edm | grep . |
     awk 'NR>1000&&NR<=1100 || NR>3000&&NR<=3100 || NR>6520&&NR<=6620' > main/testdata/dynon-d180-ems.txt
   ```

2. **Parser**, new file `main/dynond180.go`: `parseDynonD180(line string) (map[string]float32, bool)`,
   a pure function.
   - Reject the whole frame if it is not exactly 119 characters or the checksum is wrong.
   - Skip a single field that is not a number, and keep the others.
   - The first line after opening the port is usually cut. It fails the length check: no special case.

3. **Input protocol**, `main/network.go`: add `SERIAL_INPUT_DYNON_D180 = 3` (2 is "messages only" since 2026-12-30), accept it in
   `validSerialInputProtocol`, and add its line handler to `serialInputHandler`. The
   reader, line splitting, unplug detection and `DumpFile` are already there.
   `attitudeSerialOutputs` tests for protocol 1, so the port does not become an attitude source.

4. **Stop the port from transmitting**, `serialOutWatcher` in `main/network.go`. Today a port saved as
   DISABLED (`Capability` 0) has its capability changed to GDL90 when it is opened, so RB-01 would
   send GDL90 to the D-180. The check a few lines below for a disabled port opened only for its input
   can never be true. Keep 0 as disabled when the port is wanted for its input.
   - This also changes `$RBATT` ports (protocol 1) saved with `Capability` 0: they stop sending GDL90.
     Say so in the issue.
   - Leave the old-settings fix as it is for ports with no input. Changing that is a separate decision.

5. **Bad frames must be visible.** Count good and rejected frames per port, and log the first rejected
   one and then at most one line a minute. A wrong baud rate must not look like "no EMS fitted".

6. **Documents:** `InputProtocol` in `docs/http-api.md` and `docs/settings-reference.md`, the new test
   file in `AGENTS.md`, wiring in `docs/hardware/`.

## 5. Behaviour to know about

- **D-180 off or cable out.** Frames stop. After 5 s "EMS data lost" is raised, but only if an engine
  rule was yellow or red (`checkFeed`, `main/ems.go`). Otherwise the pages keep the last values. This
  is the same for every EMS sender today.
- **A skipped field keeps its last value**, for the same reason: `postFrame` has no way to say "this
  probe is gone". Decide this before a failed probe can be trusted to show as failed (§6).
- **One sender per value.** With `rb-ems-go` or an RB-11 on the same aircraft, both write the same keys
  and the value jumps between them. Nothing detects this. Use the D-180 or the RB sensors, not both.
- **Engine limits are not Dynon's.** The D-180's own alarm limits are not in the stream. The shipped
  rules were written for one aircraft: they read EGT 1 to 3 and CHT 1, 2 and 4 only. Each aircraft
  needs its own `rbvoice-aircraft-rules.json`, or it gets false or missing alerts.

## 6. Open questions

| # | Question | How to settle it | Until then |
|---|---|---|---|
| 1 | What does the D-180 send for a failed or unplugged probe? The manual does not say | Unplug one CHT, one EGT and the oil temperature on a real unit, with `DumpFile` on | Show the number as sent |
| 2 | Is CHT `999` a "no reading" code or the top of a 3-digit field? | Same test | Do not filter it: 999 °F is 537 °C, so a fitted cylinder raises a red alert |
| 3 | Six-cylinder engines | Needs `egt5`, `egt6`, `cht5`, `cht6` in the pages and the unit conversion, and a cylinder count setting | Cylinders 1 to 4 |
| 4 | `fuelflow` in L/h: no document fixes its unit | Owner decision | L/h, to match the tanks in litres |
| 5 | Does an EMS-D10 or EMS-D120 work too? | Compare their manuals, then a real unit | Claim the D-180 only |

## 7. Done when

**Automatic** (`make check`):
- The manual's example (§1.1) gives 26.35 inHg, 2630 RPM, oil 56.7 °C and 26 PSI, fuel pressure
  24.4 PSI, 12.4 V, 12 A and OAT 32.2 °C.
- The frame in §2 gives the "Correct" column.
- Every fixture frame is accepted. The same frame with one digit changed, one character missing or one
  extra is rejected, and nothing is posted.
- Labels are found in any of the three inputs; `N/A` gives no key; negative amps and temperatures work.
- Through a pseudo-terminal, as in `serialinput_test.go`: frames cut at any byte reach `/getEMS`, and
  with `Capability` 0 **nothing is written to the port**.

**On the bench:** the log replayed at 4 Hz into a real RS-232 adapter, with the EMS and EGT pages, the
alerts and the flight log checked. Then unplug and reconnect the adapter: data returns by itself.

**On an aircraft with a D-180:** every value compared with the D-180's own screen, engine off, at idle
and at run-up power, and question 1 answered. The feature is not announced before this.

**Sources**
- [FlightDEK-D180 Pilot's User Guide, Rev H](https://dynonavionics.com/includes/guides/FlightDEK-D180_Pilot's_User_Guide_Rev_H.pdf), Appendix A, pages 11-1 to 11-6
- [FlightDEK-D180 Installation Guide, Rev H](https://dynonavionics.com/includes/guides/FlightDEK-D180_Installation_Guide_Rev_H.pdf), pages 4-4 and 4-5, and the EMS 37-pin table
