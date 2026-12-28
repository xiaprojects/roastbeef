# GNSS backup from the `RB-SERIAL` device: implementation plan

**Status:** built 2026-12-28 with the owner's decisions of the same day (§9), tried on a PC with a real RB-11, not on a unit and not flown. Issue #316. **Safety impact: yes**, the
position is used by nearly every function.

When RB-01's own GPS has no fix, RB-01 uses the GNSS sentences of one remote device, the one that
[`RB-SERIAL`](attitude-source-priority.md) stands for. When its own GPS is good again, RB-01 goes back to it.

## 1. Today

An RB-11 with a GNSS receiver (`GNSS-TTL` image) sends the receiver's NMEA sentences on the same USB cable as `$RBATT` and `$RBAIR`.
RB-01 drops them: `handleSerialLine()` (`main/remotesensor.go`) knows only `$RB…` sentences. To use them, the device
must be the GPS input, and then its attitude, air and engine data are lost.

Measured on 2026-12-28, daemon on a PC, a real RB-11 board with the `RB-11-C3-SIM-BENCH` image:

| Setup | Result |
|---|---|
| Remote Sensor | all `$RB…` data. No GNSS |
| GPS input (`GpsManualDevice`) | 3D fix, 9 satellites. No `$RB…` data |
| both on one port | the two readers steal from each other: about 40 % of the `$RB…` sentences lost, `$RBDSP` never read |

So the port must keep **one reader**, which passes the GNSS sentences on.

## 2. Scope

**In:** one device, `aliasSerialDevice()`: `AttitudeSerialInDevice`, else the first serial output with `InputProtocol` `1`, else the
first `RemoteSensorDevices` entry. It works on all three inputs, because they all end in `handleSerialLine()`.

**Out:**

- the other remote devices (`SERIAL:<device>`), also when they are listed in `AttitudeSourcePriority`;
- GNSS as the first source, mixing two receivers, or a vote between them;
- u-blox configuration and diagnostics of the remote receiver: RB-01 writes nothing to it;
- changes in the RB-11 firmware. It already sends what is needed.

`AttitudeSourcePriority` does not matter here: the backup has its own setting. An RB-11 can be a GNSS backup without being an
attitude source.

## 3. Which devices are accepted

Any device (owner, §9). RB-01 does not check which RB it is, nor its firmware image, and the `$RBDSP` hello is not needed. Two conditions: the
setting is on (§7, default **off**), and the device reports a 3D fix (§4).

**A loop on the wire** can return RB-01's own `$GPRMC`, `$GPGGA` and `$GPGSA`. RB-01 would then hold its own last position for ever, as a valid
one. So the GSA must name at least one satellite: RB-01's is a constant with none. This does not depend on the product. **Do not put satellites
in RB-01's own `$GPGSA`** without a new protection here.

A `BENCH` image is accepted too: its simulated values are already announced by the node's own `$RBDIA` messages, which RB-01 shows as pop-ups.
One limit: when the device says it runs a `BENCH` image, its time never sets the system clock (§5, 6).

What each RB-11 image gives:

| Image | GNSS sentences | Backup |
|---|---|---|
| `GNSS-TTL` | its own receiver | **yes** |
| `GNSS-USB` | none: it uses RB-01's | no. If RB-01's GPS fails, both lose it |
| `NOGNSS`, `EMS-K9` | none | no |
| `BENCH`, `EMS-BENCH` | none | no |
| `SIM-BENCH` | simulated position and time | yes, for tests |

## 4. When it changes over

Two states, `OWN` and `BACKUP`. "Own GPS" is any present input: serial, or network on TCP 30011.

**The backup is ready** when the device reports a 3D fix now: RMC with status `A`, GGA with quality above 0 and GSA with mode 3
that names satellites, none older than 3 s. A sentence that says "no fix" ends it at once. There is no waiting time and no check of the distance from the last own
position: with a 3D fix, RB-01 uses it.

**The own GPS is good** when it is connected, its last RMC `A` or GGA with a fix is less than 3 s old, and its last RMC and GGA do not say
"no fix".

| From → to | Condition |
|---|---|
| `OWN` → `BACKUP` | own GPS not good, and the backup is ready |
| `BACKUP` → `OWN` | own GPS good for 10 s without a break (as `attitudeReturnHold`), or at once if the backup is no longer ready and own GPS is good |
| both bad | stay as it is; the position becomes invalid as today |

- **At start** RB-01 waits `GPS_Backup_StartDelaySec` (default 10 s, from the start of the daemon) for its own first fix before it uses the
  backup. After the first own fix the wait is over: a later loss changes over at once.
- **The change is transparent:** no alert, no sound. "GPS fix lost" (`main/gpsfixalert.go`, 3 s after the fix became invalid) is not raised
  when the backup is ready.

## 5. How it works

```
own GPS reader ──┐
TCP 30011 ───────┼─► processNMEALine(line) ──► health of own GPS
baud detection ──┘          │
                            ├─ GNSS sentence and state BACKUP ─► dropped
                            └─ else ─► parsed as today

handleSerialLine(dev) ─► GNSS sentence, dev is RB-SERIAL
                            └─► processBackupNMEA(line) ──► health of the backup
                                      ├─ state OWN    ─► dropped
                                      └─ state BACKUP ─► the same parser
```

New file `main/gpsbackup.go`. The choice of the state is a pure function of the two healths and the time, so that it can be tested
without a port.

**Only one receiver writes at a time.** The check of the state and the write are under the same lock, `mySituation.muGPS`.
`processNMEALineLow()` takes that lock itself, so its body needs a variant for a caller that already holds it.

**Sentences taken from the backup:** RMC, GGA, GSA, GST, GSV, with any talker the parser knows. Nothing else. `$PFLAA`, `$PGRMZ` and
`$POGNB` must never enter by this way.

**Sentences of the own port that are not GNSS** (traffic, tracker, `$PGRMZ`) are processed in both states.

### What must change in the present code

These are the places where a simple "also call `processNMEALine()`" would fail:

| # | Place | Problem | Change |
|---|---|---|---|
| 1 | `isGPSValid()` (`gps.go`) | false whenever `GPS_connected` is false, so an unplugged own GPS makes the backup invalid | accept `BACKUP` as connected |
| 2 | `updateStatus()` (`gen_gdl90.go`) | clears fix and satellites when own GPS is not connected | the same |
| 3 | `updateStatus()`, `isGPSConnected()` | a silent own GPS is found through `GPSLastValidNMEAMessageTime`. The backup would keep that time fresh, and the own GPS would never be opened again | a separate time for the last sentence of the own GPS |
| 4 | `detectOpenSerialPort()` | parses a sentence of the own GPS during baud detection, every 4 s while it is searched for | it counts as a sentence of the own GPS |
| 5 | `GPS_detected_type` | says what the own GPS is, and is reset at each new search | the backup never writes it; the source goes in a new field |
| 6 | RMC sets the system clock (`date -s`) | the two receivers could move the clock back and forth | the backup sets it only if own GPS has given no time since start, and never from a `BENCH` image |
| 7 | GSA accuracy | the HDOP estimate waits until the last GST is 10 s old | clear `GPSLastAccuracyTime` at each change |
| 8 | `initGPSSerial()` | opens `/dev/serialin`, which on a unit is the RB-11: two readers on one port (§1) | with the setting on, it never opens a port read as a remote sensor |

At each change also clear the vertical speed (`gpsVSpeed`), `myGPSPerfStats` and `Satellites`: a slope or a turn computed across two
receivers is false.

## 6. What the pilot sees, and who uses the position

- **No alert** for the change of source, in either direction (owner, §9). "GPS fix lost" still comes when both are lost.
- **`/status`:** `GPS_Source`: `OWN`, `RB-SERIAL`, or empty while there is no valid position; `GPS_Backup_Ready`: true or false. The second one lets the pilot check
  the backup **before** it is needed.
- **`/situation` and flight log:** `GPSSource`, so a flight can be analysed.
- **Settings and the `sensors` and `gnssdiag` addons:** source in use, and whether the backup is ready. The diagnostics of `gnssdiag` stay those
  of the own receiver, and must say so.

Every user of `isGPSValid()` takes the backup position with no change: map, terrain alerts, autopilot, GDL90 and FLARM output,
Hobbs meter, AHRS correction.

**Independence is lost in part.** With the backup in use, RB-01's own AHRS and the RB-11's attitude are corrected by the **same**
receiver. If it is wrong, both are wrong and they may agree: the [sensor quorum](sensor-quorum.md) cannot see it. This must be written in the
safety analysis.

## 7. Setting

| Key | Type | Default | Meaning |
|---|---|---|---|
| `GPS_Backup_RBSerial` | bool | `false` | use the GNSS sentences of the `RB-SERIAL` device when RB-01's own GPS has no fix |
| `GPS_Backup_StartDelaySec` | int | `10` | seconds after the start of the daemon to wait for the own first fix, 0 to 600 |

In Settings > AHRS, beside Remote Sensors, with the name of the device that will be used. `GPS_Enabled` `false` turns off the backup too.

On a unit, `debian/10-stratux.rules` calls the RB-11 `/dev/serialin`. An RB-01 without a u-blox would open it as its **own** GPS, the "both on
one port" case of §1: §5, 8 prevents it.

**`RB-SERIAL` follows the configuration, not what is connected.** With more than one device, a new serial output with `InputProtocol` `1` and an
earlier path changes the device it stands for, and the backup with it. The settings page shows the device in use.

## 8. Steps

Built in one change (owner). Requirements `RB-HLR-SIT-170` to `RB-HLR-SIT-200`.

| Step | Content | Tests |
|---|---|---|
| 1 | Health and time of the own GPS (§5, 3 and 4). No change in behaviour with the setting off | present GPS tests unchanged |
| 2 | Health of the backup, §3 conditions, `GPS_Backup_Ready`, the settings | each condition alone; the wrong device; any product; RB-01's own output returned |
| 3 | The change of source, resets, `GPS_Source`, flight log | the state table of §4, both ways; no "GPS fix lost" when ready; clock; traffic on the own port still read; race detector |
| 4 | Settings page and addons, `docs/http-api.md`, `docs/settings-reference.md` | display tests |
| 5 | Bench, then flight | below |

End to end without a unit: `test/integration/test_gpsbackup.py`, own GPS on TCP 30011, the RB-11 on a pseudo-terminal or a real board with
`--device`.

**Measured 2026-12-28 on a PC,** real RB-11 board with the `RB-11-C3-SIM-BENCH` image on USB, own GPS simulated on TCP:

| Event | Result |
|---|---|
| start with no own GPS | backup in use 11 s after start |
| own GPS connected | back to it after 11 s |
| own GPS silent | first backup position 3.4 s later |
| own GPS disconnected | first backup position 0.4 s later |

Not done: a unit, a `GNSS-TTL` node with a real receiver, a u-blox as the own GPS, a flight.

**Bench,** with a `GNSS-TTL` node: unplug the own GPS, cover its antenna, plug it in again, start without it, unplug the node while it
is in use. Note the time without a position each time.

**Flight:** the log shows how often the backup was ready (`status`, `GPS_Backup_Ready`) and which source each fix came from
(`mySituation`, `GPSSource`).

## 9. Decisions of the owner, 2026-12-28

| # | Question | Decision |
|---|---|---|
| 1 | Does the autopilot stay engaged on the backup position? | yes. The change is transparent, without an alert |
| 2 | Which devices | all, with no check of the product. `BENCH` images are not refused: the node already shows a `$RBDIA` pop-up |
| 3 | Wait at start before the backup | a setting, default 10 s |
| 4 | Limit of distance for the first backup position | none: change over when the backup has a 3D fix |
| 5 | A spoken sentence | no |
| 6 | One explicit device path in place of the `RB-SERIAL` device | no, `GPS_Backup_RBSerial` stays a bool |

## 10. Done when

- With a ready `GNSS-TTL` node, losing the own GPS leaves the position valid again within 4 s, with no alert.
- With the setting off, every present GPS test passes unchanged and no GNSS sentence of a remote device is parsed.
- No test or bench run ever shows sentences of both receivers applied in the same state.
- The tests, the bench and the flight are reported separately: built, bench, flown.
