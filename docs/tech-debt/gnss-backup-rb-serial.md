# GNSS backup from the `RB-SERIAL` device: implementation plan

**Status:** plan, written 2026-12-28. Nothing is built. The owner decides the points in §9 first. **Safety impact: yes**, the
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

All of these must be true:

| # | Condition | Why |
|---|---|---|
| 1 | The setting is on (§7). Default **off** | a position from a new source must be asked for |
| 2 | The device said `$RBDSP` product `11` in the last 30 s | an RB-02, an RB-09 or a loop on the wire can return RB-01's own `$GPRMC`. RB-01 would then follow its own old position |
| 3 | The image name in `$RBDSP` does not contain `BENCH` | those images send a simulated position |

What each RB-11 image gives:

| Image | GNSS sentences | Backup |
|---|---|---|
| `GNSS-TTL` | its own receiver | **yes** |
| `GNSS-USB` | none: it uses RB-01's | no. If RB-01's GPS fails, both lose it |
| `NOGNSS`, `EMS-K9` | none | no |
| `BENCH`, `EMS-BENCH`, `SIM-BENCH` | none, or simulated | refused |

## 4. When it changes over

Two states, `OWN` and `BACKUP`. "Own GPS" is any present input: serial, or network on TCP 30011.

**The backup is ready** when, for 10 s without a break, the device sends RMC with status `A` and GGA with quality above 0,
neither older than 3 s.

| From → to | Condition |
|---|---|
| `OWN` → `BACKUP` | own GPS invalid (`isGPSValid()` rule: no fix for 3 s, or fix quality 0), and the backup is ready and plausible |
| `BACKUP` → `OWN` | own GPS good for 10 s without a break (as `attitudeReturnHold`), or at once if the backup fails and own GPS has a fix |
| both bad | stay as it is; the position becomes invalid as today |

- **At start** RB-01 waits 120 s for its own first fix before it uses the backup. Otherwise each cold start would raise an alert.
- **Plausible:** if own GPS had a fix less than 60 s ago, the first backup position must be nearer than 1 NM plus the distance
  flown since then at the last ground speed. If not, the backup is refused and an alert says so. Without a recent own fix there
  is nothing to compare with.
- **The time to change** must be short enough that "GPS fix lost" (`main/gpsfixalert.go`, 3 s after the fix became invalid) is not
  raised when the backup is ready.

## 5. How it works

```
own GPS reader ──┐
TCP 30011 ───────┼─► ownGPSLine(line) ──► health of own GPS
baud detection ──┘          │
                            ├─ GNSS sentence and state BACKUP ─► dropped
                            └─ else ─► processNMEALine()        (as today)

handleSerialLine(dev) ─► GNSS sentence, dev is RB-SERIAL, §3 ok
                            └─► backupGPSLine(line) ──► health of the backup
                                      ├─ state OWN    ─► dropped
                                      └─ state BACKUP ─► processNMEALine()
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
| 4 | `detectOpenSerialPort()` | parses a sentence of the own GPS during baud detection, every 4 s while it is searched for | go through `ownGPSLine()` |
| 5 | `GPS_detected_type` | says what the own GPS is, and is reset at each new search | the backup never writes it; the source goes in a new field |
| 6 | RMC sets the system clock (`date -s`) | the two receivers could move the clock back and forth | the backup sets it only if own GPS has given no time since start |
| 7 | GSA accuracy | the HDOP estimate waits until the last GST is 10 s old | clear `GPSLastAccuracyTime` at each change |

At each change also clear the vertical speed (`gpsVSpeed`), `myGPSPerfStats` and `Satellites`: a slope or a turn computed across two
receivers is false.

## 6. What the pilot sees, and who uses the position

- **Alert** `gps-source`: `GPS: own receiver lost, position from RB-11`. It closes on return to own GPS. System errors are shown
  without a special sentence; a spoken one needs a new row in five languages.
- **Alert** `gps-backup-refused`, with the reason: position too far.
- **`/status`:** `GPS_Source`: `OWN`, `RB-SERIAL` or empty; `GPS_Backup_Ready`: true or false. The second one lets the pilot check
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

In Settings > AHRS, beside Remote Sensors, with the name of the device that will be used. `GPS_Enabled` `false` turns off the backup too.

On a unit, the udev rule for the RB-11 comes first. Today `debian/10-stratux.rules` calls it `/dev/serialin`, and an RB-01 without a
u-blox opens it as its **own** GPS: the "both on one port" case of §1.

## 8. Steps

Each step is one pull request that leaves `make check` green. Requirements first, in `requirements/RB-HLR-SIT.md`, from the next free number (`RB-HLR-SIT-170`).

| Step | Content | Tests |
|---|---|---|
| 1 | The own GPS through `ownGPSLine()`, with its own health and time (§5, 3 and 4). **No change in behaviour** | present GPS tests unchanged; silent and unplugged own GPS is opened again |
| 2 | Health of the backup, §3 conditions, `GPS_Backup_Ready`, the setting. The position is not used yet | each condition alone; the wrong device; a `BENCH` image; an RB-02 |
| 3 | The change of source, resets, alerts, `GPS_Source`, flight log | the state table of §4, both ways; jump refused; no "GPS fix lost" when ready; clock; traffic on the own port still read; race detector |
| 4 | Settings page and addons, `docs/http-api.md`, `docs/settings-reference.md` | display tests |
| 5 | Bench, then flight | below |

End to end without hardware: own GPS on TCP 30011, the RB-11 on a pseudo-terminal as in `main/serialinput_test.go`, then close the
TCP connection.

**Bench,** with a `GNSS-TTL` node: unplug the own GPS, cover its antenna, plug it in again, start without it, unplug the node while it
is in use. Note the time without a position each time.

**Flight:** first with step 2 only. The log shows how often the backup was ready and how far the two positions were.

## 9. Questions for the owner

| # | Question | Proposed |
|---|---|---|
| 1 | Does the autopilot stay engaged on the backup position? | yes, with the alert |
| 2 | How to try the `SIM-BENCH` board, refused by §3? | accept `BENCH` images only when the daemon does not run as root, so on a PC and never on a unit |
| 3 | Wait of 120 s at start before the backup? | yes |
| 4 | Limit of 1 NM for the first backup position? | yes, then correct it from the flight of step 2 |
| 5 | A spoken sentence for `gps-source`? | not in the first version |

## 10. Done when

- With a ready `GNSS-TTL` node, losing the own GPS leaves the position valid again within 4 s, with `gps-source` raised and no "GPS fix lost".
- With the setting off, every present GPS test passes unchanged and no GNSS sentence of a remote device is parsed.
- No test or bench run ever shows sentences of both receivers applied in the same state.
- The tests, the bench and the flight are reported separately: built, bench, flown.
